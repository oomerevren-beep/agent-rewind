package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPutGetRoundTrip(t *testing.T) {
	s := New(t.TempDir())
	h, err := s.Put([]byte("hello rewind"))
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 64 {
		t.Fatalf("hash len = %d, want 64 (sha256 hex)", len(h))
	}
	got, err := s.Get(h)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hello rewind" {
		t.Fatalf("got %q", got)
	}
	if !s.Has(h) {
		t.Fatal("Has should be true after Put")
	}
}

func TestPutDeduplicates(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	h1, _ := s.Put([]byte("same"))
	h2, _ := s.Put([]byte("same"))
	if h1 != h2 {
		t.Fatalf("same content must hash equal: %s vs %s", h1, h2)
	}
	blobs, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
	// also flat layout fallback: count files recursively excluding none
	count := 0
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			count++
		}
		return nil
	})
	if count != 1 {
		t.Fatalf("expected exactly 1 blob file after dedup, got %d (glob %v)", count, blobs)
	}
}

func TestGetMissingReturnsError(t *testing.T) {
	s := New(t.TempDir())
	_, err := s.Get(strings.Repeat("0", 64))
	if err == nil {
		t.Fatal("expected error for missing blob")
	}
}

func TestVerifyDetectsCorruption(t *testing.T) {
	dir := t.TempDir()
	s := New(dir)
	h, _ := s.Put([]byte("good bytes"))
	if err := s.Verify(h); err != nil {
		t.Fatalf("fresh blob should verify: %v", err)
	}
	// Corrupt the blob on disk; its address must no longer match content.
	if err := os.WriteFile(s.blobPath(h), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Verify(h); err == nil {
		t.Fatal("corrupt blob must fail verification")
	}
}

func TestGetRejectsInvalidHash(t *testing.T) {
	s := New(t.TempDir())
	for _, bad := range []string{"../escape", "XYZ", "", strings.Repeat("G", 64)} {
		if _, err := s.Get(bad); err == nil {
			t.Fatalf("hash %q must be rejected", bad)
		}
	}
}

func TestPutFile(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	os.WriteFile(src, []byte("file-content"), 0o644)
	s := New(filepath.Join(dir, "store"))
	h, err := s.PutFile(src)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(h)
	if string(got) != "file-content" {
		t.Fatalf("got %q", got)
	}
}
