package cli

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
)

func TestRecoverInterruptedRestoreUsesSavedIgnoreRules(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "settings.local"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("tracked before"), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init failed: %s", errOut.String())
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	before, err := snapshot.Capture(root, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := before.Files["settings.local"]; !ok {
		t.Fatal("fixture path should be tracked before the interrupted restore")
	}
	oldIgnore, err := e.st.Get(before.Files[".gitignore"].Hash)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate the restore having replaced .gitignore, changed one file, and
	// deleted another just before its process was interrupted.
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("settings.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "settings.local"), []byte("partial restore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "tracked.txt")); err != nil {
		t.Fatal(err)
	}
	j := restoreJournal{Version: 1, State: "applying", StartedAt: time.Now(), Before: before}
	if err := writeRestoreJournal(e.restoreJournalPath(), j); err != nil {
		t.Fatal(err)
	}

	recovered, err := e.recoverInterruptedRestore()
	if err != nil {
		t.Fatal(err)
	}
	if !recovered {
		t.Fatal("recovery should report that it rolled back an interrupted restore")
	}
	for name, want := range map[string]string{"settings.local": "before", "tracked.txt": "tracked before"} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Errorf("%s after recovery = %q, err=%v; want %q", name, got, err, want)
		}
	}
	gotIgnore, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil || !bytes.Equal(gotIgnore, oldIgnore) {
		t.Errorf(".gitignore after recovery = %q, err=%v; want %q", gotIgnore, err, oldIgnore)
	}
	if _, err := os.Lstat(e.restoreJournalPath()); !os.IsNotExist(err) {
		t.Errorf("recovery journal should be removed, stat err=%v", err)
	}
}

