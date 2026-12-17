package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
)

// A plan (and --dry-run) must never present a restore as executable when
// the current live ignore rules would make Restore refuse it.
func TestPlanPreflightRejectsLiveIgnoredTarget(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init: %s", errOut.String())
	}
	e, err := newEnv(strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tracked.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	target, err := snapshot.Capture(root, e.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	run := session.Run{ID: "planrun2", Command: []string{"agent"}, StartedAt: time.Now(),
		Steps: []session.Step{{RunID: "planrun2", Index: 1, CreatedAt: time.Now(), Manifest: target}}}
	if err := session.SaveRun(e.rwDir, run); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	errOut.Reset()
	if code := Run([]string{"plan", "r1s1"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("plan before ignore change must succeed:\n%s\n%s", out.String(), errOut.String())
	}

	// Live rules now ignore a path the target manifest contains.
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("tracked.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Restore(root, e.st, target); err == nil {
		t.Fatal("premise: Restore itself must refuse a live-ignored target path")
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"plan", "r1s1"}, strings.NewReader(""), &out, &errOut); code == 0 {
		t.Fatalf("plan must refuse a target the live ignore rules reject:\n%s", out.String())
	}
	if !strings.Contains(errOut.String(), "tracked.txt") {
		t.Fatalf("plan refusal should name the ignored path, got stderr %q", errOut.String())
	}
	out.Reset()
	errOut.Reset()
	if code := Run([]string{"goto", "r1s1", "--dry-run"}, strings.NewReader(""), &out, &errOut); code == 0 {
		t.Fatalf("--dry-run must refuse the same unexecutable plan:\n%s", out.String())
	}
	if b, err := os.ReadFile(filepath.Join(root, "tracked.txt")); err != nil || string(b) != "v1" {
		t.Fatalf("tracked.txt changed: %q, err=%v", b, err)
	}
}
