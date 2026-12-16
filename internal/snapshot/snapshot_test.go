package snapshot

import (
	"os"
	"path/filepath"
	"testing"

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
