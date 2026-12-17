// Package snapshot captures a directory tree as a manifest of
// path -> content-hash entries, diffs manifests, and restores a tree
// from a manifest.
package snapshot

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// Entry is one tracked file in a manifest.
type Entry struct {
	Hash    string `json:"hash"`
	Size    int64  `json:"size"`
	Mode    uint32 `json:"mode,omitempty"`
	ModTime int64  `json:"mtime,omitempty"` // unix nanos; enables hash-cache reuse
}

// Manifest is a full-tree snapshot at a point in time.
type Manifest struct {
	Version   int              `json:"version"`
	CreatedAt time.Time        `json:"created_at"`
	Files     map[string]Entry `json:"files"`
	Ignored   []string         `json:"ignored,omitempty"`
	Preserve  []string         `json:"preserve,omitempty"`
}

// DiffResult describes the change between two manifests.
type DiffResult struct {
	Added    []string
	Modified []string
	Deleted  []string
}

func (d DiffResult) Empty() bool {
	return len(d.Added) == 0 && len(d.Modified) == 0 && len(d.Deleted) == 0
}

// DefaultExcludeDirs are directory names skipped at any depth. The
// credential-home directories (.aws, .ssh, .gnupg, .kube, .docker) are
// excluded wholesale: their standard files hold tokens and keys.
var DefaultExcludeDirs = map[string]bool{
	".git": true, ".rewind": true, "node_modules": true,
	".venv": true, "venv": true, "target": true, "dist": true,
	"build": true, "__pycache__": true, ".idea": true, ".tox": true,
	".aws": true, ".ssh": true, ".gnupg": true, ".kube": true, ".docker": true,
}

func readIgnoreFile(path string) []string {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, filepath.ToSlash(line))
	}
	return out
}

// LoadIgnorePatterns reads root-level .rewindignore plus .gitignore files.
// It supports ordered negation, directory patterns, and ** path segments.
// Nested ignore files and escaped trailing spaces are not yet supported.
// Honoring these rules keeps ignored files out of the store and restore path.
func LoadIgnorePatterns(root string) []string {
	out := readIgnoreFile(filepath.Join(root, ".rewindignore"))
	out = append(out, readIgnoreFile(filepath.Join(root, ".gitignore"))...)
	return out
}

// IsSensitivePath reports whether a path looks like credential material that
// must never be captured into the store or exported in a bundle by default:
// .env files (except .example/.sample/.template templates), private keys and
// certificates, and well-known credential files.
func IsSensitivePath(relSlash string) bool {
	base := strings.ToLower(path.Base(relSlash))
	switch base {
	case ".env", ".envrc", ".npmrc", ".netrc", ".pypirc",
		"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa",
		"credentials.json", "secrets.json",
		"credentials", "kubeconfig", ".kubeconfig":
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		for _, ok := range []string{".example", ".sample", ".template", ".dist", ".md"} {
			if strings.HasSuffix(base, ok) {
				return false // documented template, not a live secret file
			}
		}
		return true
	}
	for _, suf := range []string{".pem", ".key", ".p12", ".pfx", ".kdbx", ".keystore"} {
		if strings.HasSuffix(base, suf) {
			return true
		}
	}
	if strings.HasSuffix(base, ".pub") {
		return false // public keys are public
	}
	return false
}

func matchSegments(pattern string, candidate []string) bool {
	parts := strings.Split(pattern, "/")
	type state struct{ pattern, candidate int }
	memo := map[state]bool{}
	seen := map[state]bool{}
	var match func(int, int) bool
	match = func(pi, ci int) bool {
		key := state{pattern: pi, candidate: ci}
		if seen[key] {
			return memo[key]
		}
		seen[key] = true
		result := false
		if pi == len(parts) {
			result = ci == len(candidate)
		} else if parts[pi] == "**" {
			if pi == len(parts)-1 {
				result = true
			} else {
				for next := ci; next <= len(candidate); next++ {
					if match(pi+1, next) {
						result = true
						break
					}
				}
			}
		} else if ci < len(candidate) {
			ok, err := path.Match(parts[pi], candidate[ci])
			result = err == nil && ok && match(pi+1, ci+1)
		}
		memo[key] = result
		return result
	}
	return match(0, 0)
}

