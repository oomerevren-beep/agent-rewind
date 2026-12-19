package cli

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// These helpers allow the test to terminate only its own recorder process.
func TestInterruptedRecorderHelper(t *testing.T) {
	root := os.Getenv("REWIND_TEST_INTERRUPT_ROOT")
	if root == "" {
		t.Skip("helper process only")
	}
	rw := filepath.Join(root, ".rewind")
	_, _, err := ExecuteRun(root, rw, store.New(filepath.Join(rw, "store")),
		[]string{os.Args[0], "-test.run", "^TestInterruptedChildHelper$"}, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedChildHelper(t *testing.T) {
	root := os.Getenv("REWIND_TEST_INTERRUPT_ROOT")
	if root == "" {
		t.Skip("helper process only")
	}
	dir := filepath.Join(root, ".rewind")
	if err := os.WriteFile(filepath.Join(dir, "ready"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "done"), nil, 0o600)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("timed out waiting for test release")
}

func TestRecorderKilledLeavesRunIncomplete(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("REWIND_TEST_INTERRUPT_ROOT", root)
	cmd := exec.Command(os.Args[0], "-test.run", "^TestInterruptedRecorderHelper$")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		_ = os.WriteFile(filepath.Join(rw, "release"), nil, 0o600)
	}()
	waitFor := func(name string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(rw, name)); err == nil {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", name)
	}
	waitFor("ready") // The baseline has been saved and the child has started.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if err := os.WriteFile(filepath.Join(rw, "release"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	waitFor("done")
	runs, err := session.LoadRuns(rw)
	if err != nil || len(runs) != 1 {
		t.Fatalf("load interrupted run: runs=%d err=%v", len(runs), err)
	}
	if !runs[0].Incomplete || !runs[0].FinishedAt.IsZero() {
		t.Fatalf("interrupted run must remain incomplete and unfinished: %+v", runs[0])
	}
	e := env{root: root, rwDir: rw}
	for name, render := range map[string]func(*bytes.Buffer) error{
		"list":     func(b *bytes.Buffer) error { return e.cmdList(b) },
		"timeline": func(b *bytes.Buffer) error { return e.cmdTimeline(b) },
		"show":     func(b *bytes.Buffer) error { return e.cmdShow([]string{"r1s1"}, b) },
	} {
		var out bytes.Buffer
		if err := render(&out); err != nil || !strings.Contains(out.String(), "recording incomplete") {
			t.Errorf("%s should show incomplete recording: %v\n%s", name, err, out.String())
		}
	}
}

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

// TestRunHelperProcessRecordSabotage is the child-process half of the
// poll-tick recording-failure tests. REWIND_TEST_RECORD_SABOTAGE selects the
// failure mode ("capture" or "save"); companion env vars carry the store
// dir, runs dir, and workspace root. The child sabotages recording for a
// window, restores it, changes files, and exits 0. Skipped in normal runs.
func TestRunHelperProcessRecordSabotage(t *testing.T) {
	mode := os.Getenv("REWIND_TEST_RECORD_SABOTAGE")
	if mode == "" {
		t.Skip("helper process only")
	}
	root := os.Getenv("REWIND_TEST_SABOTAGE_ROOT")
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	switch mode {
	case "capture":
		storeDir := os.Getenv("REWIND_TEST_SABOTAGE_STORE")
		if err := os.RemoveAll(storeDir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(storeDir, []byte("sabotaged"), 0o644); err != nil {
			t.Fatal(err)
		}
		write("a.txt", "changed while recording was sabotaged")
		time.Sleep(300 * time.Millisecond)
		if err := os.Remove(storeDir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(storeDir, 0o755); err != nil {
			t.Fatal(err)
		}
		write("b.txt", "after recovery")
		time.Sleep(150 * time.Millisecond)
	case "save":
		runsDir := os.Getenv("REWIND_TEST_SABOTAGE_RUNS")
		matches, err := filepath.Glob(filepath.Join(runsDir, "*", "run.json"))
		if err != nil || len(matches) != 1 {
			t.Fatalf("want exactly one run.json, got %v (%v)", matches, err)
		}
		runJSON := matches[0]
		if err := os.RemoveAll(runJSON); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(runJSON, 0o755); err != nil {
			t.Fatal(err)
		}
		write("b.txt", "trigger step during broken save")
		time.Sleep(300 * time.Millisecond)
		if err := os.RemoveAll(runJSON); err != nil {
			t.Fatal(err)
		}
		write("c.txt", "after save recovery")
		time.Sleep(150 * time.Millisecond)
	default:
		t.Fatalf("unknown sabotage mode %q", mode)
	}
	os.Exit(0)
}

// A failed poll-tick snapshot capture must be visible, not silently skipped:
// the user gets a warning, recording recovers on the next successful tick,
// and the persisted run is marked incomplete so the gap is not hidden.
func TestExecuteRunWarnsAndMarksIncompleteOnPollCaptureFailure(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := store.New(filepath.Join(rw, "store"))
	t.Setenv("REWIND_TEST_RECORD_SABOTAGE", "capture")
	t.Setenv("REWIND_TEST_SABOTAGE_STORE", st.Dir)
	t.Setenv("REWIND_TEST_SABOTAGE_ROOT", root)

	var out, errBuf bytes.Buffer
	command := []string{os.Args[0], "-test.run", "^TestRunHelperProcessRecordSabotage$"}
	run, exitCode, err := ExecuteRun(root, rw, st, command, RunOptions{
		Interval: 20 * time.Millisecond,
		Stdout:   &out,
		Stderr:   &errBuf,
	})
	if err != nil {
		t.Fatalf("a recovered poll capture failure must not fail the run, got err=%v\nstderr:\n%s", err, errBuf.String())
	}
	if exitCode != 0 {
		t.Fatalf("child exit code = %d, want 0\nstderr:\n%s", exitCode, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "warning: snapshot capture failed") {
		t.Fatalf("poll capture failure must produce a visible warning\nstderr:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "recovered") {
		t.Fatalf("recording recovery must be reported\nstderr:\n%s", errBuf.String())
	}
	runs, lerr := session.LoadRuns(rw)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("want the recorded run, got %d run(s)", len(runs))
	}
	if !runs[0].Incomplete {
		t.Fatalf("run with failed poll captures must be marked incomplete\nstderr:\n%s", errBuf.String())
	}
	last := runs[0].Steps[len(runs[0].Steps)-1]
	if _, ok := last.Manifest.Files["b.txt"]; !ok {
		t.Fatalf("post-recovery change must be recorded in the final manifest, got files %v", last.Manifest.Files)
	}
}

// A failed per-step SaveRun during polling must likewise be visible and mark
// the run incomplete, even though later saves (and the final save) succeed.
func TestExecuteRunWarnsAndMarksIncompleteOnPollSaveFailure(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := store.New(filepath.Join(rw, "store"))
	t.Setenv("REWIND_TEST_RECORD_SABOTAGE", "save")
	t.Setenv("REWIND_TEST_SABOTAGE_RUNS", filepath.Join(rw, "runs"))
	t.Setenv("REWIND_TEST_SABOTAGE_ROOT", root)

	var out, errBuf bytes.Buffer
	command := []string{os.Args[0], "-test.run", "^TestRunHelperProcessRecordSabotage$"}
	run, exitCode, err := ExecuteRun(root, rw, st, command, RunOptions{
		Interval: 20 * time.Millisecond,
		Stdout:   &out,
		Stderr:   &errBuf,
	})
	if err != nil {
		t.Fatalf("a recovered step-save failure must not fail the run, got err=%v\nstderr:\n%s", err, errBuf.String())
	}
	if exitCode != 0 {
		t.Fatalf("child exit code = %d, want 0\nstderr:\n%s", exitCode, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "warning: step record save failed") {
		t.Fatalf("poll step-save failure must produce a visible warning\nstderr:\n%s", errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "recovered") {
		t.Fatalf("recording recovery must be reported\nstderr:\n%s", errBuf.String())
	}
	runs, lerr := session.LoadRuns(rw)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(runs) != 1 || runs[0].ID != run.ID {
		t.Fatalf("want the recorded run, got %d run(s)", len(runs))
	}
	if !runs[0].Incomplete {
		t.Fatalf("run with failed step saves must be marked incomplete\nstderr:\n%s", errBuf.String())
	}
	last := runs[0].Steps[len(runs[0].Steps)-1]
	if _, ok := last.Manifest.Files["c.txt"]; !ok {
		t.Fatalf("post-recovery change must be recorded in the final manifest, got files %v", last.Manifest.Files)
	}
}

// A command that cannot even be started (e.g. no such executable) must be
// reported as a launch failure, not disguised as a completed run with
// exit 1. The run record still persists (baseline step, exit 127) so the
// attempt stays visible in the timeline.
func TestExecuteRunCommandThatCannotStart(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	if err := os.MkdirAll(rw, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	st := store.New(filepath.Join(rw, "store"))

	var out, errBuf bytes.Buffer
	_, exitCode, err := ExecuteRun(root, rw, st,
		[]string{"agent-rewind-no-such-command-xyz-123"},
		RunOptions{Stdout: &out, Stderr: &errBuf})
	if err == nil || !errors.Is(err, errLaunchFailed) {
		t.Fatalf("launch failure must surface as errLaunchFailed, got err=%v exit=%d\nstderr:\n%s", err, exitCode, errBuf.String())
	}
	if exitCode != 127 {
		t.Fatalf("exit code = %d, want 127 for a command that could not start", exitCode)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "before" {
		t.Fatalf("workspace must be untouched, a.txt = %q", got)
	}
	runs, lerr := session.LoadRuns(rw)
	if lerr != nil {
		t.Fatal(lerr)
	}
	if len(runs) != 1 || runs[0].ExitCode != 127 || len(runs[0].Steps) != 1 {
		t.Fatalf("failed launch must still record its baseline run, got %+v", runs)
	}
}
