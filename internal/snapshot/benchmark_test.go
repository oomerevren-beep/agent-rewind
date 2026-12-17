package snapshot

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// BenchmarkCaptureProfiles exercises representative small-file, large-file,
// mixed and 64 MiB workspaces. Stores are seeded before timing so the measured
// steady-state cost includes hashing and temporary spooling but not permanent
// blob writes. testing.B reports latency, allocations, and throughput; custom
// metrics report store size and storage growth per capture.
func BenchmarkCaptureProfiles(b *testing.B) {
	profiles := []struct {
		name      string
		files     int
		fileBytes int
	}{
		{name: "many-small-1000x4KiB", files: 1000, fileBytes: 4 << 10},
		{name: "few-large-10x1MiB", files: 10, fileBytes: 1 << 20},
		{name: "mixed-100x64KiB", files: 100, fileBytes: 64 << 10},
		{name: "large-256x256KiB", files: 256, fileBytes: 256 << 10},
	}
	for _, profile := range profiles {
		b.Run(profile.name, func(b *testing.B) {
			root := b.TempDir()
			for i := 0; i < profile.files; i++ {
				dir := filepath.Join(root, fmt.Sprintf("pkg%d", i%16))
				if err := os.MkdirAll(dir, 0o755); err != nil {
					b.Fatal(err)
				}
				content := make([]byte, profile.fileBytes)
				// Per-file prefix avoids deduplication hiding input bytes.
				copy(content, fmt.Sprintf("file-%012d", i))
				for j := 17; j < len(content); j++ {
					content[j] = byte((j + i*31) % 251)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.bin", i)), content, 0o644); err != nil {
					b.Fatal(err)
				}
			}
			st := store.New(filepath.Join(root, ".rewind", "store"))
			if _, err := Capture(root, st, nil); err != nil {
				b.Fatal(err)
			}
			before := storeBytes(b, st.Dir)
			b.SetBytes(int64(profile.files * profile.fileBytes))
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m, err := Capture(root, st, nil)
				if err != nil {
					b.Fatal(err)
				}
				if len(m.Files) != profile.files {
					b.Fatalf("tracked %d files, want %d", len(m.Files), profile.files)
				}
			}
			b.StopTimer()
			after := storeBytes(b, st.Dir)
			b.ReportMetric(float64(after), "store-bytes")
			b.ReportMetric(float64(after-before)/float64(max(1, b.N)), "store-growth-B/op")
		})
	}
}

func storeBytes(tb testing.TB, root string) int64 {
	tb.Helper()
	var total int64
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		tb.Fatal(err)
	}
	return total
}
