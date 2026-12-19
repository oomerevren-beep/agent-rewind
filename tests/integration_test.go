// Package integration_test exercises the built rewind binary end-to-end
// against a fake coding agent (testdata/fakeagent): record -> timeline ->
// rewind -> undo-the-rewind via auto-backup -> fork -> export/import -> doctor.
package integration_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func build(t *testing.T, repoRoot, pkg, outName string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), outName)
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = repoRoot
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("building %s: %v\n%s", pkg, err, b)
	}
	return out
}

type runner struct {
	t    *testing.T
	bin  string
	proj string
}

func (r runner) run(args ...string) (string, int) {
	return r.runEnv(nil, "", args...)
}

func (r runner) runEnv(env []string, stdin string, args ...string) (string, int) {
	r.t.Helper()
	cmd := exec.Command(r.bin, args...)
	cmd.Dir = r.proj
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	b, err := cmd.CombinedOutput()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			r.t.Fatalf("running %v: %v\n%s", args, err, b)
		}
	}
	return string(b), code
}

func (r runner) must(args ...string) string {
	r.t.Helper()
	out, code := r.run(args...)
	if code != 0 {
		r.t.Fatalf("%v exited %d:\n%s", args, code, out)
	}
	return out
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertFile(t *testing.T, dir, name, want string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatalf("reading %s: %v", name, err)
	}
	if string(b) != want {
		t.Fatalf("%s = %q, want %q", name, b, want)
	}
}

func assertAbsent(t *testing.T, dir, name string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist (stat err=%v)", name, err)
	}
}

func TestEndToEnd(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rewindBin := build(t, repoRoot, ".", "rewind.exe")
	fakeBin := build(t, repoRoot, "./testdata/fakeagent", "fakeagent.exe")

	proj := t.TempDir()
	writeFile(t, proj, "main.txt", "original main\n")
	writeFile(t, proj, "todelete.txt", "precious\n")
	writeFile(t, proj, ".env", "SECRET=baseline\n") // sensitive: must never be captured/restored
	r := runner{t: t, bin: rewindBin, proj: proj}

	// init + recorded run
	if out := r.must("init"); !strings.Contains(out, "initialized") {
		t.Fatalf("init output: %s", out)
	}
	out, code := r.run("run", "--interval", "100ms", "--", fakeBin)
	if code != 0 {
		t.Fatalf("run exit %d:\n%s", code, out)
	}
	for _, want := range []string{"agent: wrote step1.txt", "[agent-rewind] step 2", "[agent-rewind] step 3", "agent: oops, broke the build"} {
		if !strings.Contains(out, want) {
			t.Fatalf("run output missing %q:\n%s", want, out)
		}
	}

	// timeline + show
	tl := r.must("timeline")
	for _, want := range []string{"r1s1", "+step1.txt", "~main.txt"} {
		if !strings.Contains(tl, want) {
			t.Fatalf("timeline missing %q:\n%s", want, tl)
		}
	}
	if !strings.Contains(tl, "-todelete.txt") {
		t.Fatalf("timeline should show todelete.txt deleted:\n%s", tl)
	}
	if sh := r.must("show", "2"); !strings.Contains(sh, "step1.txt") || !strings.Contains(sh, "agent: wrote step1.txt") {
		t.Fatalf("show 2 unexpected:\n%s", sh)
	}

	// rewind to baseline (step 1 of the only/original run)
	r.must("1", "--yes")
	assertFile(t, proj, "main.txt", "original main\n")
	assertFile(t, proj, "todelete.txt", "precious\n")
	assertAbsent(t, proj, "step1.txt")
	assertAbsent(t, proj, "wrong.txt")
	assertAbsent(t, proj, "step2.txt")
	// .env was never tracked, so rewind must leave it exactly as-is
	assertFile(t, proj, ".env", "SECRET=baseline\n")
	writeFile(t, proj, ".env", "SECRET=changed\n")

	// the pre-rewind state was auto-saved as a backup run (r2): undo the rewind
	if lst := r.must("list"); !strings.Contains(lst, "auto-backup") && !strings.Contains(lst, "rewind goto 1") {
		t.Fatalf("expected backup run in list:\n%s", lst)
	}
	r.must("r2s1", "--yes")
	assertFile(t, proj, "main.txt", "modified by agent (wrong direction)\n")
	assertFile(t, proj, "wrong.txt", "this file should not exist after rewind\n")
	assertFile(t, proj, ".env", "SECRET=changed\n") // still untouched by restore

	// fork from r1s2 (just after step1.txt was created), re-running the agent
	out, code = r.run("fork", "r1s2", "--", fakeBin)
	if code != 0 {
		t.Fatalf("fork exit %d:\n%s", code, out)
	}
	if tl := r.must("timeline"); !strings.Contains(tl, "forked from") {
		t.Fatalf("timeline should mention fork parent:\n%s", tl)
	}
	assertFile(t, proj, "step1.txt", "created by agent step 1\n")

	// export r1s3 -> import into a fresh project -> goto the exported step
	bundle := filepath.Join(t.TempDir(), "session.tar.gz")
	r.must("export", "r1s3", "--out", bundle)
	if _, err := os.Stat(bundle); err != nil {
		t.Fatalf("bundle not created: %v", err)
	}
	proj2 := t.TempDir()
	writeFile(t, proj2, "main.txt", "something else entirely\n")
	r2 := runner{t: t, bin: rewindBin, proj: proj2}
	r2.must("init")
	imp, code := r2.run("import", bundle)
	if code != 0 {
		t.Fatalf("import exit %d:\n%s", code, imp)
	}
	m := regexp.MustCompile(`rewind (\S+) --yes`).FindStringSubmatch(imp)
	if m == nil {
		t.Fatalf("import output should suggest the goto command:\n%s", imp)
	}
	r2.must("goto", m[1], "--yes")
	assertFile(t, proj2, "main.txt", "modified by agent (wrong direction)\n")
	assertFile(t, proj2, "step1.txt", "created by agent step 1\n")
	assertFile(t, proj2, "todelete.txt", "precious\n")
	assertAbsent(t, proj2, "wrong.txt")

	// doctor + UI prompt smoke (q quits) + exit-code propagation
	if d := r.must("doctor"); !strings.Contains(d, "healthy") {
		t.Fatalf("doctor:\n%s", d)
	}
	out, code = r.runEnv(nil, "q\n", "ui")
	if code != 0 || !strings.Contains(out, "timeline") {
		t.Fatalf("ui prompt smoke: exit %d\n%s", code, out)
	}
	// UI fork with a quoted argument: the quote must group "hello world"
	// into ONE argv entry, and the fork must execute.
	out, code = r.runEnv(nil, "1\n3\n"+fakeBin+" \"hello world\"\nq\n", "ui")
	if code != 0 || !strings.Contains(out, "fork: workspace at step") {
		t.Fatalf("ui quoted fork: exit %d\n%s", code, out)
	}
	out, code = r.runEnv([]string{"FAKEAGENT_EXIT=3"}, "", "run", "--", fakeBin)
	if code != 3 {
		t.Fatalf("child exit code should propagate as 3, got %d:\n%s", code, out)
	}
}

