package snapshot

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureAndDiff(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "a.txt", "one")
	write(t, root, "sub/b.txt", "two")
	write(t, root, "node_modules/junk.js", "ignored")
	write(t, root, "ignored.log", "log")
	os.WriteFile(filepath.Join(root, ".rewindignore"), []byte("*.log\n"), 0o644)

	m1, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m1.Files["node_modules/junk.js"]; ok {
		t.Fatal("node_modules must be excluded by default")
	}
	if _, ok := m1.Files["ignored.log"]; ok {
		t.Fatal(".rewindignore *.log must be excluded")
	}
	if _, ok := m1.Files["a.txt"]; !ok {
		t.Fatal("a.txt missing from manifest")
	}

	// mutate: modify a, delete b, add c
	write(t, root, "a.txt", "one-modified")
	os.Remove(filepath.Join(root, "sub", "b.txt"))
	write(t, root, "c.txt", "new")

	m2, err := Capture(root, st, &m1)
	if err != nil {
		t.Fatal(err)
	}
	d := Diff(m1, m2)
	contains := func(list []string, want string) bool {
		for _, v := range list {
			if v == want {
				return true
			}
		}
		return false
	}
	if !contains(d.Modified, "a.txt") {
		t.Fatalf("Modified should contain a.txt, got %v", d.Modified)
	}
	if !contains(d.Deleted, "sub/b.txt") {
		t.Fatalf("Deleted should contain sub/b.txt, got %v", d.Deleted)
	}
	if !contains(d.Added, "c.txt") {
		t.Fatalf("Added should contain c.txt, got %v", d.Added)
	}
}

func TestRestoreRevertsTree(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "a.txt", "one")
	write(t, root, "sub/b.txt", "two")

	m1, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "a.txt", "broken")
	write(t, root, "bad/new.txt", "junk")
	os.Remove(filepath.Join(root, "sub", "b.txt"))

	if err := Restore(root, st, m1); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(root, "a.txt"))
	if string(a) != "one" {
		t.Fatalf("a.txt = %q, want one", a)
	}
	b, err := os.ReadFile(filepath.Join(root, "sub", "b.txt"))
	if err != nil || string(b) != "two" {
		t.Fatalf("sub/b.txt restored wrong: %q err %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(root, "bad", "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("added file bad/new.txt should be removed, stat err = %v", err)
	}
}

func TestRestoreRemovesReadOnlyExtra(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "tracked.txt", "tracked")
	target, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	extra := filepath.Join(root, "readonly-extra.txt")
	write(t, root, "readonly-extra.txt", "remove me")
	t.Cleanup(func() { _ = os.Chmod(extra, 0o666) })
	if err := os.Chmod(extra, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := Restore(root, st, target); err != nil {
		t.Fatalf("restore with read-only extra: %v", err)
	}
	if _, err := os.Lstat(extra); !os.IsNotExist(err) {
		t.Fatalf("read-only extra should be deleted, stat err=%v", err)
	}
}

func has(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}

func makeSymlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink creation not permitted here: %v", err)
	}
}

func TestCaptureDetectsSameSizeSameMtimeChange(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	fixed := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	write(t, root, "a.txt", "AAAA")
	os.Chtimes(filepath.Join(root, "a.txt"), fixed, fixed)
	m1, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Same size, same mtime, different content: the size+mtime cache must
	// NOT hide this change.
	write(t, root, "a.txt", "BBBB")
	os.Chtimes(filepath.Join(root, "a.txt"), fixed, fixed)
	m2, err := Capture(root, st, &m1)
	if err != nil {
		t.Fatal(err)
	}
	if m1.Files["a.txt"].Hash == m2.Files["a.txt"].Hash {
		t.Fatal("same-size/same-mtime content change was missed (stale hash cache)")
	}
	if !has(Diff(m1, m2).Modified, "a.txt") {
		t.Fatalf("Diff should report a.txt modified, got %+v", Diff(m1, m2))
	}
}

