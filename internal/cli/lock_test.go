package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

func TestLockMutualExclusion(t *testing.T) {
	rw := filepath.Join(t.TempDir(), ".rewind")
	lk, err := acquireLock(rw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireLock(rw); err == nil {
		t.Fatal("second acquire while held must fail")
	}
	lk.Release()
	lk2, err := acquireLock(rw)
	if err != nil {
		t.Fatalf("acquire after release must succeed: %v", err)
	}
	lk2.Release()
	lk2.Release() // idempotent
}

// A lock file left behind by a killed process must not block the next
// command: exclusion comes from the OS advisory lock (released by the
// kernel on process exit), and the file itself is persistent.
func TestLockIgnoresLeftoverFileFromDeadProcess(t *testing.T) {
	rw := filepath.Join(t.TempDir(), ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(rw, "lock")
	if err := os.WriteFile(lockPath, []byte("pid=999999 started=2000-01-01T00:00:00Z\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lk, err := acquireLock(rw)
	if err != nil {
		t.Fatalf("leftover lock file from a dead process must not block acquisition: %v", err)
	}
	lk.Release()
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("lock file must persist after release (deleting it would break exclusion): %v", err)
	}
	lk2, err := acquireLock(rw)
	if err != nil {
		t.Fatalf("acquire after release must succeed: %v", err)
	}
	lk2.Release()
}

func TestLockRejectsSymlinkWithoutModifyingTarget(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "important.txt")
	want := []byte("leave this file unchanged\n")
	if err := os.WriteFile(target, want, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(rw, "lock")); err != nil {
		t.Skipf("symlink creation not permitted here: %v", err)
	}
	if _, err := acquireLock(rw); err == nil {
		t.Fatal("acquiring a symlink lock path must fail")
	}
	got, err := os.ReadFile(target)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("symlink target changed: got %q, err=%v; want %q", got, err, want)
	}
}

func TestExecuteRunRefusesWhenLocked(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	rw := filepath.Join(root, ".rewind")
	lk, err := acquireLock(rw)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Release()
	_, _, err = ExecuteRun(root, rw, store.New(filepath.Join(rw, "store")),
		[]string{"whatever"}, RunOptions{Stdout: io.Discard, Stderr: io.Discard})
	if err == nil {
		t.Fatal("ExecuteRun must refuse to run while the lock is held (prune/restore race)")
	}
}