// IsIgnoredPath reports whether relSlash matches any user ignore pattern
// (.gitignore/.rewindignore). Restore and bundle import use it so a path
// the user explicitly ignored is never written from an old or crafted
// manifest either.
func IsIgnoredPath(relSlash string, patterns []string) bool {
	return isIgnored(relSlash, patterns, false)
}

// ValidatePreservePatterns checks path patterns embedded in a deliberately
// partial export. These patterns keep excluded local paths untouched when
// restoring that bundle. They must stay relative and cannot use negation.
func ValidatePreservePatterns(patterns []string) error {
	for _, pattern := range patterns {
		if pattern == "" || strings.HasPrefix(pattern, "!") || strings.Contains(pattern, `\`) || path.IsAbs(pattern) || strings.Contains(pattern, ":") {
			return fmt.Errorf("invalid preserve pattern %q", pattern)
		}
		for _, segment := range strings.Split(strings.Trim(pattern, "/"), "/") {
			if segment == ".." || segment == "" {
				return fmt.Errorf("unsafe preserve pattern %q", pattern)
			}
			if segment != "**" {
				if _, err := path.Match(segment, ""); err != nil {
					return fmt.Errorf("invalid preserve pattern %q: %w", pattern, err)
				}
			}
		}
	}
	return nil
}

// ValidateIgnorePatterns checks ignore rules recorded in a snapshot. These
// rules are used only to preserve paths that were outside that snapshot.
func ValidateIgnorePatterns(patterns []string) error {
	for _, raw := range patterns {
		pattern := raw
		if strings.HasPrefix(pattern, "!") {
			pattern = strings.TrimPrefix(pattern, "!")
		}
		pattern = strings.TrimPrefix(pattern, "/")
		escapedLeading := strings.HasPrefix(pattern, `\!`) || strings.HasPrefix(pattern, `\#`)
		if escapedLeading {
			pattern = pattern[1:]
		}
		if pattern == "" || (strings.Contains(pattern, `\`) && !escapedLeading) || strings.Contains(pattern, ":") {
			return fmt.Errorf("invalid ignore rule %q in manifest", raw)
		}
		for _, segment := range strings.Split(strings.Trim(pattern, "/"), "/") {
			if segment == ".." || segment == "" {
				return fmt.Errorf("unsafe ignore rule %q in manifest", raw)
			}
			if segment != "**" {
				if _, err := path.Match(segment, ""); err != nil {
					return fmt.Errorf("invalid ignore rule %q in manifest: %w", raw, err)
				}
			}
		}
	}
	return nil
}

// isIgnored follows the core gitignore ordering rule: the last matching
// pattern wins. A child cannot be re-included while one of its parent
// directories remains ignored.
func isIgnored(relSlash string, patterns []string, isDir bool) bool {
	parts := strings.Split(relSlash, "/")
	for end := 1; end <= len(parts); end++ {
		candidate := parts[:end]
		candidateIsDir := end < len(parts) || isDir
		ignored := false
		for _, raw := range patterns {
			pattern := raw
			negated := strings.HasPrefix(pattern, "!")
			if negated {
				pattern = strings.TrimPrefix(pattern, "!")
			} else if strings.HasPrefix(pattern, `\!`) || strings.HasPrefix(pattern, `\#`) {
				pattern = pattern[1:]
			}
			rootAnchored := strings.HasPrefix(pattern, "/")
			directoryOnly := strings.HasSuffix(pattern, "/")
			pattern = strings.TrimPrefix(pattern, "/")
			pattern = strings.TrimSuffix(pattern, "/")
			if pattern == "" || (directoryOnly && !candidateIsDir) {
				continue
			}
			matched := false
			if rootAnchored || strings.Contains(pattern, "/") {
				matched = matchSegments(pattern, candidate)
			} else {
				matched, _ = path.Match(pattern, candidate[len(candidate)-1])
			}
			if matched {
				ignored = !negated
			}
		}
		if ignored {
			return true
		}
	}
	return false
}

func mayUnignoreWithin(dir string, patterns []string) bool {
	for _, raw := range patterns {
		if !strings.HasPrefix(raw, "!") {
			continue
		}
		pattern := strings.Trim(strings.TrimPrefix(raw, "!"), "/")
		if pattern == "" || !strings.Contains(pattern, "/") || strings.Contains(pattern, "**") {
			return true
		}
		staticPrefix := pattern
		if i := strings.IndexAny(staticPrefix, "*?["); i >= 0 {
			staticPrefix = staticPrefix[:i]
		}
		staticPrefix = strings.TrimSuffix(staticPrefix, "/")
		if staticPrefix == "" || staticPrefix == dir || strings.HasPrefix(staticPrefix, dir+"/") || strings.HasPrefix(dir, staticPrefix+"/") {
			return true
		}
	}
	return false
}

// Capture walks root and records every non-excluded file.
// If st is non-nil, file contents are stored in the content-addressable store.
//
// prev is accepted for API compatibility but deliberately NOT used to skip
// hashing: a size+mtime cache can miss same-size edits whose mtime was
// preserved (cp -p, tar extraction, agents calling utime). Correctness of
// the recorded timeline matters more than the extra read; the store dedups
// unchanged contents, and store.PutFile hashes the exact bytes it stores.
// Changes visible through file identity, size, mode, or mtime abort this
// capture instead of appearing as a false deletion. A concurrent writer that
// preserves all those fields can still race the read. Note that
// polling still cannot capture intermediate states that begin and end
// entirely between two polls — choose --interval accordingly.
func Capture(root string, st *store.Store, prev *Manifest) (Manifest, error) {
	return capture(root, st, prev, nil, false)
}

func captureWithIgnorePatterns(root string, st *store.Store, prev *Manifest, patterns []string) (Manifest, error) {
	return capture(root, st, prev, patterns, true)
}

func capture(root string, st *store.Store, prev *Manifest, patterns []string, useProvidedPatterns bool) (Manifest, error) {
	return captureWithHashHook(root, st, prev, patterns, useProvidedPatterns, nil)
}

func captureWithHashHook(root string, st *store.Store, prev *Manifest, patterns []string, useProvidedPatterns bool, afterHash func(string)) (Manifest, error) {
	_ = prev
	root, err := filepath.Abs(root)
	if err != nil {
		return Manifest{}, err
	}
	if !useProvidedPatterns {
		patterns = LoadIgnorePatterns(root)
	}
	if err := ValidateIgnorePatterns(patterns); err != nil {
		return Manifest{}, err
	}
	m := Manifest{Version: 1, CreatedAt: time.Now(), Files: map[string]Entry{}, Ignored: patterns}

	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			// Do not turn an unreadable or disappearing path into a false
			// deletion in the next manifest. A caller can discard this whole
			// capture and retry on the next poll.
			return err
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if DefaultExcludeDirs[d.Name()] || (isIgnored(relSlash, patterns, true) && !mayUnignoreWithin(relSlash, patterns)) {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnored(relSlash, patterns, false) || IsSensitivePath(relSlash) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil // never descend into or record symlinks
		}
		if err := ValidatePath(relSlash); err != nil {
			return fmt.Errorf("cannot record %s: %w", relSlash, err)
		}
		info, ierr := os.Lstat(p)
		if ierr != nil {
			return fmt.Errorf("stat %s: %w", relSlash, ierr)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil // symlinks/special files are out of scope
		}
		entry, err := captureFileEntry(p, relSlash, st, info, func() {
			if afterHash != nil {
				afterHash(p)
			}
		})
		if err != nil {
			return fmt.Errorf("snapshot %s: %w", relSlash, err)
		}
		m.Files[relSlash] = entry
		return nil
	})
	if err != nil {
		return Manifest{}, fmt.Errorf("capturing tree: %w", err)
	}
	return m, nil
}