func TestCaptureRejectsFileChangedDuringHash(t *testing.T) {
	root := t.TempDir()
	write(t, root, "a.txt", "before")
	changed := false
	_, err := captureWithHashHook(root, nil, nil, nil, false, func(p string) {
		if filepath.Base(p) != "a.txt" || changed {
			return
		}
		changed = true
		if err := os.WriteFile(p, []byte("after-content"), 0o644); err != nil {
			t.Errorf("changing file after its hash: %v", err)
		}
	})
	if err == nil {
		t.Fatal("capture must fail instead of recording a file changed during hashing")
	}
	if !changed {
		t.Fatal("capture did not hash the test file")
	}
}

func TestDiffDetectsModeOnlyChange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows does not expose unix permission bits")
	}
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "run.sh", "#!/bin/sh\n")
	os.Chmod(filepath.Join(root, "run.sh"), 0o644)
	m1, _ := Capture(root, st, nil)
	os.Chmod(filepath.Join(root, "run.sh"), 0o755)
	m2, _ := Capture(root, st, &m1)
	if !has(Diff(m1, m2).Modified, "run.sh") {
		t.Fatalf("mode-only change must appear in Diff, got %+v", Diff(m1, m2))
	}
}

func TestRestoreAppliesMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows does not expose unix permission bits")
	}
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "run.sh", "#!/bin/sh\necho hi\n")
	os.Chmod(filepath.Join(root, "run.sh"), 0o755)
	m1, _ := Capture(root, st, nil)
	write(t, root, "run.sh", "broken\n")
	os.Chmod(filepath.Join(root, "run.sh"), 0o600)
	if err := Restore(root, st, m1); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(root, "run.sh"))
	if info.Mode().Perm() != 0o755 {
		t.Fatalf("mode after restore = %o, want 755", info.Mode().Perm())
	}
}

func TestRestoreAppliesMtime(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	fixed := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	write(t, root, "a.txt", "one")
	os.Chtimes(filepath.Join(root, "a.txt"), fixed, fixed)
	m1, _ := Capture(root, st, nil)
	write(t, root, "a.txt", "two-changed")
	if err := Restore(root, st, m1); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(filepath.Join(root, "a.txt"))
	if info.ModTime().Unix() != fixed.Unix() {
		t.Fatalf("mtime after restore = %v, want %v", info.ModTime(), fixed)
	}
}

func TestRestoreRejectsSymlinkedParent(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	makeSymlink(t, outside, filepath.Join(root, "linkdir"))
	st := store.New(filepath.Join(root, ".rewind", "store"))
	h, _ := st.Put([]byte("evil"))
	m := Manifest{Files: map[string]Entry{"linkdir/evil.txt": {Hash: h, Size: 4, Mode: 0o644}}}
	if err := Restore(root, st, m); err == nil {
		t.Fatal("restore through a symlinked parent directory must be rejected")
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("file escaped the workspace: outside/evil.txt exists (err=%v)", err)
	}
}

func TestRestoreReplacesSymlinkFileWithoutFollowing(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, outside, "target.txt", "OUTSIDE")
	makeSymlink(t, filepath.Join(outside, "target.txt"), filepath.Join(root, "link.txt"))
	st := store.New(filepath.Join(root, ".rewind", "store"))
	h, _ := st.Put([]byte("restored"))
	m := Manifest{Files: map[string]Entry{"link.txt": {Hash: h, Size: 8, Mode: 0o644}}}
	if err := Restore(root, st, m); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "link.txt"))
	if string(b) != "restored" {
		t.Fatalf("link.txt = %q, want restored (regular file)", b)
	}
	ob, _ := os.ReadFile(filepath.Join(outside, "target.txt"))
	if string(ob) != "OUTSIDE" {
		t.Fatalf("outside target was overwritten: %q", ob)
	}
	if li, _ := os.Lstat(filepath.Join(root, "link.txt")); li.Mode()&os.ModeSymlink != 0 {
		t.Fatal("link.txt should now be a regular file, not a symlink")
	}
}

