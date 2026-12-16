package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// referencedHashes collects every blob hash referenced by any recorded step
// manifest under .rewind/runs and .rewind/imports (kept import copies).
func (e env) referencedHashes() map[string]bool {
	ref := map[string]bool{}
	runs, _ := e.loadRuns()
	for _, r := range runs {
		for _, s := range r.Steps {
			for _, en := range s.Manifest.Files {
				ref[en.Hash] = true
			}
		}
	}
	imports := filepath.Join(e.rwDir, "imports")
	_ = filepath.Walk(imports, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if filepath.Base(filepath.Dir(p)) != "steps" || filepath.Ext(p) != ".json" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var s session.Step
		if json.Unmarshal(b, &s) == nil {
			for _, en := range s.Manifest.Files {
				ref[en.Hash] = true
			}
		}
		return nil
	})
	return ref
}

// blobInventory lists content-addressed blobs currently in the store:
// hash -> size in bytes.
func (e env) blobInventory() map[string]int64 {
	inv := map[string]int64{}
	_ = filepath.Walk(e.st.Dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		base := filepath.Base(p)
		if store.ValidHash(base) {
			inv[base] = info.Size()
		}
		return nil
	})
	return inv
}

// cmdPrune garbage-collects blobs no recorded manifest references. Every
// unique file content an agent ever touched otherwise accumulates forever.
// `--dry-run` reports without deleting.
func (e env) cmdPrune(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if err := e.ensureInit(); err != nil {
		return err
	}
	ref := e.referencedHashes()
	inv := e.blobInventory()
	var orphans []string
	var totalBytes, orphanBytes int64
	for h, size := range inv {
		totalBytes += size
		if !ref[h] {
			orphans = append(orphans, h)
			orphanBytes += size
		}
	}
	sort.Strings(orphans)
	fmt.Fprintf(stdout, "store: %d blob(s), %d bytes; %d referenced, %d unreferenced (%d bytes)\n",
		len(inv), totalBytes, len(inv)-len(orphans), len(orphans), orphanBytes)
	if f.dryRun {
		fmt.Fprintln(stdout, "dry-run: nothing deleted (run `rewind prune` to delete)")
		return nil
	}
	freed := 0
	for _, h := range orphans {
		p := filepath.Join(e.st.Dir, h[:2], h)
		if err := os.Remove(p); err == nil {
			freed++
		}
	}
	fmt.Fprintf(stdout, "pruned %d blob(s), freed %d bytes\n", freed, orphanBytes)
	return nil
}
