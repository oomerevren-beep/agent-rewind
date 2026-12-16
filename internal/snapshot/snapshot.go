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

// LoadIgnorePatterns reads .rewindignore plus .gitignore (one pattern per
// line, # comments, simplified gitignore semantics). Honoring .gitignore
// keeps typically-ignored files (build output, local secrets) out of the
// store and out of restore's deletion path.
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

func matchPattern(pattern, relSlash string) bool {
	pattern = strings.TrimPrefix(pattern, "/")
	if matched, _ := path.Match(pattern, relSlash); matched {
		return true
	}
	base := path.Base(relSlash)
	if matched, _ := path.Match(pattern, base); matched {
		return true
	}
	// directory prefix: "foo" or "foo/" excludes foo/... at any depth
	pat := strings.TrimSuffix(pattern, "/")
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == pat {
			return true
		}
	}
	if strings.HasPrefix(relSlash, pat+"/") {
		return true
	}
	return false
}

// IsIgnoredPath reports whether relSlash matches any user ignore pattern
// (.gitignore/.rewindignore). Restore and bundle import use it so a path
// the user explicitly ignored is never written from an old or crafted
// manifest either.
func IsIgnoredPath(relSlash string, patterns []string) bool {
	return isIgnored(relSlash, patterns)
}

func isIgnored(relSlash string, patterns []string) bool {
	for _, p := range patterns {
		if matchPattern(p, relSlash) {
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
// unchanged contents, and store.PutFile hashes before copying. Note that
// polling still cannot capture intermediate states that begin and end
// entirely between two polls — choose --interval accordingly.
func Capture(root string, st *store.Store, prev *Manifest) (Manifest, error) {
	_ = prev
	root, err := filepath.Abs(root)
	if err != nil {
		return Manifest{}, err
	}
	patterns := LoadIgnorePatterns(root)
	m := Manifest{Version: 1, CreatedAt: time.Now(), Files: map[string]Entry{}}

	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			// Unreadable entries (e.g. locked files during an agent run) are skipped.
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || rel == "." {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if d.IsDir() {
			if DefaultExcludeDirs[d.Name()] || isIgnored(relSlash, patterns) {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnored(relSlash, patterns) || IsSensitivePath(relSlash) {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil // never descend into or record symlinks
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil // symlinks/special files are out of scope
		}
		entry := Entry{Size: info.Size(), Mode: uint32(info.Mode().Perm()), ModTime: info.ModTime().UnixNano()}
		if st != nil {
			h, herr := st.PutFile(p)
			if herr != nil {
				return nil // file changed/vanished mid-scan; next poll catches it
			}
			entry.Hash = h
		} else {
			h, herr := store.HashFile(p)
			if herr != nil {
				return nil
			}
			entry.Hash = h
		}
		m.Files[relSlash] = entry
		return nil
	})
	if err != nil {
		return Manifest{}, fmt.Errorf("capturing tree: %w", err)
	}
	return m, nil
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
			d.Deleted = append(d.Deleted, p)
		}
	}
	sort.Strings(d.Added)
	sort.Strings(d.Modified)
	sort.Strings(d.Deleted)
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
	// Windows drive or UNC-ish paths.
	if len(relSlash) >= 2 && relSlash[1] == ':' {
		return fmt.Errorf("absolute path %q not allowed", relSlash)
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if seg == ".." || seg == "" {
			return fmt.Errorf("unsafe path %q", relSlash)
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

// ensureNoSymlinkParent rejects a restore target whose existing parent
// chain contains a symlink. A manifest path can look lexically safe while a
// parent component is a symlink to outside the workspace; MkdirAll/WriteFile
// would then follow it and write outside root. Resolved-root containment is
// checked component by component. (Residual TOCTOU: a concurrent process
// swapping a directory for a symlink between check and write is outside this
// MVP's threat model — restores are not expected to race a live agent.)
func ensureNoSymlinkParent(rootResolved, relSlash string) error {
	parts := strings.Split(relSlash, "/")
	cur := rootResolved
	for _, comp := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, comp)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				return nil // remaining components don't exist yet; MkdirAll creates real dirs
			}
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to restore %q: %q is a symlink (would/might escape the workspace)", relSlash, comp)
		}
		if !info.IsDir() {
			return fmt.Errorf("refusing to restore %q: %q is not a directory", relSlash, comp)
		}
	}
	return nil
}

func applyMtime(full string, e Entry) {
	if e.ModTime > 0 {
		t := time.Unix(0, e.ModTime)
		_ = os.Chtimes(full, t, t) // best effort fidelity
	}
}

// Restore makes the tree at root match manifest m: extra files are deleted,
// missing/changed files are rewritten from the store, and permission bits
// and mtimes are re-applied. Excluded/sensitive files (node_modules,
// .rewindignore/.gitignore matches, .env & friends, .rewind itself) are
// left untouched. Restoring never follows symlinks: a symlinked parent
// aborts the restore, and a symlinked target file is unlinked and replaced
// with a regular file (its former target is never written).
func Restore(root string, st *store.Store, m Manifest) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	rootResolved := root
	if r, err := filepath.EvalSymlinks(root); err == nil {
		rootResolved = r
	}
	// Validate everything (lexically, against user ignore rules, and
	// against symlink parents) before touching the tree.
	patterns := LoadIgnorePatterns(root)
	for p := range m.Files {
		if err := ValidatePath(p); err != nil {
			return err
		}
		if IsIgnoredPath(p, patterns) {
			return fmt.Errorf("path %q is matched by .gitignore/.rewindignore; refusing to restore an explicitly ignored file", p)
		}
		if err := ensureNoSymlinkParent(rootResolved, p); err != nil {
			return err
		}
	}
	current, err := Capture(root, nil, nil)
	if err != nil {
		return err
	}
	// Delete files that are not part of the target manifest.
	var empties []string
	for p := range current.Files {
		if _, ok := m.Files[p]; !ok {
			full := filepath.Join(root, filepath.FromSlash(p))
			if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("removing %s: %w", p, err)
			}
			empties = append(empties, filepath.Dir(full))
		}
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
		// Never write through a symlink file: unlink it and write a regular
		// file instead (the link's former target stays untouched).
		if li, err := os.Lstat(full); err == nil && li.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(full); err != nil {
				return fmt.Errorf("removing symlink %s: %w", p, err)
			}
		}
		if cur, ok := current.Files[p]; ok && cur.Hash == want.Hash {
			// Content already right; still restore mode/mtime fidelity.
			if want.Mode != 0 && cur.Mode != want.Mode {
				_ = os.Chmod(full, os.FileMode(want.Mode))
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
		if err := os.WriteFile(full, data, mode); err != nil {
			return fmt.Errorf("writing %s: %w", p, err)
		}
		if want.Mode != 0 {
			// WriteFile's perm only applies on creation; an existing file
			// keeps its old permissions, so set the recorded mode explicitly.
			_ = os.Chmod(full, mode)
		}
		applyMtime(full, want)
	}
	// Remove directories left empty by deletions (best effort).
	sort.Sort(sort.Reverse(sort.StringSlice(empties)))
	for _, d := range empties {
		for d != root && strings.HasPrefix(d, root) {
			if err := os.Remove(d); err != nil {
				break
			}
			d = filepath.Dir(d)
		}
	}
	return nil
}
