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
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

func seedStore(t *testing.T, root string) (keepHash, orphanHash string, rw string) {
	t.Helper()
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	rw = filepath.Join(root, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	keepHash, _ = st.Put([]byte("referenced"))
	orphanHash, _ = st.Put([]byte("orphaned blob nobody references"))
	r := session.Run{ID: "runprune1", Command: []string{"agent"}, StartedAt: time.Now(),
		Steps: []session.Step{{RunID: "runprune1", Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{
			Version: 1, Files: map[string]snapshot.Entry{"a.txt": {Hash: keepHash}},
		}}}}
	if err := session.SaveRun(rw, r); err != nil {
		t.Fatal(err)
	}
	return keepHash, orphanHash, rw
}

func TestPruneDryRunThenReal(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	keep, orphan, rw := seedStore(t, root)
	st := store.New(filepath.Join(rw, "store"))

	var out, errBuf bytes.Buffer
	if code := Run([]string{"prune", "--dry-run"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("prune --dry-run: %s\n%s", out.String(), errBuf.String())
	}
	if !st.Has(orphan) {
		t.Fatal("dry-run must not delete anything")
	}
	if !strings.Contains(out.String(), "dry-run") {
		t.Fatalf("dry-run output should say so:\n%s", out.String())
	}

	out.Reset()
	if code := Run([]string{"prune"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("prune: %s\n%s", out.String(), errBuf.String())
	}
	if st.Has(orphan) {
		t.Fatal("unreferenced blob must be pruned")
	}
	if !st.Has(keep) {
		t.Fatal("referenced blob must survive prune")
	}
	if !strings.Contains(out.String(), "pruned") {
		t.Fatalf("prune output should report:\n%s", out.String())
	}
}

func TestPruneAbortsOnCorruptStep(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	keep, orphan, rw := seedStore(t, root)
	// corrupt the only step file: the reference scan must fail closed
	stepFile := filepath.Join(rw, "runs", "runprune1", "steps", "0001.json")
	os.WriteFile(stepFile, []byte("garbage{"), 0o644)
	st := store.New(filepath.Join(rw, "store"))
	var out, errBuf bytes.Buffer
	code := Run([]string{"prune"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("prune must abort when session data is unreadable:\n%s", out.String())
	}
	if !st.Has(keep) || !st.Has(orphan) {
		t.Fatal("aborted prune must not delete any blob")
	}
}

func TestPruneAbortsOnUnreadableRunJSON(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	keep, orphan, rw := seedStore(t, root)
	bogus := filepath.Join(rw, "runs", "bogusrun")
	os.MkdirAll(bogus, 0o755)
	os.WriteFile(filepath.Join(bogus, "run.json"), []byte("not json"), 0o644)
	st := store.New(filepath.Join(rw, "store"))
	var out, errBuf bytes.Buffer
	code := Run([]string{"prune"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("prune must abort when a run.json is unreadable (silently skipped runs would lose references):\n%s", out.String())
	}
	if !st.Has(keep) || !st.Has(orphan) {
		t.Fatal("aborted prune must not delete any blob")
	}
}

func TestPruneRefusesWhenLocked(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	_, orphan, rw := seedStore(t, root)
	lk, err := acquireLock(rw)
	if err != nil {
		t.Fatal(err)
	}
	defer lk.Release()
	st := store.New(filepath.Join(rw, "store"))
	var out, errBuf bytes.Buffer
	code := Run([]string{"prune"}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("prune must refuse while the lock is held:\n%s", out.String())
	}
	if !st.Has(orphan) {
		t.Fatal("locked prune must not delete")
	}
}

func TestPruneOlderThanRetention(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	rw := filepath.Join(root, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	mkRun := func(id string, ageDays int, content string) string {
		h, _ := st.Put([]byte(content))
		started := time.Now().Add(-time.Duration(ageDays) * 24 * time.Hour)
		r := session.Run{ID: id, Command: []string{"agent"}, StartedAt: started, FinishedAt: started.Add(time.Hour),
			Steps: []session.Step{{RunID: id, Index: 1, CreatedAt: started, Manifest: snapshot.Manifest{
				Version: 1, Files: map[string]snapshot.Entry{"f.txt": {Hash: h}},
			}}}}
		if err := session.SaveRun(rw, r); err != nil {
			t.Fatal(err)
		}
		return h
	}
	hOld := mkRun("oldrun01", 100, "old-blob")
	hMid := mkRun("midrun02", 50, "mid-blob")
	hNew := mkRun("newrun03", 0, "new-blob")

	// dry-run first: nothing deleted
	out.Reset()
	if code := Run([]string{"prune", "--older-than", "720h", "--dry-run"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("dry-run retention prune: %s\n%s", out.String(), errBuf.String())
	}
	for _, id := range []string{"oldrun01", "midrun02", "newrun03"} {
		if _, err := os.Stat(filepath.Join(rw, "runs", id)); err != nil {
			t.Fatalf("dry-run deleted run %s", id)
		}
	}
	// real: >30d runs deleted (keeping newest), their blobs then GC'd
	out.Reset()
	if code := Run([]string{"prune", "--older-than", "720h"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("retention prune: %s\n%s", out.String(), errBuf.String())
	}
	for _, id := range []string{"oldrun01", "midrun02"} {
		if _, err := os.Stat(filepath.Join(rw, "runs", id)); !os.IsNotExist(err) {
			t.Fatalf("run %s older than cutoff must be deleted", id)
		}
	}
	if _, err := os.Stat(filepath.Join(rw, "runs", "newrun03")); err != nil {
		t.Fatal("newest run must be kept")
	}
	if st.Has(hOld) || st.Has(hMid) {
		t.Fatal("blobs of deleted runs must be pruned")
	}
	if !st.Has(hNew) {
		t.Fatal("kept run's blob must survive")
	}
}

func TestDoctorWarnsAboutSensitiveTrackedFiles(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	_, _, rw := seedStore(t, root)
	// add a second run whose manifest contains a sensitive-looking path
	st := store.New(filepath.Join(rw, "store"))
	h, _ := st.Put([]byte("SECRET"))
	r := session.Run{ID: "runsens1", Command: []string{"agent"}, StartedAt: time.Now().Add(time.Second),
		Steps: []session.Step{{RunID: "runsens1", Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{
			Version: 1, Files: map[string]snapshot.Entry{".env": {Hash: h}},
		}}}}
	if err := session.SaveRun(rw, r); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	code := Run([]string{"doctor"}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("doctor should still pass (warn only): %s\n%s", out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "sensitive") || !strings.Contains(out.String(), ".env") {
		t.Fatalf("doctor must warn about tracked .env:\n%s", out.String())
	}
}