func TestRestoreWithBackupRejectsStalePlan(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init failed: %s", errOut.String())
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("planned"), 0o644); err != nil {
		t.Fatal(err)
	}
	planned, err := snapshot.Capture(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := session.Run{ID: "planrun1", Command: []string{"agent"}, StartedAt: time.Now()}
	target := session.Step{RunID: run.ID, Index: 1, CreatedAt: time.Now(), Manifest: planned}
	run.Steps = []session.Step{target}
	if err := session.SaveRun(e.rwDir, run); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("changed after preview"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := e.restoreWithBackup([]session.Run{run}, target, target.ID(), &planned); err == nil || !strings.Contains(err.Error(), "changed after the rewind plan") {
		t.Fatalf("stale plan should be refused, got %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "tracked.txt"))
	if err != nil || string(got) != "changed after preview" {
		t.Fatalf("stale plan changed workspace: got %q, err=%v", got, err)
	}
}

const (
	killHelperEnabledEnv = "AGENT_REWIND_TEST_INTERRUPTED_RESTORE_HELPER"
	killHelperRootEnv    = "AGENT_REWIND_TEST_INTERRUPTED_RESTORE_ROOT"
	killHelperMarkerEnv  = "AGENT_REWIND_TEST_INTERRUPTED_RESTORE_MARKER"
)

// TestInterruptedRestoreRecoversAfterKilledLockHolder is an end-to-end
// regression test for a process killed mid-restore: the child holds the OS
// advisory lock with an "applying" journal and a partially mutated
// workspace, the parent kills it, and the next ordinary command (list)
// must acquire the now-released lock, roll the workspace back to the
// pre-restore manifest, and remove the journal. Killing a separate
// process (rather than simulating the state in-process) proves the
// kernel releases the lock on process death on Windows, macOS, and
// Linux alike.
func TestInterruptedRestoreRecoversAfterKilledLockHolder(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ready")
	rwDir := filepath.Join(root, ".rewind")
	journalPath := filepath.Join(rwDir, restoreJournalName)

	// Build the child's environment without inheriting any REWIND_ROOT
	// or helper variables an earlier test may have left behind; the
	// explicit values appended last are the only ones that matter.
	childEnv := make([]string, 0, len(os.Environ())+3)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "REWIND_ROOT=") ||
			strings.HasPrefix(kv, killHelperEnabledEnv+"=") ||
			strings.HasPrefix(kv, killHelperRootEnv+"=") ||
			strings.HasPrefix(kv, killHelperMarkerEnv+"=") {
			continue
		}
		childEnv = append(childEnv, kv)
	}
	childEnv = append(childEnv,
		"REWIND_ROOT="+root,
		killHelperEnabledEnv+"=1",
		killHelperRootEnv+"="+root,
		killHelperMarkerEnv+"="+marker,
	)

	var childOut, childErr bytes.Buffer
	cmd := exec.Command(os.Args[0],
		"-test.run=^TestInterruptedRestoreKillHelper$",
		"-test.count=1",
		"-test.timeout=10m",
		"-test.v",
	)
	cmd.Env = childEnv
	cmd.Stdout = &childOut
	cmd.Stderr = &childErr
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting kill helper: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	waited := false
	t.Cleanup(func() {
		if waited {
			return
		}
		_ = cmd.Process.Kill()
		<-done
		waited = true
	})

	// The marker is written only after the journal has been written,
	// the workspace is partially mutated, and the advisory lock is held,
	// so observing it means the child is parked at the kill point.
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			waited = true
			t.Fatalf("kill helper exited before creating marker (err=%v)\nstdout:\n%s\nstderr:\n%s", err, childOut.String(), childErr.String())
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			err := <-done
			waited = true
			t.Fatalf("timed out waiting for kill helper marker (wait err=%v)\nstdout:\n%s\nstderr:\n%s", err, childOut.String(), childErr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Lock, journal, and partial mutation must all be in effect through
	// the kill; verify each before pulling the trigger.
	if lk, err := acquireLock(rwDir); err == nil {
		lk.Release()
		t.Fatalf("kill helper created marker without holding the advisory lock")
	}
	if _, err := os.Lstat(journalPath); err != nil {
		t.Fatalf("kill helper marker created but journal missing: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(root, ".gitignore")); err != nil || string(got) != "settings.local\n" {
		t.Fatalf("pre-kill .gitignore = %q, err=%v; want partial-restore content", got, err)
	}

	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("killing helper: %v", err)
	}
	if err := <-done; err == nil {
		waited = true
		t.Fatalf("kill helper exited cleanly instead of being killed\nstdout:\n%s\nstderr:\n%s", childOut.String(), childErr.String())
	}
	waited = true

	withRoot(t, root)
	var out, errOut bytes.Buffer
	if code := Run([]string{"list"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("list after killed helper = %d\nstdout:\n%s\nstderr:\n%s\nhelper stdout:\n%s\nhelper stderr:\n%s", code, out.String(), errOut.String(), childOut.String(), childErr.String())
	}
	if !strings.Contains(errOut.String(), "recovered the workspace") {
		t.Errorf("list should report recovery, stderr = %q", errOut.String())
	}
	for name, want := range map[string]string{
		".gitignore":     "ignored-before.txt\n",
		"settings.local": "before",
		"tracked.txt":    "tracked before",
	} {
		got, err := os.ReadFile(filepath.Join(root, name))
		if err != nil || string(got) != want {
			t.Errorf("%s after recovery = %q, err=%v; want %q", name, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "partial.txt")); !os.IsNotExist(err) {
		t.Errorf("partial-restore file should be removed by recovery, stat err=%v", err)
	}
	if _, err := os.Lstat(journalPath); !os.IsNotExist(err) {
		t.Errorf("recovery journal should be removed, stat err=%v", err)
	}
}

// TestInterruptedRestoreKillHelper is not a standalone test: in ordinary
// test runs it skips immediately. The parent test above re-executes this
// test binary with killHelperEnabledEnv=1, at which point it stages a
// mid-restore workspace, holds the advisory lock, signals readiness via
// the marker file, and blocks until the parent kills the process.
func TestInterruptedRestoreKillHelper(t *testing.T) {
	if os.Getenv(killHelperEnabledEnv) != "1" {
		t.Skip("only runs as the killed-child helper for TestInterruptedRestoreRecoversAfterKilledLockHolder")
	}
	root := os.Getenv(killHelperRootEnv)
	marker := os.Getenv(killHelperMarkerEnv)
	if root == "" || marker == "" {
		t.Fatalf("kill helper requires %s and %s", killHelperRootEnv, killHelperMarkerEnv)
	}
	if err := os.Setenv("REWIND_ROOT", root); err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}

	beforeFiles := map[string]string{
		".gitignore":     "ignored-before.txt\n",
		"settings.local": "before",
		"tracked.txt":    "tracked before",
	}
	for name, content := range beforeFiles {
		if err := os.WriteFile(filepath.Join(e.root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{e.rwDir, filepath.Join(e.rwDir, "store"), filepath.Join(e.rwDir, "runs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	before, err := snapshot.Capture(e.root, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name := range beforeFiles {
		if _, ok := before.Files[name]; !ok {
			t.Fatalf("pre-restore capture missing %s", name)
		}
	}

	// Mirror restoreWithBackup's ordering: hold the OS lock, write the
	// applying journal, then partially apply the restore. The journal data
	// file is synced before rename, but this does not claim power-loss
	// durability for directory metadata or the other restore artifacts.
	lk, err := acquireLock(e.rwDir)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Release() // unreachable when killed; the OS releases the lock on process exit

	if err := writeRestoreJournal(e.restoreJournalPath(), restoreJournal{
		Version: 1, State: "applying", StartedAt: time.Now(), Before: before,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, ".gitignore"), []byte("settings.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(e.root, "settings.local"), []byte("partial restore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.root, "tracked.txt")); err != nil {
		t.Fatal(err)
	}
	partialPath := filepath.Join(e.root, "partial.txt")
	if err := os.WriteFile(partialPath, []byte("partial restore"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(partialPath, 0o444); err != nil {
		t.Fatal(err)
	}

	// Marker last: once it exists the parent knows the lock is held,
	// the journal has been written, and the mutations above are visible.
	if err := os.WriteFile(marker, []byte("ready\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-time.After(5 * time.Minute):
		t.Fatal("parent did not kill the interrupted-restore helper within five minutes")
	}
}

const (
	restoreBoundaryEnabledEnv = "AGENT_REWIND_TEST_RESTORE_BOUNDARY_HELPER"
	restoreBoundaryRootEnv    = "AGENT_REWIND_TEST_RESTORE_BOUNDARY_ROOT"
	restoreBoundaryMarkerEnv  = "AGENT_REWIND_TEST_RESTORE_BOUNDARY_MARKER"
	restoreBoundaryStageEnv   = "AGENT_REWIND_TEST_RESTORE_BOUNDARY_STAGE"
)

func cloneManifest(m snapshot.Manifest) snapshot.Manifest {
	clone := m
	clone.Files = make(map[string]snapshot.Entry, len(m.Files))
	for p, entry := range m.Files {
		clone.Files[p] = entry
	}
	clone.Ignored = append([]string(nil), m.Ignored...)
	clone.Preserve = append([]string(nil), m.Preserve...)
	return clone
}

// TestInterruptedRestoreMutationBoundaries kills a child while the real
// restore path is paused at each mutation boundary, then verifies that normal
// CLI startup recovers the exact pre-restore tree. It covers the restore path
// and a second recovery attempt after recovery itself is interrupted.
func TestInterruptedRestoreMutationBoundaries(t *testing.T) {
	cases := []struct{ name, stage string }{
		{"restore-after-delete-extras", "restore-after-delete-extras"},
		{"restore-after-temp-written", "restore-after-temp-written"},
		{"replace-before-chmod", "restore-after-replace-before-chmod"},
		{"restore-after-dir-cleanup", "restore-after-dir-cleanup"},
		{"file-to-dir-cleanup", "restore-after-dir-cleanup"},
		{"after-restore-before-journal-removal", "after-restore-before-journal-removal"},
		{"recovery-after-delete-extras", "recovery-after-delete-extras"},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) { runRestoreBoundaryCase(t, tc.name, tc.stage) })
	}
}

func runRestoreBoundaryCase(t *testing.T, name, stage string) {
	t.Helper()
	root := t.TempDir()
	marker := filepath.Join(t.TempDir(), "ready")
	withRoot(t, root)
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored-before.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "settings.local"), []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("tracked before"), 0o644); err != nil {
		t.Fatal(err)
	}
	if name == "restore-after-dir-cleanup" {
		dir := filepath.Join(root, "toreplace")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "child.txt"), []byte("child before"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if name == "file-to-dir-cleanup" {
		if err := os.WriteFile(filepath.Join(root, "toreplace"), []byte("file before"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if name == "restore-after-delete-extras" {
		if err := os.WriteFile(filepath.Join(root, "extra.txt"), []byte("extra"), 0o644); err != nil {
			t.Fatal(err)
		}
		readonly := filepath.Join(root, "readonly-extra.txt")
		if err := os.WriteFile(readonly, []byte("readonly extra"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(readonly, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init failed: %s", errOut.String())
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	before, err := snapshot.Capture(root, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := before.Files["settings.local"]; !ok {
		t.Fatal("fixture capture omitted settings.local")
	}
	if name == "restore-after-delete-extras" && runtime.GOOS == "windows" && before.Files["readonly-extra.txt"].Mode&0o200 != 0 {
		t.Fatal("Windows read-only extra fixture was captured as writable")
	}

	if name == "recovery-after-delete-extras" {
		if err := writeRestoreJournal(e.restoreJournalPath(), restoreJournal{
			Version: 1, State: "applying", StartedAt: time.Now(), Before: before,
		}); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("settings.local\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "settings.local"), []byte("partial restore"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(root, "tracked.txt")); err != nil {
			t.Fatal(err)
		}
		partial := filepath.Join(root, "partial.txt")
		if err := os.WriteFile(partial, []byte("partial restore"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(partial, 0o444); err != nil {
			t.Fatal(err)
		}
	} else {
		targetManifest := cloneManifest(before)
		switch name {
		case "restore-after-delete-extras":
			delete(targetManifest.Files, "extra.txt")
			delete(targetManifest.Files, "readonly-extra.txt")
			delete(targetManifest.Files, "tracked.txt")
		case "restore-after-dir-cleanup":
			delete(targetManifest.Files, "toreplace/child.txt")
			for p := range targetManifest.Files {
				if strings.HasPrefix(p, "toreplace/") {
					delete(targetManifest.Files, p)
				}
			}
		case "file-to-dir-cleanup":
			delete(targetManifest.Files, "toreplace")
			childContent := []byte("child in new dir")
			childHash, err := e.st.Put(childContent)
			if err != nil {
				t.Fatal(err)
			}
			targetManifest.Files["toreplace/child.txt"] = snapshot.Entry{Hash: childHash, Size: int64(len(childContent)), Mode: 0o644}
		case "restore-after-temp-written", "replace-before-chmod":
		case "after-restore-before-journal-removal":
			delete(targetManifest.Files, "tracked.txt")
		default:
			t.Fatalf("unknown restore boundary case %q", name)
		}
		content := []byte("target")
		hash, err := e.st.Put(content)
		if err != nil {
			t.Fatal(err)
		}
		mode := before.Files["settings.local"].Mode
		if name == "restore-after-temp-written" || name == "replace-before-chmod" {
			mode = 0o444
		}
		targetManifest.Files["settings.local"] = snapshot.Entry{Hash: hash, Size: int64(len(content)), Mode: mode}
		if name == "restore-after-dir-cleanup" {
			fileContent := []byte("file replaces directory")
			fileHash, err := e.st.Put(fileContent)
			if err != nil {
				t.Fatal(err)
			}
			targetManifest.Files["toreplace"] = snapshot.Entry{Hash: fileHash, Size: int64(len(fileContent)), Mode: 0o644}
		}
		run := session.Run{ID: session.NewRunID(), Command: []string{"test-agent"}, StartedAt: time.Now()}
		target := session.Step{RunID: run.ID, Index: 1, CreatedAt: time.Now(), Manifest: targetManifest}
		run.Steps = []session.Step{target}
		if err := session.SaveRun(e.rwDir, run); err != nil {
			t.Fatal(err)
		}
	}

	childEnv := make([]string, 0, len(os.Environ())+4)
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "REWIND_ROOT=") ||
			strings.HasPrefix(kv, restoreBoundaryEnabledEnv+"=") ||
			strings.HasPrefix(kv, restoreBoundaryRootEnv+"=") ||
			strings.HasPrefix(kv, restoreBoundaryMarkerEnv+"=") ||
			strings.HasPrefix(kv, restoreBoundaryStageEnv+"=") {
			continue
		}
		childEnv = append(childEnv, kv)
	}
	childEnv = append(childEnv,
		"REWIND_ROOT="+root,
		restoreBoundaryEnabledEnv+"=1",
		restoreBoundaryRootEnv+"="+root,
		restoreBoundaryMarkerEnv+"="+marker,
		restoreBoundaryStageEnv+"="+stage,
	)
	var childOut, childErr bytes.Buffer
	cmd := exec.Command(os.Args[0], "-test.run=^TestRestoreBoundaryKillHelper$", "-test.count=1", "-test.timeout=5m")
	cmd.Env, cmd.Stdout, cmd.Stderr = childEnv, &childOut, &childErr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper at %s: %v", stage, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	waited := false
	t.Cleanup(func() {
		if !waited {
			_ = cmd.Process.Kill()
			<-done
			waited = true
		}
	})
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		select {
		case err := <-done:
			waited = true
			t.Fatalf("helper exited before %s checkpoint (err=%v)\nstdout:\n%s\nstderr:\n%s", stage, err, childOut.String(), childErr.String())
		default:
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			err := <-done
			waited = true
			t.Fatalf("timed out waiting for %s checkpoint (err=%v)\nstdout:\n%s\nstderr:\n%s", stage, err, childOut.String(), childErr.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if lk, err := acquireLock(e.rwDir); err == nil {
		lk.Release()
		t.Fatalf("child reached %s without holding the workspace lock", stage)
	}
	if _, err := os.Lstat(e.restoreJournalPath()); err != nil {
		t.Fatalf("journal missing at %s checkpoint: %v", stage, err)
	}
	checkBoundaryWorkspace(t, root, name, stage)
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("kill helper at %s: %v", stage, err)
	}
	if err := <-done; err == nil {
		waited = true
		t.Fatalf("helper exited cleanly instead of being killed at %s", stage)
	}
	waited = true

	var recoveredOut, recoveredErr bytes.Buffer
	if code := Run([]string{"list"}, strings.NewReader(""), &recoveredOut, &recoveredErr); code != 0 {
		t.Fatalf("list after interruption = %d\nstdout:\n%s\nstderr:\n%s", code, recoveredOut.String(), recoveredErr.String())
	}
	if !strings.Contains(recoveredErr.String(), "recovered the workspace") {
		t.Fatalf("list should report recovery, stderr=%q", recoveredErr.String())
	}
	got, err := snapshot.Capture(root, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !manifestsEqual(before, got) {
		t.Fatalf("workspace after %s recovery does not match its pre-restore manifest", stage)
	}
	if _, err := os.Lstat(e.restoreJournalPath()); !os.IsNotExist(err) {
		t.Errorf("recovery journal should be removed after %s, stat err=%v", stage, err)
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if strings.HasPrefix(entry.Name(), ".rewind-restore-") {
			t.Errorf("orphaned restore temp remains after %s: %s", stage, path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkBoundaryWorkspace(t *testing.T, root, name, stage string) {
	t.Helper()
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatalf("read %s at %s: %v", name, stage, err)
		}
		return string(b)
	}
	noFile := func(name string) {
		t.Helper()
		if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
			t.Fatalf("%s should be absent at %s, stat err=%v", name, stage, err)
		}
	}
	switch name {
	case "restore-after-delete-extras":
		noFile("extra.txt")
		noFile("readonly-extra.txt")
		noFile("tracked.txt")
	case "restore-after-temp-written":
		if got := read("settings.local"); got != "before" {
			t.Fatalf("target changed before atomic replace: %q", got)
		}
		found := false
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".rewind-restore-") {
				got, err := os.ReadFile(filepath.Join(root, entry.Name()))
				if err != nil || string(got) != "target" {
					t.Fatalf("restore temp content = %q, err=%v; want target bytes", got, err)
				}
				found = true
			}
		}
		if !found {
			t.Fatal("expected a fully written sibling restore temp at checkpoint")
		}
	case "replace-before-chmod":
		// Atomic replacement already happened (new content in place) but the
		// final chmod to the target mode has not run yet.
		if got := read("settings.local"); got != "target" {
			t.Fatalf("content should already be replaced at checkpoint: %q", got)
		}
		info, err := os.Stat(filepath.Join(root, "settings.local"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() == 0o444 {
			t.Fatalf("mode already applied at checkpoint (perm=%o); want pre-chmod state", info.Mode().Perm())
		}
	case "restore-after-dir-cleanup", "file-to-dir-cleanup":
		noFile("toreplace")
	case "after-restore-before-journal-removal":
		if got := read("settings.local"); got != "target" {
			t.Fatalf("target content at final-mutation checkpoint = %q; want target", got)
		}
		noFile("tracked.txt")
	case "recovery-after-delete-extras":
		noFile("partial.txt")
		if got := read("settings.local"); got != "partial restore" {
			t.Fatalf("recovery should be paused before restoring settings.local, got %q", got)
		}
		noFile("tracked.txt")
	default:
		t.Fatalf("unknown checkpoint %q", stage)
	}
}

func TestRestoreBoundaryKillHelper(t *testing.T) {
	if os.Getenv(restoreBoundaryEnabledEnv) != "1" {
		t.Skip("only runs as a killed-child helper for TestInterruptedRestoreMutationBoundaries")
	}
	root := os.Getenv(restoreBoundaryRootEnv)
	marker := os.Getenv(restoreBoundaryMarkerEnv)
	stage := os.Getenv(restoreBoundaryStageEnv)
	if root == "" || marker == "" || stage == "" {
		t.Fatal("restore boundary helper requires root, marker, and stage")
	}
	if err := os.Setenv("REWIND_ROOT", root); err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	checkpoint := func(got string) {
		if got != stage {
			return
		}
		if err := os.WriteFile(marker, []byte("ready\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		select {} // The parent kills this process at the requested boundary.
	}
	if stage == "recovery-after-delete-extras" {
		_, err := e.recoverInterruptedRestoreCheckpoint(checkpoint)
		if err != nil {
			t.Fatalf("recovery stopped before checkpoint: %v", err)
		}
		t.Fatal("recovery completed without reaching the requested checkpoint")
	}
	runs, err := e.loadRuns()
	if err != nil || len(runs) == 0 || len(runs[len(runs)-1].Steps) == 0 {
		t.Fatalf("load restore target: runs=%d, err=%v", len(runs), err)
	}
	run := runs[len(runs)-1]
	target := run.Steps[len(run.Steps)-1]
	if err := e.restoreWithBackupCheckpoint(runs, target, target.ID(), nil, checkpoint); err != nil {
		t.Fatalf("restore stopped before checkpoint: %v", err)
	}
	t.Fatal("restore completed without reaching the requested checkpoint")
}
