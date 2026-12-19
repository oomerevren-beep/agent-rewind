package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
)

func TestFailedStepSaveDoesNotPublishCompletion(t *testing.T) {
	rw := filepath.Join(t.TempDir(), ".rewind")
	run := Run{ID: "test", Incomplete: true, Steps: []Step{{RunID: "test", Index: 1}}}
	if err := SaveRun(rw, run); err != nil {
		t.Fatal(err)
	}
	// Block the next step's destination with a directory.
	if err := os.Mkdir(filepath.Join(runDir(rw, run.ID), "steps", "0002.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	run.Steps = append(run.Steps, Step{RunID: run.ID, Index: 2})
	run.Incomplete = false
	run.FinishedAt = time.Now()
	if err := SaveRun(rw, run); err == nil {
		t.Fatal("expected step save to fail")
	}
	runs, err := LoadRuns(rw)
	if err != nil || len(runs) != 1 {
		t.Fatalf("load previous run: runs=%d err=%v", len(runs), err)
	}
	if !runs[0].Incomplete || !runs[0].FinishedAt.IsZero() {
		t.Fatalf("failed save published completion: %+v", runs[0])
	}
}

func TestSaveLoadAndResolve(t *testing.T) {
	root := t.TempDir()
	rw := filepath.Join(root, ".rewind")
	mk := func(id string, started time.Time, steps int) Run {
		r := Run{ID: id, Command: []string{"fake-agent"}, StartedAt: started}
		for i := 1; i <= steps; i++ {
			r.Steps = append(r.Steps, Step{
				RunID: id, Index: i, CreatedAt: started,
				Manifest: snapshot.Manifest{Files: map[string]snapshot.Entry{}},
			})
		}
		return r
	}
	r1 := mk("r1", time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), 2)
	r2 := mk("r2", time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC), 3)
	if err := SaveRun(rw, r1); err != nil {
		t.Fatal(err)
	}
	if err := SaveRun(rw, r2); err != nil {
		t.Fatal(err)
	}
	// log file round trip
	if err := os.MkdirAll(filepath.Join(rw, "runs"), 0o755); err != nil {
		t.Fatal(err)
	}

	runs, err := LoadRuns(rw)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 || runs[0].ID != "r1" || runs[1].ID != "r2" {
		t.Fatalf("runs order wrong: %+v", runs)
	}
	if len(runs[1].Steps) != 3 {
		t.Fatalf("r2 steps = %d, want 3 (manifests must persist)", len(runs[1].Steps))
	}

	// numeric ref -> latest run
	run, step, err := ResolveStep(runs, "2")
	if err != nil || run.ID != "r2" || step.Index != 2 {
		t.Fatalf("numeric resolve: run=%s step=%+v err=%v", run.ID, step, err)
	}
	// run+step ref
	run, step, err = ResolveStep(runs, "r1s2")
	if err != nil || run.ID != "r1" || step.Index != 2 {
		t.Fatalf("r1s2 resolve: run=%s step=%+v err=%v", run.ID, step, err)
	}
	// unique prefix of step id
	if _, _, err := ResolveStep(runs, "r2s"); err == nil {
		t.Fatal("ambiguous prefix r2s must error")
	}
	if _, _, err := ResolveStep(runs, "9"); err == nil {
		t.Fatal("out-of-range step must error")
	}
	if _, _, err := ResolveStep(runs, "nope"); err == nil {
		t.Fatal("unknown ref must error")
	}
}

func TestResolveDisplayID(t *testing.T) {
	mk := func(id string, started time.Time, steps int) Run {
		r := Run{ID: id, Command: []string{"x"}, StartedAt: started}
		for i := 1; i <= steps; i++ {
			r.Steps = append(r.Steps, Step{RunID: id, Index: i, CreatedAt: started,
				Manifest: snapshot.Manifest{Files: map[string]snapshot.Entry{}}})
		}
		return r
	}
	runs := []Run{
		mk("20260101-100000-aaaa01", time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), 1),
		mk("20260101-110000-bbbb02", time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC), 2),
	}
	run, step, err := ResolveStep(runs, "r2s2")
	if err != nil || run.ID != "20260101-110000-bbbb02" || step.Index != 2 {
		t.Fatalf("r2s2: run=%s step=%+v err=%v", run.ID, step, err)
	}
	if got := DisplayID(runs, runs[1].Steps[0]); got != "r2s1" {
		t.Fatalf("DisplayID = %s, want r2s1", got)
	}
	if _, _, err := ResolveStep(runs, "r9s1"); err == nil {
		t.Fatal("r9s1 must error")
	}
}

func TestLoadRunsMissingDir(t *testing.T) {
	runs, err := LoadRuns(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil || runs != nil {
		t.Fatalf("missing runs dir: runs=%v err=%v, want nil,nil", runs, err)
	}
}

func TestStepIDFormat(t *testing.T) {
	s := Step{RunID: "r2", Index: 3}
	if s.ID() != "r2s3" {
		t.Fatalf("ID() = %s, want r2s3", s.ID())
	}
}
