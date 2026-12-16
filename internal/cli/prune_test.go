package cli

import (
	"bytes"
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
