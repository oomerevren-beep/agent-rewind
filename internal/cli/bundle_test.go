package cli

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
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

func readBundleEntries(t *testing.T, bundle string) map[string][]byte {
	t.Helper()
	f, err := os.Open(bundle)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return entries
		}
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		entries[h.Name] = b
	}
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

func TestImportRejectsNonRegularTarEntry(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	if err := tw.WriteHeader(&tar.Header{Name: "runs/evil/link", Typeflag: tar.TypeSymlink, Linkname: "../../outside", Mode: 0o777}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(t.TempDir(), "link.tar.gz")
	if err := os.WriteFile(bundle, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 || !strings.Contains(errBuf.String(), "unsupported bundle entry type") {
		t.Fatalf("non-regular tar entry must be rejected: code=%d stderr=%s", code, errBuf.String())
	}
	if _, err := os.Lstat(filepath.Join(root, "outside")); !os.IsNotExist(err) {
		t.Fatalf("archive link must not create an outside path: %v", err)
	}
}

func TestImportRejectsUnknownBundleFormat(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	bundle := makeBundle(t, []zipEntry{{"rewind-session.json", []byte(`{"format":"rewind-session/99"}`)}})
	var out, errBuf bytes.Buffer
	code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf)
	if code == 0 || !strings.Contains(errBuf.String(), "unsupported bundle format") {
		t.Fatalf("unknown format must fail closed: code=%d stderr=%s", code, errBuf.String())
	}
	if n := countFiles(t, filepath.Join(root, ".rewind", "store")); n != 0 {
		t.Fatalf("unknown-format bundle committed %d files", n)
	}
}

func TestImportRejectsDuplicateTarEntries(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", []byte(`{}`)},
		{"rewind-session.json", []byte(`{"format":"rewind-session/1"}`)},
	})
	var out, errBuf bytes.Buffer
	code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf)
	if code == 0 || !strings.Contains(errBuf.String(), "duplicate bundle entry") {
		t.Fatalf("duplicate entries should be rejected, code=%d stderr=%s", code, errBuf.String())
	}
	if n := countFiles(t, filepath.Join(root, ".rewind", "store")); n != 0 {
		t.Fatalf("rejected bundle left store files: %d", n)
	}
}

