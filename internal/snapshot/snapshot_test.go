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