func TestCaptureExcludesSensitiveFiles(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	for _, f := range []string{".env", ".env.local", "id_rsa", "cert.key", "server.pem", "code.go", ".env.example"} {
		write(t, root, f, "x")
	}
	m, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{".env", ".env.local", "id_rsa", "cert.key", "server.pem"} {
		if _, ok := m.Files[bad]; ok {
			t.Fatalf("%s must be excluded by default (sensitive)", bad)
		}
	}
	for _, good := range []string{"code.go", ".env.example"} {
		if _, ok := m.Files[good]; !ok {
			t.Fatalf("%s should be tracked", good)
		}
	}
}

func TestCaptureHonorsGitignore(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "secret.txt", "x")
	write(t, root, "public.txt", "y")
	os.WriteFile(filepath.Join(root, ".gitignore"), []byte("secret.txt\n"), 0o644)
	m, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Files["secret.txt"]; ok {
		t.Fatal(".gitignore'd file must be excluded from capture")
	}
	if _, ok := m.Files["public.txt"]; !ok {
		t.Fatal("public.txt should be tracked")
	}
}

func TestCaptureHonorsIgnoreNegationAndDirectoryRules(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	for name, content := range map[string]string{
		"drop.log":               "ignored",
		"important.log":          "included by negation",
		"ignored-dir/hidden.txt": "ignored directory child",
		"cache/drop.txt":         "ignored directory child",
		"cache/keep.txt":         "included by negation",
		"src/cache/keep.txt":     "not matched by root-anchored rules",
	} {
		write(t, root, name, content)
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("*.log\n!important.log\nignored-dir/\n/cache/\n!/cache/\n/cache/*\n!/cache/keep.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"drop.log", "ignored-dir/hidden.txt", "cache/drop.txt"} {
		if _, ok := m.Files[p]; ok {
			t.Fatalf("%s should be ignored, captured: %v", p, m.Ignored)
		}
	}
	for _, p := range []string{"important.log", "cache/keep.txt", "src/cache/keep.txt"} {
		if _, ok := m.Files[p]; !ok {
			t.Fatalf("%s should be re-included, rules: %v", p, m.Ignored)
		}
	}
}

func TestRestorePreservesPathsIgnoredAtCapture(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("settings.local\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	write(t, root, "settings.local", "local before capture")
	write(t, root, "tracked.txt", "recorded")
	target, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, ".gitignore", "# changed after capture\n")
	write(t, root, "settings.local", "local change to keep")
	write(t, root, "tracked.txt", "workspace change to undo")
	if err := Restore(root, st, target); err != nil {
		t.Fatal(err)
	}
	local, err := os.ReadFile(filepath.Join(root, "settings.local"))
	if err != nil || string(local) != "local change to keep" {
		t.Fatalf("captured-ignore path was changed: content=%q err=%v", local, err)
	}
	tracked, err := os.ReadFile(filepath.Join(root, "tracked.txt"))
	if err != nil || string(tracked) != "recorded" {
		t.Fatalf("tracked file was not restored: content=%q err=%v", tracked, err)
	}
}

func TestRestoreSupportsFileDirectoryTransitions(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "slot", "file state")
	fileState, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, "slot")); err != nil {
		t.Fatal(err)
	}
	write(t, root, "slot/child.txt", "directory state")
	directoryState, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := Restore(root, st, fileState); err != nil {
		t.Fatalf("directory to file restore: %v", err)
	}
	file, err := os.ReadFile(filepath.Join(root, "slot"))
	if err != nil || string(file) != "file state" {
		t.Fatalf("file transition result=%q err=%v", file, err)
	}
	if err := Restore(root, st, directoryState); err != nil {
		t.Fatalf("file to directory restore: %v", err)
	}
	child, err := os.ReadFile(filepath.Join(root, "slot", "child.txt"))
	if err != nil || string(child) != "directory state" {
		t.Fatalf("directory transition result=%q err=%v", child, err)
	}
}

