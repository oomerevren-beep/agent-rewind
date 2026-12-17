package snapshot

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// BenchmarkCapture measures one full-tree capture (the per-poll cost):
// 100 files x 4 KiB across 10 directories, contents stored in a
// content-addressable store under .rewind/ (excluded from the walk).
func BenchmarkCapture(b *testing.B) {
	root := b.TempDir()
	for d := 0; d < 10; d++ {
		dir := filepath.Join(root, fmt.Sprintf("pkg%d", d))
		os.MkdirAll(dir, 0o755)
		for i := 0; i < 10; i++ {
			os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), make([]byte, 4096), 0o644)
		}
	}
	st := store.New(filepath.Join(root, ".rewind", "store"))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m, err := Capture(root, st, nil)
		if err != nil {
			b.Fatal(err)
		}
		if len(m.Files) != 100 {
			b.Fatalf("tracked %d files, want 100", len(m.Files))
		}
	}
}

// BenchmarkCapture64MiB measures steady-state polling on a moderately large
// workspace with distinct file contents (so the store contains all 256 blobs).
// PutFile spools every file to a temporary file before the dedup check, so
// steady state still pays read + temporary-write + hash per file; only
// repeat permanent blob storage is avoided.
func BenchmarkCapture64MiB(b *testing.B) {
	root := b.TempDir()
	const files = 256
	const fileSize = 256 * 1024
	for i := 0; i < files; i++ {
		dir := filepath.Join(root, fmt.Sprintf("pkg%d", i%16))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		content := make([]byte, fileSize)
		for j := range content {
			content[j] = byte((j + i*31) % 251)
		}
		copy(content[:8], fmt.Sprintf("%08x", i))
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.bin", i)), content, 0o644); err != nil {
			b.Fatal(err)
		}
	}
	st := store.New(filepath.Join(root, ".rewind", "store"))
	if _, err := Capture(root, st, nil); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(files * fileSize)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m, err := Capture(root, st, nil)
		if err != nil {
			b.Fatal(err)
		}
		if len(m.Files) != files {
			b.Fatalf("tracked %d files, want %d", len(m.Files), files)
		}
	}
}
