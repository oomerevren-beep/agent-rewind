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

// DefaultExcludeDirs are directory names skipped at any depth.
var DefaultExcludeDirs = map[string]bool{
	".git": true, ".rewind": true, "node_modules": true,
	".venv": true, "venv": true, "target": true, "dist": true,
	"build": true, "__pycache__": true, ".idea": true, ".tox": true,
}

// LoadIgnorePatterns reads .rewindignore (one pattern per line, # comments).
func LoadIgnorePatterns(root string) []string {
	b, err := os.ReadFile(filepath.Join(root, ".rewindignore"))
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

func matchPattern(pattern, relSlash string) bool {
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
// If prev is non-nil, entries with unchanged size+mtime reuse their hash
// without re-reading the file (polling fast path).
func Capture(root string, st *store.Store, prev *Manifest) (Manifest, error) {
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
		if isIgnored(relSlash, patterns) {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil // symlinks/special files are out of MVP scope
		}
		entry := Entry{Size: info.Size(), Mode: uint32(info.Mode().Perm()), ModTime: info.ModTime().UnixNano()}
		if prev != nil {
			if pe, ok := prev.Files[relSlash]; ok && pe.Size == entry.Size && pe.ModTime == entry.ModTime {
				if st == nil || st.Has(pe.Hash) {
					entry.Hash = pe.Hash
					m.Files[relSlash] = entry
					return nil
				}
			}
		}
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
		} else if ae.Hash != be.Hash {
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

// ValidatePath rejects manifest paths that could escape the tree.
func ValidatePath(relSlash string) error {
	if relSlash == "" || relSlash == "." {
		return fmt.Errorf("empty path")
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
	return nil
}

// Restore makes the tree at root match manifest m: extra files are deleted,
// missing/changed files are rewritten from the store. Excluded files
// (node_modules, .rewindignore matches, .rewind itself) are left untouched.
func Restore(root string, st *store.Store, m Manifest) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	// Validate everything before touching the tree.
	for p := range m.Files {
		if err := ValidatePath(p); err != nil {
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
		if cur, ok := current.Files[p]; ok && cur.Hash == want.Hash {
			continue
		}
		data, err := st.Get(want.Hash)
		if err != nil {
			return fmt.Errorf("restoring %s: %w", p, err)
		}
		full := filepath.Join(root, filepath.FromSlash(p))
		// Final containment double-check.
		if !strings.HasPrefix(full, root+string(filepath.Separator)) && full != root {
			return fmt.Errorf("path %q escapes workspace", p)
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
