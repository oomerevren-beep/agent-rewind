package cli

import (
	"fmt"
	"os"
	"path/filepath"
)

// fileLock is the .rewind/lock mutual-exclusion lock. Long-running or
// destructive operations (wrapped runs, restore, prune, import commit)
// hold it so that, e.g., prune cannot delete a blob an in-flight run has
// written but not yet recorded in a manifest, and two agents cannot record
// into the same workspace at once.
//
// The lock file is persistent and the exclusion itself is an OS advisory
// lock on it (flock on Unix, LockFileEx on Windows — see lock_unix.go /
// lock_windows.go): the kernel releases the lock when the holding process
// exits, however it exits, so a killed process can never strand a stale
// lock that blocks the next command (including restore recovery). The
// leftover file is harmless and is deliberately never deleted by Release:
// deleting it would let a second process lock a fresh inode/handle while
// the original holder still believes it is exclusive.
type fileLock struct {
	f *os.File
}

// acquireLock takes the workspace OS advisory lock, failing immediately if
// another rewind process holds it. A lock file left behind by a dead
// process does not block acquisition — only a live holder does.
func acquireLock(rwDir string) (*fileLock, error) {
	if err := os.MkdirAll(rwDir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(rwDir, "lock")
	// Refuse existing symlinks and non-regular paths before opening them.
	// OpenFile does not truncate, but opening a crafted symlink could lock
	// an unrelated target and bypass this workspace's mutual exclusion.
	if info, err := os.Lstat(p); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("lock path %s must be a regular file, not a symlink or special file", p)
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	// Check the opened handle against the current directory entry before
	// locking it. This also catches a path swapped for a symlink between the
	// first Lstat and OpenFile.
	pathInfo, pathErr := os.Lstat(p)
	openedInfo, fileErr := f.Stat()
	if pathErr != nil || fileErr != nil || !pathInfo.Mode().IsRegular() || !openedInfo.Mode().IsRegular() || !os.SameFile(pathInfo, openedInfo) {
		_ = f.Close()
		if pathErr != nil {
			return nil, fmt.Errorf("checking lock path %s: %w", p, pathErr)
		}
		if fileErr != nil {
			return nil, fmt.Errorf("checking opened lock %s: %w", p, fileErr)
		}
		return nil, fmt.Errorf("lock path %s changed while opening; refusing non-regular or mismatched file", p)
	}
	if err := lockFile(f); err != nil {
		_ = f.Close()
		if isLockConflict(err) {
			return nil, fmt.Errorf("another rewind process is active (lock file %s); if none is running, it will release the lock on exit — retry shortly", p)
		}
		return nil, fmt.Errorf("locking %s: %w", p, err)
	}
	return &fileLock{f: f}, nil
}

// Release unlocks and closes the lock file. The file itself stays in place
// (see the type comment). Safe to call twice.
func (l *fileLock) Release() {
	if l == nil || l.f == nil {
		return
	}
	_ = unlockFile(l.f)
	_ = l.f.Close()
	l.f = nil
}
