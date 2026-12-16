package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// fileLock is the .rewind/lock mutual-exclusion file. Long-running or
// destructive operations (wrapped runs, restore, prune, import commit)
// hold it so that, e.g., prune cannot delete a blob an in-flight run has
// written but not yet recorded in a manifest, and two agents cannot record
// into the same workspace at once.
type fileLock struct {
	path string
}

// acquireLock creates .rewind/lock exclusively. If another rewind process
// holds it (or a crashed one left it stale), acquisition fails with
// instructions — deleting a stale lock is a deliberate human action.
func acquireLock(rwDir string) (*fileLock, error) {
	if err := os.MkdirAll(rwDir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(rwDir, "lock")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		if os.IsExist(err) {
			return nil, fmt.Errorf("another rewind process appears active (lock file %s); if none is running, remove the stale lock and retry", p)
		}
		return nil, err
	}
	fmt.Fprintf(f, "pid=%d started=%s\n", os.Getpid(), time.Now().Format(time.RFC3339))
	f.Close()
	return &fileLock{path: p}, nil
}

// Release removes the lock file. Safe to call twice.
func (l *fileLock) Release() {
	if l != nil && l.path != "" {
		_ = os.Remove(l.path)
		l.path = ""
	}
}