// Fork restores the workspace before starting the new command. When that
// command cannot even start, fork must say so plainly, exit 2, and leave
// the workspace at the fork step — with the pre-fork state preserved in
// the auto-backup run.
func TestForkWithUnstartableCommandLeavesWorkspaceAtForkStep(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rewindBin := build(t, repoRoot, ".", "rewind.exe")
	fakeBin := build(t, repoRoot, "./testdata/fakeagent", "fakeagent.exe")

	proj := t.TempDir()
	writeFile(t, proj, "main.txt", "original main\n")
	writeFile(t, proj, "todelete.txt", "precious\n")
	r := runner{t: t, bin: rewindBin, proj: proj}
	r.must("init")
	if out, code := r.run("run", "--interval", "100ms", "--", fakeBin); code != 0 {
		t.Fatalf("run exit %d:\n%s", code, out)
	}
	// Diverge the workspace after the run: if fork restores first, this
	// state must be gone afterwards (and preserved as the auto-backup).
	writeFile(t, proj, "main.txt", "post-run mess\n")

	out, code := r.run("fork", "r1s2", "--", "agent-rewind-no-such-command-xyz-123")
	if code != 2 {
		t.Fatalf("fork with unstartable command: exit %d, want 2:\n%s", code, out)
	}
	for _, want := range []string{"could not be started", "did not start", "r1s2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("fork output missing %q:\n%s", want, out)
		}
	}
	// Workspace sits exactly at r1s2: step1.txt created, main.txt original,
	// later agent damage absent, deleted file revived.
	assertFile(t, proj, "main.txt", "original main\n")
	assertFile(t, proj, "step1.txt", "created by agent step 1\n")
	assertFile(t, proj, "todelete.txt", "precious\n")
	assertAbsent(t, proj, "wrong.txt")
	assertAbsent(t, proj, "step2.txt")
	// Timeline now shows the original run, the auto-backup of the pre-fork
	// state, and the fork attempt's own recorded run.
	tl := r.must("timeline")
	if n := len(regexp.MustCompile(`(?m)^run r\d+`).FindAllString(tl, -1)); n < 3 {
		t.Fatalf("want original + auto-backup + fork attempt runs (>=3), timeline:\n%s", tl)
	}
}
