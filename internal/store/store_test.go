package store

import (
	"bytes"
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

// Invariant: PutFile's returned hash must always address the exact bytes it
// stored, even if the source file changes while it is being ingested. A
// naive two-pass hash-then-copy breaks this when the file mutates between
// passes (blob content != its hash); PutFile's miss path therefore stores
// under the spool pass's own hash, and its fast path only returns hashes
// whose blobs already exist (bytes match by construction).
func TestPutFileHashMatchesStoredBytesUnderConcurrentEdit(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "live.bin")
	patternA := bytes.Repeat([]byte("A"), 1<<20)
	patternB := bytes.Repeat([]byte("B"), 1<<20)
	os.WriteFile(src, patternA, 0o644)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			p := patternA
			if i%2 == 1 {
				p = patternB
			}
			_ = os.WriteFile(src, p, 0o644)
		}
	}()
	s := New(filepath.Join(dir, "store"))
	for i := 0; i < 25; i++ {
		h, err := s.PutFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Verify(h); err != nil {
			t.Fatalf("iteration %d: stored bytes do not match returned hash %s: %v", i, h[:12], err)
		}
	}
	<-done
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

// The steady-state fast path must be a pure hit: re-ingesting unchanged
// content returns the same hash without rewriting the blob or leaving
// temp spool files behind in the store.
func TestPutFileHitLeavesStoreUntouched(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(src, []byte("already stored"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(filepath.Join(dir, "store"))
	h1, err := s.PutFile(src)
	if err != nil {
		t.Fatal(err)
	}
	blob := s.blobPath(h1)
	before, err := os.Stat(blob)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := s.PutFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 {
		t.Fatalf("hash drifted between ingests: %s vs %s", h1, h2)
	}
	after, err := os.Stat(blob)
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) || after.Size() != before.Size() {
		t.Fatalf("blob was rewritten on a hit path (before %v/%d, after %v/%d)",
			before.ModTime(), before.Size(), after.ModTime(), after.Size())
	}
	count := 0
	if err := filepath.Walk(s.Dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			count++
			if strings.HasPrefix(filepath.Base(p), ".put-") {
				t.Fatalf("temp spool file left behind: %s", p)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("want exactly 1 blob after hit-path re-ingest, got %d files", count)
	}
}