func captureFileEntry(p, relSlash string, st *store.Store, before os.FileInfo, afterHash func()) (Entry, error) {
	entry := Entry{}
	if st != nil {
		h, err := st.PutFile(p)
		if err != nil {
			return Entry{}, err
		}
		entry.Hash = h
	} else {
		h, err := store.HashFile(p)
		if err != nil {
			return Entry{}, err
		}
		entry.Hash = h
	}
	if afterHash != nil {
		afterHash()
	}
	after, err := os.Lstat(p)
	if err != nil {
		return Entry{}, fmt.Errorf("stat after reading: %w", err)
	}
	if after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, after) || before.Size() != after.Size() ||
		before.Mode() != after.Mode() || !before.ModTime().Equal(after.ModTime()) {
		return Entry{}, fmt.Errorf("%s changed while taking a snapshot; retry when the write settles", relSlash)
	}
	entry.Size = after.Size()
	entry.Mode = uint32(after.Mode().Perm())
	entry.ModTime = after.ModTime().UnixNano()
	return entry, nil
}

// Diff computes the change from a to b.
func Diff(a, b Manifest) DiffResult {
	var d DiffResult
	for p, be := range b.Files {
		ae, ok := a.Files[p]
		if !ok {
			d.Added = append(d.Added, p)
		} else if ae.Hash != be.Hash || (ae.Mode != 0 && be.Mode != 0 && ae.Mode != be.Mode) {
			// Permission-only changes (e.g. chmod +x) are real changes too.
			d.Modified = append(d.Modified, p)
		}
	}
	for p := range a.Files {
		if _, ok := b.Files[p]; !ok {
			if IsIgnoredPath(p, append(b.Ignored, b.Preserve...)) {
				continue
			}
			d.Deleted = append(d.Deleted, p)
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Modified)
	sort.Strings(d.Deleted)
	return d
}

// DiffForRestore compares the current workspace with a target manifest while
// honoring preserve patterns carried by intentionally partial exports.
func DiffForRestore(target, current Manifest) DiffResult {
	d := Diff(target, current)
	if len(target.Preserve) == 0 && len(target.Ignored) == 0 {
		return d
	}
	filtered := d.Added[:0]
	for _, p := range d.Added {
		if !IsIgnoredPath(p, append(target.Ignored, target.Preserve...)) {
			filtered = append(filtered, p)
		}
	}
	d.Added = filtered
	return d
}

// IsProtectedPath reports whether a manifest path must never be written by
// restore (or accepted from an imported bundle), even though it may appear
// in an old or crafted manifest: sensitive files (.env, keys, …) and
// anything under a default-excluded directory (.git/, .rewind/,
// node_modules/, … at any depth). New captures never produce these paths;
// only pre-hardening sessions or malicious bundles can.
//
// Deliberately NOT protected: .gitignore/.rewindignore. Nearly every
// manifest legitimately contains them, and the sensitive-file exclusion is
// enforced in code regardless of their contents, so restoring them cannot
// weaken secret protection.
func IsProtectedPath(relSlash string) bool {
	if IsSensitivePath(relSlash) {
		return true
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if DefaultExcludeDirs[seg] {
			return true
		}
	}
	return false
}

// ValidatePath rejects manifest paths that could escape the tree or target
// protected locations.
func ValidatePath(relSlash string) error {
	if relSlash == "" || relSlash == "." {
		return fmt.Errorf("empty path")
	}
	// Manifest paths are canonical '/'-separated on every platform. A
	// backslash is a separator on Windows (`linkdir\evil.txt`,
	// `.git\hooks\pre-commit`) but an ordinary byte on POSIX — any check
	// that splits only on '/' would be bypassed by it on Windows, so
	// backslashes are rejected outright everywhere.
	if strings.Contains(relSlash, `\`) {
		return fmt.Errorf("path %q contains a backslash; manifest paths must use '/' separators", relSlash)
	}
	if path.IsAbs(relSlash) || strings.HasPrefix(relSlash, "/") || strings.HasPrefix(relSlash, "\\") {
		return fmt.Errorf("absolute path %q not allowed", relSlash)
	}
	// Colons are valid in some POSIX filenames but address NTFS alternate
	// data streams on Windows; reject them so a manifest has one meaning on
	// every supported platform.
	if strings.Contains(relSlash, ":") {
		return fmt.Errorf("path %q contains a colon and is not portable", relSlash)
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == "." || seg == ".." || seg == "" {
			return fmt.Errorf("unsafe path %q", relSlash)
		}
		if strings.HasSuffix(seg, ".") || strings.HasSuffix(seg, " ") {
			return fmt.Errorf("path %q has a component that is not portable to Windows", relSlash)
		}
		for _, r := range seg {
			if r < 0x20 || strings.ContainsRune(`<>"|?*`, r) {
				return fmt.Errorf("path %q contains a character that is not portable to Windows", relSlash)
			}
		}
		deviceName := strings.ToUpper(strings.SplitN(seg, ".", 2)[0])
		switch deviceName {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return fmt.Errorf("path %q contains a reserved Windows device name", relSlash)
		}
		if len(deviceName) == 4 &&
			(strings.HasPrefix(deviceName, "COM") || strings.HasPrefix(deviceName, "LPT")) &&
			deviceName[3] >= '1' && deviceName[3] <= '9' {
			return fmt.Errorf("path %q contains a reserved Windows device name", relSlash)
		}
	}
	if relSlash == ".rewind" || strings.HasPrefix(relSlash, ".rewind/") {
		return fmt.Errorf("path %q collides with the .rewind store", relSlash)
	}
	if IsProtectedPath(relSlash) {
		return fmt.Errorf("path %q is protected (sensitive or excluded location) and must not be restored", relSlash)
	}
	return nil
}

