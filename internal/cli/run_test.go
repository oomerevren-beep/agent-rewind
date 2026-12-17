package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// TestRunHelperProcess is the child-process half of
// TestExecuteRunSurfacesFinalSnapshotFailure: when REWIND_TEST_SABOTAGE_STORE
// is set it replaces the store directory with a plain file (so every later
// PutFile fails) and exits 0. It is skipped in normal test runs.
func TestRunHelperProcess(t *testing.T) {
	dir := os.Getenv("REWIND_TEST_SABOTAGE_STORE")
	if dir == "" {
		t.Skip("helper process only")
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("sabotaged"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

// A failed final snapshot must be surfaced as an error, not silently
// swallowed: the run record is still saved, but ExecuteRun reports the
// capture failure explicitly.
func TestExecuteRunSurfacesFinalSnapshotFailure(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := store.New(filepath.Join(rw, "store"))
	t.Setenv("REWIND_TEST_SABOTAGE_STORE", st.Dir)

	var out, errBuf bytes.Buffer
	command := []string{os.Args[0], "-test.run", "^TestRunHelperProcess$"}
	run, exitCode, err := ExecuteRun(root, rw, st, command, RunOptions{
		Interval: 20 * time.Millisecond,
		Stdout:   &out,
		Stderr:   &errBuf,
	})
	if err == nil {
		t.Fatalf("final snapshot failure must be surfaced as an error (run=%+v exit=%d)\nstdout:\n%s\nstderr:\n%s",
			run.ID, exitCode, out.String(), errBuf.String())
	}
	if !strings.Contains(err.Error(), "final snapshot") {
		t.Fatalf("error must name the final snapshot failure, got: %v", err)
	}
	if exitCode != 0 {
		t.Fatalf("child exit code = %d, want 0 (the failure is the capture, not the child)", exitCode)
	}
	runs, lerr := session.LoadRuns(rw)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("run record must still be saved despite the final capture failure, got %d run(s)", len(runs))
	}
}
