package snapshot

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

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