func TestRestoreReplacesReadOnlyDestination(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "readonly.txt", "recorded")
	target, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, root, "readonly.txt", "changed")
	if err := os.Chmod(filepath.Join(root, "readonly.txt"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := Restore(root, st, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "readonly.txt"))
	if err != nil || string(got) != "recorded" {
		t.Fatalf("read-only destination result=%q err=%v", got, err)
	}
}

// Regression: a captured target whose mode is read-only (0444) must restore
// both content and mode. writeFileAtomic used to chmod the temp file to the
// final read-only mode before setting mtimes/reopening it for write, which
// failed on Windows and POSIX alike.
func TestRestoreRestoresReadOnlyTargetMode(t *testing.T) {
	root := t.TempDir()
	readonlyPath := filepath.Join(root, "readonly.txt")
	t.Cleanup(func() { _ = os.Chmod(readonlyPath, 0o666) })
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "readonly.txt", "recorded")
	if err := os.Chmod(readonlyPath, 0o444); err != nil {
		t.Fatal(err)
	}
	target, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := target.Files["readonly.txt"].Mode; got != 0o444 {
		t.Fatalf("captured mode = %o, want 444 (test premise)", got)
	}
	// Change the contents (must drop read-only first), then restore.
	if err := os.Chmod(readonlyPath, 0o666); err != nil {
		t.Fatal(err)
	}
	write(t, root, "readonly.txt", "changed")
	if err := Restore(root, st, target); err != nil {
		t.Fatalf("restore of read-only target: %v", err)
	}
	got, err := os.ReadFile(readonlyPath)
	if err != nil || string(got) != "recorded" {
		t.Fatalf("content after restore = %q, err=%v; want recorded", got, err)
	}
	info, err := os.Stat(readonlyPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o444 {
		t.Fatalf("mode after restore = %o, want 444", info.Mode().Perm())
	}
}

func TestRestoreRemovesEmptyParentDirectories(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "keep.txt", "keep")
	write(t, root, "deep/x/y/gone.txt", "gone")
	// A preserved empty directory must survive untouched.
	if err := os.MkdirAll(filepath.Join(root, "preserved-empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	full, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := Manifest{Version: full.Version, Files: map[string]Entry{}}
	for p, en := range full.Files {
		if p != "deep/x/y/gone.txt" {
			target.Files[p] = en
		}
	}
	target.Preserve = []string{"preserved-empty/"}
	if err := Restore(root, st, target); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"deep/x/y", "deep/x", "deep"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("empty parent %s should be removed, stat err=%v", gone, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "preserved-empty")); err != nil {
		t.Errorf("preserved empty directory must survive: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "keep.txt")); err != nil || string(b) != "keep" {
		t.Errorf("keep.txt = %q, err=%v", b, err)
	}

	// Climbing stops at a nonempty directory: deep2/x still holds stay.txt.
	write(t, root, "deep2/x/stay.txt", "stay")
	write(t, root, "deep2/x/y/gone2.txt", "gone2")
	full2, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	target2 := Manifest{Version: full2.Version, Files: map[string]Entry{}}
	for p, en := range full2.Files {
		if p != "deep2/x/y/gone2.txt" {
			target2.Files[p] = en
		}
	}
	if err := Restore(root, st, target2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "deep2", "x", "y")); !os.IsNotExist(err) {
		t.Errorf("deep2/x/y (empty after deletion) should be removed, stat err=%v", err)
	}
	if b, err := os.ReadFile(filepath.Join(root, "deep2", "x", "stay.txt")); err != nil || string(b) != "stay" {
		t.Errorf("nonempty parent must be kept with its file: %q, err=%v", b, err)
	}
}

