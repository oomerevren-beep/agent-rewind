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

func runJSON(t *testing.T, runID string, command ...[]string) []byte {
	t.Helper()
	cmd := []string{"x"}
	if len(command) > 0 {
		cmd = command[0]
	}
	b, _ := json.Marshal(session.Run{ID: runID, Command: cmd, StartedAt: time.Now()})
	return b
}

func stepJSON(t *testing.T, runID string, idx int, files map[string]snapshot.Entry) []byte {
	t.Helper()
	b, _ := json.Marshal(session.Step{RunID: runID, Index: idx, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: files}})
	return b
}

func envelopeFor(t *testing.T, run session.Run, step session.Step) []byte {
	t.Helper()
	b, _ := json.Marshal(bundleMeta{Format: bundleFormat, ExportedAt: time.Now(), Run: run, Step: step})
	return b
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestImportRejectsMissingBlob(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	present := "present-content"
	presentHash := sha256Hex(present)
	missingHash := sha256Hex("missing-content")
	files := map[string]snapshot.Entry{
		"a.txt": {Hash: presentHash, Size: int64(len(present)), Mode: 0o644},
		"b.txt": {Hash: missingHash, Size: 15, Mode: 0o644},
	}
	run := session.Run{ID: "runmiss1", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: "runmiss1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: files}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runmiss1/run.json", runJSON(t, "runmiss1", run.Command)},
		{"runs/runmiss1/steps/0001.json", stepJSON(t, "runmiss1", 1, files)},
		{"blobs/" + presentHash[:2] + "/" + presentHash, []byte(present)},
	})
	var out, errBuf bytes.Buffer
	code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf)
	if code == 0 {
		t.Fatalf("bundle referencing a missing blob must be rejected:\n%s", out.String())
	}
	st := store.New(filepath.Join(root, ".rewind", "store"))
	if st.Has(presentHash) {
		t.Fatal("rejected bundle must not commit any blob")
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", "runmiss1")); !os.IsNotExist(err) {
		t.Fatal("rejected bundle must not install the run")
	}
}

func TestImportRejectsEnvelopeStepMismatch(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	run := session.Run{ID: "runenvm1", Command: []string{"agent"}, StartedAt: time.Now()}
	// envelope claims step 7, staged steps only contain step 1
	step7 := session.Step{RunID: "runenvm1", Index: 7, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step7)},
		{"runs/runenvm1/run.json", runJSON(t, "runenvm1", run.Command)},
		{"runs/runenvm1/steps/0001.json", stepJSON(t, "runenvm1", 1, map[string]snapshot.Entry{})},
	})
	var out, errBuf bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatalf("envelope step with no matching staged step must be rejected:\n%s", out.String())
	}
}

func TestImportRejectsRunJSONMismatch(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	run := session.Run{ID: "runx1", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: "runx1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runx1/run.json", runJSON(t, "otherrun9", run.Command)}, // ID disagrees with envelope/dir
		{"runs/runx1/steps/0001.json", stepJSON(t, "runx1", 1, map[string]snapshot.Entry{})},
	})
	var out, errBuf bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatalf("run.json/envelope id mismatch must be rejected:\n%s", out.String())
	}
}

func TestImportAcceptsBlobAlreadyInLocalStore(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	st := store.New(filepath.Join(root, ".rewind", "store"))
	h, _ := st.Put([]byte("already-local"))
	files := map[string]snapshot.Entry{"a.txt": {Hash: h, Size: 13, Mode: 0o644}}
	run := session.Run{ID: "runlocal1", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: "runlocal1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: files}}
	// bundle deliberately contains NO blob entries: the local store has it
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runlocal1/run.json", runJSON(t, "runlocal1", run.Command)},
		{"runs/runlocal1/steps/0001.json", stepJSON(t, "runlocal1", 1, files)},
	})
	out.Reset()
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("import with locally-present blob must succeed:\n%s\n%s", out.String(), errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", "runlocal1", "run.json")); err != nil {
		t.Fatalf("run not installed: %v", err)
	}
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

func TestImportRejectsBackslashAndIgnoredManifestPaths(t *testing.T) {
	// backslash path (Windows separator smuggled into a slash-format manifest)
	root := t.TempDir()
	withRoot(t, root)
	bsHash := sha256Hex("hook-content")
	files := map[string]snapshot.Entry{`.git\hooks\pre-commit`: {Hash: bsHash, Size: 12, Mode: 0o644}}
	run := session.Run{ID: "runbs1", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: "runbs1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: files}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runbs1/run.json", runJSON(t, "runbs1", run.Command)},
		{"runs/runbs1/steps/0001.json", stepJSON(t, "runbs1", 1, files)},
		{"blobs/" + bsHash[:2] + "/" + bsHash, []byte("hook-content")},
	})
	var out, errBuf bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatalf("backslash manifest path must be rejected:\n%s", out.String())
	}

	// path the user explicitly ignores locally
	root2 := t.TempDir()
	withRoot(t, root2)
	os.WriteFile(filepath.Join(root2, ".gitignore"), []byte("locally-ignored.txt\n"), 0o644)
	igHash := sha256Hex("ignored-content")
	files2 := map[string]snapshot.Entry{"locally-ignored.txt": {Hash: igHash, Size: 15, Mode: 0o644}}
	run2 := session.Run{ID: "runign1", Command: []string{"agent"}, StartedAt: time.Now()}
	step2 := session.Step{RunID: "runign1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: files2}}
	bundle2 := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run2, step2)},
		{"runs/runign1/run.json", runJSON(t, "runign1", run2.Command)},
		{"runs/runign1/steps/0001.json", stepJSON(t, "runign1", 1, files2)},
		{"blobs/" + igHash[:2] + "/" + igHash, []byte("ignored-content")},
	})
	out.Reset()
	if code := Run([]string{"import", bundle2}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatalf("manifest path matched by local .gitignore must be rejected:\n%s", out.String())
	}
}

func TestExportWarnsOnCredentialLikeContentAndCommand(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errBuf bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("init: %s", errBuf.String())
	}
	rw := filepath.Join(root, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	fakeKey := "AKIAIOSFODNN7EXAMPLE"
	fakeToken := "ghp_1234567890abcdefghijABCD"
	h, _ := st.Put([]byte("aws_key = " + fakeKey + "\n"))
	r := session.Run{ID: "runcred2", Command: []string{"agent", "--token", fakeToken}, StartedAt: time.Now(),
		Steps: []session.Step{{RunID: "runcred2", Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{
			Version: 1, Files: map[string]snapshot.Entry{"notes.txt": {Hash: h}},
		}}}}
	if err := session.SaveRun(rw, r); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	code := Run([]string{"export", "r1s1", "--out", filepath.Join(root, "x.tar.gz")}, strings.NewReader(""), &out, &errBuf)
	if code != 0 {
		t.Fatalf("export: %s\n%s", out.String(), errBuf.String())
	}
	s := out.String()
	if !strings.Contains(s, "notes.txt") || !strings.Contains(strings.ToLower(s), "credential") {
		t.Fatalf("export must warn about credential-like content in notes.txt:\n%s", s)
	}
	if !strings.Contains(strings.ToLower(s), "command") {
		t.Fatalf("export must warn about credential-like command line:\n%s", s)
	}
	if strings.Contains(s, fakeKey) || strings.Contains(s, fakeToken) {
		t.Fatal("export warnings must never print the matched secrets")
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