func TestImportEnforcesArchiveLimits(t *testing.T) {
	content := []byte(strings.Repeat("x", 128))
	cases := []struct {
		name    string
		get     func() func()
		entries []zipEntry
	}{
		{
			name: "compressed bytes",
			get: func() func() {
				old := maxBundleCompressedBytes
				maxBundleCompressedBytes = 1
				return func() { maxBundleCompressedBytes = old }
			},
			entries: []zipEntry{{"rewind-session.json", []byte(`{}`)}},
		},
		{
			name: "per-entry uncompressed bytes",
			get: func() func() {
				old := maxBundleEntryBytes
				maxBundleEntryBytes = 16
				return func() { maxBundleEntryBytes = old }
			},
			entries: []zipEntry{{"runs/x/run.json", content}},
		},
		{
			name:    "entry count",
			get:     func() func() { old := maxBundleEntries; maxBundleEntries = 1; return func() { maxBundleEntries = old } },
			entries: []zipEntry{{"runs/x/a", []byte("a")}, {"runs/x/b", []byte("b")}},
		},
		{
			name: "total uncompressed bytes",
			get: func() func() {
				old := maxBundleTotalBytes
				maxBundleTotalBytes = 32
				return func() { maxBundleTotalBytes = old }
			},
			entries: []zipEntry{{"runs/x/a", content}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			withRoot(t, root)
			bundle := makeBundle(t, tc.entries)
			restore := tc.get()
			defer restore()
			var out, errBuf bytes.Buffer
			if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 {
				t.Fatalf("limit should reject bundle: stdout=%s stderr=%s", out.String(), errBuf.String())
			}
			if n := countFiles(t, filepath.Join(root, ".rewind", "store")); n != 0 {
				t.Fatalf("rejected bundle committed %d files", n)
			}
		})
	}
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

func TestImportRejectsTruncatedBlobWithoutSideEffects(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	full := []byte("complete blob payload")
	hash := sha256Hex(string(full))
	files := map[string]snapshot.Entry{"file.txt": {Hash: hash, Size: int64(len(full)), Mode: 0o644}}
	run := session.Run{ID: "runtrunc1", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: run.ID, Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{Version: 1, Files: files}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/" + run.ID + "/run.json", runJSON(t, run.ID, run.Command)},
		{"runs/" + run.ID + "/steps/0001.json", stepJSON(t, run.ID, 1, files)},
		{"blobs/" + hash[:2] + "/" + hash, full[:8]},
	})
	var out, errBuf bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errBuf); code == 0 {
		t.Fatal("truncated/corrupt blob must be rejected")
	}
	if n := countFiles(t, filepath.Join(root, ".rewind", "store")); n != 0 {
		t.Fatalf("rejected bundle committed %d blobs", n)
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", run.ID)); !os.IsNotExist(err) {
		t.Fatalf("rejected bundle installed run: %v", err)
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

func TestImportRejectsRunCommandMismatch(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	run := session.Run{ID: "runcommand1", Command: []string{"agent", "--safe"}, StartedAt: time.Now()}
	step := session.Step{RunID: run.ID, Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runcommand1/run.json", runJSON(t, run.ID, []string{"agent", "--different"})},
		{"runs/runcommand1/steps/0001.json", stepJSON(t, run.ID, 1, map[string]snapshot.Entry{})},
	})
	var out, errOut bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errOut); code == 0 {
		t.Fatalf("command metadata mismatch must be rejected:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", run.ID)); !os.IsNotExist(err) {
		t.Fatalf("mismatched run must not be installed, stat err=%v", err)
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

func TestExportFilteredBundleRedactsAndPreservesExcludedPaths(t *testing.T) {
	source := t.TempDir()
	withRoot(t, source)
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init: %s", errOut.String())
	}
	rw := filepath.Join(source, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	publicHash, err := st.Put([]byte("bundle content"))
	if err != nil {
		t.Fatal(err)
	}
	privateHash, err := st.Put([]byte("source-only local setting"))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]snapshot.Entry{
		"public.txt":    {Hash: publicHash, Size: 14, Mode: 0o644},
		"private.local": {Hash: privateHash, Size: 25, Mode: 0o644},
	}
	run := session.Run{ID: "runredact1", Name: "private session", Command: []string{"agent", "--private-flag"}, StartedAt: time.Now(),
		Steps: []session.Step{
			{RunID: "runredact1", Index: 1, CreatedAt: time.Now(), Manifest: snapshot.Manifest{Version: 1, Files: files}},
			{RunID: "runredact1", Index: 2, CreatedAt: time.Now(), Manifest: snapshot.Manifest{Version: 1, Files: files}},
		}}
	if err := session.SaveRun(rw, run); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(session.LogPath(rw, run.ID), []byte("private terminal log"), 0o644); err != nil {
		t.Fatal(err)
	}
	bundle := filepath.Join(source, "filtered.rewind.tar.gz")
	out.Reset()
	args := []string{"export", "r1s2", "--step-only", "--no-log", "--redact-command", "--redact-name", "--exclude", "*.local", "--out", bundle}
	if code := Run(args, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("filtered export: %s\n%s", out.String(), errOut.String())
	}
	entries := readBundleEntries(t, bundle)
	if _, ok := entries["runs/"+run.ID+"/output.log"]; ok {
		t.Fatal("--no-log bundle must omit the terminal log")
	}
	var meta bundleMeta
	if err := json.Unmarshal(entries["rewind-session.json"], &meta); err != nil {
		t.Fatal(err)
	}
	if len(meta.Run.Steps) != 0 || len(meta.Step.Manifest.Files) != 1 {
		t.Fatalf("step-only export contains unexpected data: %+v", meta)
	}
	if meta.Run.Name != "[redacted]" || len(meta.Run.Command) != 1 || meta.Run.Command[0] != "[redacted]" {
		t.Fatalf("run metadata was not redacted: name=%q command=%v", meta.Run.Name, meta.Run.Command)
	}
	if _, ok := meta.Step.Manifest.Files["private.local"]; ok {
		t.Fatal("excluded path must be absent from exported manifest")
	}
	if len(meta.Step.Manifest.Preserve) != 1 || meta.Step.Manifest.Preserve[0] != "*.local" {
		t.Fatalf("exclude preservation rule missing: %v", meta.Step.Manifest.Preserve)
	}
	var exportedRun session.Run
	if err := json.Unmarshal(entries["runs/"+run.ID+"/run.json"], &exportedRun); err != nil {
		t.Fatal(err)
	}
	if exportedRun.Name != "[redacted]" || len(exportedRun.Command) != 1 || exportedRun.Command[0] != "[redacted]" {
		t.Fatalf("run.json metadata was not redacted: name=%q command=%v", exportedRun.Name, exportedRun.Command)
	}

	destination := t.TempDir()
	withRoot(t, destination)
	out.Reset()
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("destination init: %s", errOut.String())
	}
	if err := os.WriteFile(filepath.Join(destination, "private.local"), []byte("destination setting"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "remove.txt"), []byte("remove me"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("filtered import: %s\n%s", out.String(), errOut.String())
	}
	if code := Run([]string{"goto", "r1s2", "--yes"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("restore imported step: %s\n%s", out.String(), errOut.String())
	}
	local, err := os.ReadFile(filepath.Join(destination, "private.local"))
	if err != nil || string(local) != "destination setting" {
		t.Fatalf("excluded destination path changed: content=%q err=%v", local, err)
	}
	if _, err := os.Stat(filepath.Join(destination, "remove.txt")); !os.IsNotExist(err) {
		t.Fatalf("non-excluded extra path should be removed, stat err=%v", err)
	}
	public, err := os.ReadFile(filepath.Join(destination, "public.txt"))
	if err != nil || string(public) != "bundle content" {
		t.Fatalf("bundle path was not restored: content=%q err=%v", public, err)
	}
}

func TestImportRejectsRunNameMismatch(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	run := session.Run{ID: "runname1", Name: "exported name", Command: []string{"agent"}, StartedAt: time.Now()}
	step := session.Step{RunID: "runname1", Index: 1, CreatedAt: time.Now(),
		Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}
	otherName, _ := json.Marshal(session.Run{ID: "runname1", Name: "different name", Command: []string{"agent"}, StartedAt: time.Now()})
	bundle := makeBundle(t, []zipEntry{
		{"rewind-session.json", envelopeFor(t, run, step)},
		{"runs/runname1/run.json", otherName},
		{"runs/runname1/steps/0001.json", stepJSON(t, "runname1", 1, map[string]snapshot.Entry{})},
	})
	var out, errOut bytes.Buffer
	if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errOut); code == 0 {
		t.Fatalf("envelope/run.json name mismatch must be rejected:\n%s", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", "runname1")); !os.IsNotExist(err) {
		t.Fatalf("mismatched run must not be installed, stat err=%v", err)
	}
}

func TestImportRejectsUnsafeStepChangePaths(t *testing.T) {
	cases := []struct {
		name string
		step session.Step
	}{
		{"traversal in Added", session.Step{RunID: "runchg1", Index: 1, CreatedAt: time.Now(), Added: []string{"../evil.txt"},
			Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}},
		{"control character in Modified", session.Step{RunID: "runchg2", Index: 1, CreatedAt: time.Now(), Modified: []string{"bad\x01name.txt"},
			Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}},
		{"backslash in Deleted", session.Step{RunID: "runchg3", Index: 1, CreatedAt: time.Now(), Deleted: []string{`sub\file.txt`},
			Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			withRoot(t, root)
			run := session.Run{ID: tc.step.RunID, Command: []string{"agent"}, StartedAt: time.Now()}
			stepBytes, _ := json.Marshal(tc.step)
			bundle := makeBundle(t, []zipEntry{
				{"rewind-session.json", envelopeFor(t, run, tc.step)},
				{"runs/" + tc.step.RunID + "/run.json", runJSON(t, tc.step.RunID, run.Command)},
				{"runs/" + tc.step.RunID + "/steps/0001.json", stepBytes},
			})
			var out, errOut bytes.Buffer
			if code := Run([]string{"import", bundle}, strings.NewReader(""), &out, &errOut); code == 0 {
				t.Fatalf("unsafe step change path must be rejected:\n%s", out.String())
			}
			if _, err := os.Stat(filepath.Join(root, ".rewind", "runs", tc.step.RunID)); !os.IsNotExist(err) {
				t.Fatalf("run with unsafe change paths must not be installed, stat err=%v", err)
			}
		})
	}
}

// Malformed export flags must error, never silently widen the export
// (e.g. a trailing --exclude dropped, a blank --from treated as absent,
// or an extra operand ignored).
func TestExportRejectsMalformedArgs(t *testing.T) {
	root := t.TempDir()
	withRoot(t, root)
	var out, errOut bytes.Buffer
	if code := Run([]string{"init"}, strings.NewReader(""), &out, &errOut); code != 0 {
		t.Fatalf("init: %s", errOut.String())
	}
	rw := filepath.Join(root, ".rewind")
	st := store.New(filepath.Join(rw, "store"))
	h, err := st.Put([]byte("data"))
	if err != nil {
		t.Fatal(err)
	}
	run := session.Run{ID: "runexport1", Command: []string{"agent"}, StartedAt: time.Now(),
		Steps: []session.Step{{RunID: "runexport1", Index: 1, CreatedAt: time.Now(),
			Manifest: snapshot.Manifest{Version: 1, Files: map[string]snapshot.Entry{"a.txt": {Hash: h, Size: 4, Mode: 0o644}}}}}}
	if err := session.SaveRun(rw, run); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing exclude value", []string{"export", "r1s1", "--out", "OUT1", "--exclude"}, "--exclude"},
		{"blank from", []string{"export", "r1s1", "--from", "", "--out", "OUT2"}, "--from"},
		{"blank from equals form", []string{"export", "r1s1", "--from=", "--out", "OUT3"}, "--from"},
		{"extra operand", []string{"export", "r1s1", "extra", "--out", "OUT4"}, "extra"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := make([]string, len(tc.args))
			var outPath string
			for i, a := range tc.args {
				if strings.HasPrefix(a, "OUT") {
					outPath = filepath.Join(root, a+".tar.gz")
					args[i] = outPath
				} else {
					args[i] = a
				}
			}
			out.Reset()
			errOut.Reset()
			if code := Run(args, strings.NewReader(""), &out, &errOut); code == 0 {
				t.Fatalf("malformed export args must fail:\n%s", out.String())
			}
			if combined := out.String() + errOut.String(); !strings.Contains(combined, tc.want) {
				t.Fatalf("error should mention %q, got:\n%s\n%s", tc.want, out.String(), errOut.String())
			}
			if _, err := os.Stat(outPath); !os.IsNotExist(err) {
				t.Fatalf("rejected export must not create a bundle (%s), stat err=%v", outPath, err)
			}
		})
	}
}