// Git semantics: a child cannot be re-included while its parent directory
// remains ignored, even with a negation pattern that matches the child.
// Once the parent itself is explicitly unignored, the child negation works.
func TestIgnoredChildNotReincludableWhileParentIgnored(t *testing.T) {
	parentIgnored := []string{"cache/", "!c*/keep.txt"}
	if !IsIgnoredPath("cache/keep.txt", parentIgnored) {
		t.Fatal("cache/keep.txt must stay ignored while parent cache/ is ignored (Git semantics)")
	}
	if !IsIgnoredPath("cache/drop.txt", parentIgnored) {
		t.Fatal("cache/drop.txt must stay ignored")
	}
	parentUnignored := []string{"cache/", "!cache/", "!c*/keep.txt"}
	if IsIgnoredPath("cache/keep.txt", parentUnignored) {
		t.Fatal("cache/keep.txt must be re-included once cache/ itself is unignored")
	}

	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "cache/keep.txt", "keep")
	write(t, root, "cache/drop.txt", "drop")
	write(t, root, "top.txt", "top")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("cache/\n!c*/keep.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Files["cache/keep.txt"]; ok {
		t.Fatal("child of ignored dir must not be captured via negation alone")
	}
	if _, ok := m.Files["top.txt"]; !ok {
		t.Fatal("top.txt should be captured")
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("cache/\n!/cache/\n!c*/keep.txt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m2, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := m2.Files["cache/keep.txt"]; !ok {
		t.Fatal("cache/keep.txt must be captured once the parent dir is explicitly unignored")
	}
}

func TestValidatePathRejectsNonportableNames(t *testing.T) {
	for _, p := range []string{"dir/./file", "CON.txt", "bad?name", "trailing.", "trailing "} {
		if err := ValidatePath(p); err == nil {
			t.Errorf("ValidatePath(%q) should fail", p)
		}
	}
}

func TestRestoreRejectsProtectedPaths(t *testing.T) {
	cases := []string{
		".env",
		"sub/.env.local",
		".git/config",
		".git/hooks/pre-commit",
		"sub/.git/config",
		"node_modules/pkg/index.js",
		"certs/server.pem",
		"id_rsa",
	}
	for _, p := range cases {
		root := t.TempDir()
		st := store.New(filepath.Join(root, ".rewind", "store"))
		// current on-disk content at the protected path must survive untouched
		full := filepath.Join(root, filepath.FromSlash(p))
		os.MkdirAll(filepath.Dir(full), 0o755)
		os.WriteFile(full, []byte("current"), 0o644)
		h, _ := st.Put([]byte("stale-from-old-capture"))
		m := Manifest{Files: map[string]Entry{p: {Hash: h, Size: 21, Mode: 0o644}}}
		if err := Restore(root, st, m); err == nil {
			t.Fatalf("%s: restore must reject protected path", p)
		}
		b, _ := os.ReadFile(full)
		if string(b) != "current" {
			t.Fatalf("%s: protected file was overwritten (now %q)", p, b)
		}
	}
}

// .gitignore appears in nearly every legitimate manifest; it must remain
// restorable (sensitive-file protection is enforced in code, not via it).
func TestRestoreAllowsGitignorePath(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, ".gitignore", "old-rules\n")
	m1, _ := Capture(root, st, nil)
	write(t, root, ".gitignore", "new-rules\n")
	if err := Restore(root, st, m1); err != nil {
		t.Fatalf("restore containing .gitignore must succeed: %v", err)
	}
	b, _ := os.ReadFile(filepath.Join(root, ".gitignore"))
	if string(b) != "old-rules\n" {
		t.Fatalf(".gitignore = %q, want old-rules", b)
	}
}

func TestRestoreRejectsBackslashPaths(t *testing.T) {
	cases := []string{
		`.git\hooks\pre-commit`,
		`.git\config`,
		`linkdir\evil.txt`,
		`sub\..\escape.txt`,
		`a\b.txt`,
	}
	for _, p := range cases {
		root := t.TempDir()
		st := store.New(filepath.Join(root, ".rewind", "store"))
		h, _ := st.Put([]byte("x"))
		m := Manifest{Files: map[string]Entry{p: {Hash: h, Size: 1, Mode: 0o644}}}
		if err := Restore(root, st, m); err == nil {
			t.Fatalf("%q: backslash manifest paths must be rejected on every platform", p)
		}
	}
}

func TestRestoreRejectsBackslashSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	makeSymlink(t, outside, filepath.Join(root, "linkdir"))
	st := store.New(filepath.Join(root, ".rewind", "store"))
	h, _ := st.Put([]byte("evil"))
	m := Manifest{Files: map[string]Entry{`linkdir\evil.txt`: {Hash: h, Size: 4, Mode: 0o644}}}
	if err := Restore(root, st, m); err == nil {
		t.Fatal("backslash path through symlinked parent must be rejected")
	}
	if _, err := os.Stat(filepath.Join(outside, "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("write escaped via backslash path: outside/evil.txt exists (err=%v)", err)
	}
}

func TestRestoreRejectsIgnoredPaths(t *testing.T) {
	for _, ignoreFile := range []string{".gitignore", ".rewindignore"} {
		root := t.TempDir()
		st := store.New(filepath.Join(root, ".rewind", "store"))
		os.WriteFile(filepath.Join(root, ignoreFile), []byte("local-settings.yaml\n"), 0o644)
		write(t, root, "local-settings.yaml", "current")
		h, _ := st.Put([]byte("stale"))
		m := Manifest{Files: map[string]Entry{"local-settings.yaml": {Hash: h, Size: 5, Mode: 0o644}}}
		if err := Restore(root, st, m); err == nil {
			t.Fatalf("%s: restore must reject explicitly ignored path", ignoreFile)
		}
		b, _ := os.ReadFile(filepath.Join(root, "local-settings.yaml"))
		if string(b) != "current" {
			t.Fatalf("%s: ignored file was overwritten (now %q)", ignoreFile, b)
		}
	}
}

func TestCaptureExcludesCredentialLocations(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	for _, f := range []string{
		".aws/credentials", ".ssh/config", ".kube/config",
		".docker/config.json", "sub/credentials", "home/kubeconfig",
		"vault.kdbx", "notes.txt",
	} {
		write(t, root, f, "x")
	}
	m, err := Capture(root, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		".aws/credentials", ".ssh/config", ".kube/config",
		".docker/config.json", "sub/credentials", "home/kubeconfig", "vault.kdbx",
	} {
		if _, ok := m.Files[bad]; ok {
			t.Fatalf("%s must never be captured (credential location)", bad)
		}
	}
	if _, ok := m.Files["notes.txt"]; !ok {
		t.Fatal("notes.txt should be tracked")
	}
}

func TestRestoreRejectsConflictingFileAndChildPaths(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	write(t, root, "safe.txt", "unchanged")
	h, err := st.Put([]byte("target"))
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{Version: 1, Files: map[string]Entry{
		"a":        {Hash: h, Size: 6, Mode: 0o644},
		"a/b":      {Hash: h, Size: 6, Mode: 0o644},
		"safe.txt": {Hash: h, Size: 6, Mode: 0o644},
	}}
	if err := Restore(root, st, m); err == nil {
		t.Fatal("manifest describing both a file and its descendant must be rejected")
	}
	b, err := os.ReadFile(filepath.Join(root, "safe.txt"))
	if err != nil || string(b) != "unchanged" {
		t.Fatalf("invalid manifest must not mutate workspace: data=%q err=%v", b, err)
	}
}

func TestRestoreRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	st := store.New(filepath.Join(root, ".rewind", "store"))
	evil := Manifest{Files: map[string]Entry{
		"../escape.txt": {Hash: "x"},
	}}
	if err := Restore(root, st, evil); err == nil {
		t.Fatal("expected error for ../ path in manifest")
	}
	abs := Manifest{Files: map[string]Entry{
		"C:/abs.txt": {Hash: "x"},
	}}
	if err := Restore(root, st, abs); err == nil {
		t.Fatal("expected error for absolute path in manifest")
	}
}