func applyMtime(full string, e Entry) {
	if e.ModTime > 0 {
		t := time.Unix(0, e.ModTime)
		_ = os.Chtimes(full, t, t) // best effort fidelity
	}
}

// ValidateManifestShape rejects manifests that describe a file and one of
// its descendants at the same time.
func ValidateManifestShape(m Manifest) error {
	for p := range m.Files {
		for parent := path.Dir(p); parent != "." && parent != "/"; parent = path.Dir(parent) {
			if _, isFile := m.Files[parent]; isFile {
				return fmt.Errorf("manifest contains both file %q and a child path %q", parent, p)
			}
		}
	}
	return nil
}

// inspectDirectoryReplacement ensures a directory that the target snapshot
// needs as a file contains only tracked files that this restore will remove.
// Ignored, untracked, symlinked, or special entries make the shape change
// unsafe and must be preserved.
func inspectDirectoryReplacement(root, relDir string, current, target Manifest) ([]string, error) {
	fullDir := filepath.Join(root, filepath.FromSlash(relDir))
	var dirs []string
	err := filepath.WalkDir(fullDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == fullDir {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("cannot replace directory %q with a file: it contains symlink %q", relDir, p)
		}
		if d.IsDir() {
			dirs = append(dirs, p)
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("cannot replace directory %q with a file: it contains a special file", relDir)
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if IsIgnoredPath(relSlash, append(target.Ignored, target.Preserve...)) {
			return fmt.Errorf("cannot replace directory %q with a file: it contains preserved path %q", relDir, relSlash)
		}
		if _, tracked := current.Files[relSlash]; !tracked {
			return fmt.Errorf("cannot replace directory %q with a file: it contains untracked or ignored file %q", relDir, relSlash)
		}
		if _, retained := target.Files[relSlash]; retained {
			return fmt.Errorf("cannot replace directory %q with a file: target still contains %q", relDir, relSlash)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	dirs = append(dirs, fullDir)
	return dirs, nil
}

func validateTargetShape(root, relSlash string, current, target Manifest) ([]string, error) {
	parts := strings.Split(relSlash, "/")
	for i := 1; i < len(parts); i++ {
		parent := strings.Join(parts[:i], "/")
		full := filepath.Join(root, filepath.FromSlash(parent))
		info, err := os.Lstat(full)
		if os.IsNotExist(err) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing to restore %q: parent %q is a symlink", relSlash, parent)
		}
		if info.IsDir() {
			continue
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("refusing to restore %q: parent %q is not a regular file or directory", relSlash, parent)
		}
		if _, tracked := current.Files[parent]; !tracked {
			return nil, fmt.Errorf("refusing to restore %q: parent file %q is untracked or ignored", relSlash, parent)
		}
		if IsIgnoredPath(parent, append(target.Ignored, target.Preserve...)) {
			return nil, fmt.Errorf("refusing to restore %q: parent file %q is preserved", relSlash, parent)
		}
		if _, retained := target.Files[parent]; retained {
			return nil, fmt.Errorf("manifest contains both file %q and child path %q", parent, relSlash)
		}
		// The tracked parent file will be removed before this child is written.
		return nil, nil
	}
	full := filepath.Join(root, filepath.FromSlash(relSlash))
	info, err := os.Lstat(full)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || info.Mode().IsRegular() {
		return nil, nil
	}
	if info.IsDir() {
		return inspectDirectoryReplacement(root, relSlash, current, target)
	}
	return nil, fmt.Errorf("refusing to restore %q: target is a special file", relSlash)
}

func writeFileAtomic(full string, data []byte, mode os.FileMode, e Entry, checkpoint func(string)) error {
	tmp, err := os.CreateTemp(filepath.Dir(full), ".rewind-restore-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	// removeFile (not os.Remove) so a leftover temp from an earlier version
	// or a failed operation can still be cleaned up on Windows.
	defer removeFile(tmpPath)
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	// The final mode is applied only after the mtime handling below, which
	// closes and reopens the temp file for writing: chmod-ing to a read-only
	// target mode (e.g. 0444) first would make that reopen fail.
	if e.ModTime > 0 {
		t := time.Unix(0, e.ModTime)
		if err := tmp.Close(); err != nil {
			return err
		}
		if err := os.Chtimes(tmpPath, t, t); err != nil {
			return err
		}
		tmp, err = os.OpenFile(tmpPath, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if checkpoint != nil {
		checkpoint("after-temp-written")
	}
	// Keep the sibling temp writable until after the atomic replacement.
	// If the process dies before replacement, recovery can remove it even
	// when the requested final mode is read-only. If it dies after replace
	// but before chmod, the journal still lets recovery restore the old mode.
	if err := replaceFile(tmpPath, full); err != nil {
		return err
	}
	return os.Chmod(full, mode)
}

// ValidateRestoreTarget checks everything Restore validates about the
// target manifest itself, before any workspace mutation: preserve/ignore
// rule sanity, manifest shape, per-path safety (ValidatePath), refusal of
// paths matched by patterns (the live rules for a normal restore, a
// recovery manifest's recorded rules for RestoreRecovery), refusal of
// paths the target itself marks preserved, and blob hash shape.
//
// Plan/dry-run calls this with the live patterns so it can never present a
// restore as executable when the live rules would make Restore refuse it.
func ValidateRestoreTarget(m Manifest, patterns []string) error {
	if err := ValidatePreservePatterns(m.Preserve); err != nil {
		return err
	}
	if err := ValidateIgnorePatterns(m.Ignored); err != nil {
		return err
	}
	if err := ValidateManifestShape(m); err != nil {
		return err
	}
	for p := range m.Files {
		if err := ValidatePath(p); err != nil {
			return err
		}
		if IsIgnoredPath(p, patterns) {
			return fmt.Errorf("path %q is matched by .gitignore/.rewindignore; refusing to restore an explicitly ignored file", p)
		}
		if IsIgnoredPath(p, append(m.Ignored, m.Preserve...)) {
			return fmt.Errorf("path %q is also marked for preservation", p)
		}
		if !store.ValidHash(m.Files[p].Hash) {
			return fmt.Errorf("restoring %s: invalid blob hash", p)
		}
	}
	return nil
}

// Restore makes the tree at root match manifest m: extra files are deleted,
// missing/changed files are rewritten from the store, and permission bits
// and mtimes are re-applied. Every path and blob is validated before the
// first workspace mutation. Excluded/sensitive files (node_modules,
// .rewindignore/.gitignore matches, .env & friends, .rewind itself) are
// left untouched. Restoring never follows symlinks: a symlinked parent
// aborts the restore, and a symlinked target file is unlinked and replaced
// with a regular file (its former target is never written).
func Restore(root string, st *store.Store, m Manifest) error {
	return restore(root, st, m, false, nil)
}

// RestoreWithCheckpoint is Restore with an optional callback for exercising
// interruption boundaries in tests. Production callers should use Restore.
func RestoreWithCheckpoint(root string, st *store.Store, m Manifest, checkpoint func(string)) error {
	return restore(root, st, m, false, checkpoint)
}

// RestoreRecovery reinstates a manifest captured before a rewind was
// interrupted. Its saved ignore rules define what counted as part of that
// pre-restore workspace even if the interrupted operation already changed
// the live .gitignore or .rewindignore files.
func RestoreRecovery(root string, st *store.Store, m Manifest) error {
	return restore(root, st, m, true, nil)
}

// RestoreRecoveryWithCheckpoint is RestoreRecovery with the same optional
// interruption callback used by tests.
func RestoreRecoveryWithCheckpoint(root string, st *store.Store, m Manifest, checkpoint func(string)) error {
	return restore(root, st, m, true, checkpoint)
}

func restore(root string, st *store.Store, m Manifest, recovery bool, checkpoint func(string)) error {
	if st == nil {
		return fmt.Errorf("restore requires a content store")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rootResolved := root
	if r, err := filepath.EvalSymlinks(root); err == nil {
		rootResolved = r
	}
	root = rootResolved
	// Validate every path and blob before touching the workspace. This keeps
	// malformed or incomplete snapshots from failing halfway through a restore.
	patterns := LoadIgnorePatterns(root)
	if recovery {
		patterns = m.Ignored
	}
	if err := ValidateRestoreTarget(m, patterns); err != nil {
		return err
	}
	verified := map[string]bool{}
	for p := range m.Files {
		en := m.Files[p]
		if !verified[en.Hash] {
			if err := st.Verify(en.Hash); err != nil {
				return fmt.Errorf("preflighting %s: %w", p, err)
			}
			verified[en.Hash] = true
		}
	}
	var current Manifest
	if recovery {
		current, err = captureWithIgnorePatterns(root, nil, nil, m.Ignored)
	} else {
		current, err = Capture(root, nil, nil)
	}
	if err != nil {
		return err
	}
	var replaceDirs []string
	for p := range m.Files {
		dirs, err := validateTargetShape(rootResolved, p, current, m)
		if err != nil {
			return err
		}
		replaceDirs = append(replaceDirs, dirs...)
	}
	// Delete files that are not part of the target manifest.
	var empties []string
	for p := range current.Files {
		if _, ok := m.Files[p]; !ok {
			if IsIgnoredPath(p, append(m.Ignored, m.Preserve...)) {
				continue
			}
			full := filepath.Join(root, filepath.FromSlash(p))
			// Preserved/ignored paths continued above, so removeFile only
			// ever sees paths already decided for deletion. It clears the
			// read-only attribute on Windows (0444 extras and orphaned
			// .rewind-restore-* temps) instead of failing to delete them.
			if err := removeFile(full); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("removing %s: %w", p, err)
			}
			empties = append(empties, filepath.Dir(full))
		}
	}
	empties = append(empties, replaceDirs...)
	sort.Slice(empties, func(i, j int) bool { return len(empties[i]) > len(empties[j]) })
	replacementDirs := map[string]bool{}
	for _, d := range replaceDirs {
		replacementDirs[filepath.Clean(d)] = true
	}
	if checkpoint != nil {
		checkpoint("after-delete-extras")
	}
	// Remove each emptied directory, then keep climbing while parents are
	// empty too — up to (but never including) the workspace root. Climbing
	// stops at the first nonempty directory and never enters a preserved or
	// protected path.
	for _, d := range empties {
		cur := filepath.Clean(d)
		first := true
		for cur != root && strings.HasPrefix(cur, root+string(filepath.Separator)) {
			rel, rerr := filepath.Rel(root, cur)
			if rerr != nil {
				break
			}
			relSlash := filepath.ToSlash(rel)
			if IsIgnoredPath(relSlash, append(m.Ignored, m.Preserve...)) || IsProtectedPath(relSlash) {
				break
			}
			err := os.Remove(cur)
			if err == nil || os.IsNotExist(err) {
				cur = filepath.Dir(cur)
				first = false
				continue
			}
			if first && replacementDirs[cur] {
				return fmt.Errorf("preparing file target at %s: %w", cur, err)
			}
			break // nonempty or otherwise unremovable: stop climbing this chain
		}
	}
	if checkpoint != nil {
		checkpoint("after-dir-cleanup")
	}
	// Write files whose content differs.
	keys := make([]string, 0, len(m.Files))
	for p := range m.Files {
		keys = append(keys, p)
	}
	sort.Strings(keys)
	for _, p := range keys {
		want := m.Files[p]
		full := filepath.Join(root, filepath.FromSlash(p))
		// Final containment double-check.
		if !strings.HasPrefix(full, root+string(filepath.Separator)) && full != root {
			return fmt.Errorf("path %q escapes workspace", p)
		}
		// Never write through a symlink file: remove the link, then atomically
		// install a regular file (the link's former target stays untouched).
		if li, err := os.Lstat(full); err == nil && li.Mode()&os.ModeSymlink != 0 {
			if err := removeFile(full); err != nil {
				return fmt.Errorf("removing symlink %s: %w", p, err)
			}
		}
		if cur, ok := current.Files[p]; ok && cur.Hash == want.Hash {
			// Content already right; still restore mode/mtime fidelity.
			if want.Mode != 0 && cur.Mode != want.Mode {
				if err := os.Chmod(full, os.FileMode(want.Mode)); err != nil {
					return fmt.Errorf("restoring mode for %s: %w", p, err)
				}
			}
			applyMtime(full, want)
			continue
		}
		data, err := st.Get(want.Hash)
		if err != nil {
			return fmt.Errorf("restoring %s: %w", p, err)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(want.Mode)
		if mode == 0 {
			mode = 0o644
		}
		if err := writeFileAtomic(full, data, mode, want, checkpoint); err != nil {
			return fmt.Errorf("writing %s: %w", p, err)
		}
	}
	return nil
}
