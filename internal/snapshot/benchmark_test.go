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
