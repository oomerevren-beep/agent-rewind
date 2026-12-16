package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

type zipEntry struct {
	name string
	data []byte
}

func makeBundle(t *testing.T, entries []zipEntry) string {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: e.name, Mode: 0o644, Size: int64(len(e.data)), ModTime: time.Now()}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(e.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "b.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func envelope(t *testing.T, runID string) []byte {
	t.Helper()
	meta := bundleMeta{
		Format: bundleFormat,
		Run:    session.Run{ID: runID, Command: []string{"x"}, StartedAt: time.Now()},
		Step:   session.Step{RunID: runID, Index: 1, Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}},
	}
	b, _ := json.Marshal(meta)
	return b
}

func runJSON(t *testing.T, runID string) []byte {
	t.Helper()
	b, _ := json.Marshal(session.Run{ID: runID, Command: []string{"x"}, StartedAt: time.Now()})
	return b
}

func countFiles(t *testing.T, root string) int {
	t.Helper()
	n := 0
	_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func withRoot(t *testing.T, root string) {
	t.Helper()
	os.Setenv("REWIND_ROOT", root)
	t.Cleanup(func() { os.Unsetenv("REWIND_ROOT") })
}

func TestImportRejectsOversizedBundleWithoutSideEffects(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	old := maxBundleTotalBytes
	maxBundleTotalBytes = 16
	defer func() { maxBundleTotalBytes = old }()

	content := []byte(strings.Repeat("A", 4096))
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelope(t, "runbig1")},
		{"runs/runbig1/run.json", runJSON(t, "runbig1")},
		{"blobs/" + hash[:2] + "/" + hash, content},
	})
	var out, errBuf bytes.Buffer
	code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("oversized bundle must be rejected, output:\n%s", out.String())
	}
	if n := countFiles(t, filepath.Join(root, ".rewind", "store")); n != 0 {
		t.Fatalf("store must stay empty after rejected import, found %d blobs", n)
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", "runbig1")); !os.IsNotExist(err) {
		t.Fatal("rejected import must not install the run")
	}
	// no staging leftovers under imports/
	imports := filepath.Join(root, ".rewind", "imports")
	if entries, _ := os.ReadDir(imports); len(entries) != 0 {
		t.Fatalf("staging leftovers under imports/: %v", entries)
	}
}

func TestImportRejectsManifestTraversal(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	badStep := session.Step{RunID: "runevil", Index: 1, Manifest: snapshot.Manifest{
		Version: 1,
		Files:   map[string]snapshot.Entry{"../evil.txt": {Hash: strings.Repeat("a", 64)}},
	}}
	sb, _ := json.Marshal(badStep)
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelope(t, "runevil")},
		{"runs/runevil/run.json", runJSON(t, "runevil")},
		{"runs/runevil/steps/0001.json", sb},
	})
	var out, errBuf bytes.Buffer
	code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("bundle with ../ manifest path must be rejected:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", "runevil")); !os.IsNotExist(err) {
		t.Fatal("malicious run must not be installed")
	}
}

func TestExportWarnsAboutSensitivePaths(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	rw := filepath.Join(root, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	h, _ := st.Put([]byte("SECRET=1"))
	r := session.Run{ID: "runsec1", Command: []string{"agent"}, StartedAt: time.Now(),
		Steps: []session.Step{{RunID: "runsec1", Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{
			Version: 1, Files: map[string]snapshot.Entry{".env": {Hash: h}, "main.go": {Hash: h}},
		}}}}
	if err := session.SaveRun(rw, r); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	code := Run([]string{"export", "r1s1", "--out", filepath.Join(root, "x.tar.gz")}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("export: %s\n%s", out.String(), errBuf.String())
	}
	if !strings.Contains(strings.ToLower(out.String()), "warning") || !strings.Contains(out.String(), ".env") {
		t.Fatalf("export must warn about sensitive path .env:\n%s", out.String())
	}
}
