package cli

import (
	"bytes"
	"io"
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
