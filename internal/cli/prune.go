package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// referencedHashes collects every blob hash referenced by any recorded step
// manifest under .rewind/runs and .rewind/imports (kept import copies).
//
// It FAILS CLOSED: any unreadable session data (corrupt step file, run.json
// that LoadRuns had to skip) returns an error, and prune must abort rather
// than delete blobs based on an incomplete reference set.
func (e env) referencedHashes() (map[string]bool, error) {
	runs, err := e.loadRuns()
	if err != nil {
		return nil, fmt.Errorf("reading sessions: %w", err)
	}
	// Full on-disk inventory, fail-closed. LoadRuns silently skips run
	// dirs whose run.json is missing/unreadable — such a dir may still hold
	// step records referencing blobs, so any of these abort the scan:
	//   - a run dir with no (readable) run.json
	//   - directory name != run.json's ID (retention deletes by metadata ID,
	//     so a mismatch could target the wrong directory)
	//   - unparsable run.json
	runsDir := filepath.Join(e.rwDir, "runs")
	if entries, rerr := os.ReadDir(runsDir); rerr == nil {
		onDisk := 0
		for _, en := range entries {
			if !en.IsDir() {
				continue
			}
			onDisk++
			rp := filepath.Join(runsDir, en.Name(), "run.json")
			b, serr := os.ReadFile(rp)
			if serr != nil {
				return nil, fmt.Errorf("session dir %s has no readable run.json (%v); refusing to prune with an incomplete reference scan", en.Name(), serr)
			}
			var rec session.Run
			if jerr := json.Unmarshal(b, &rec); jerr != nil {
				return nil, fmt.Errorf("session dir %s: unreadable run.json: %w; refusing to prune", en.Name(), jerr)
			}
			if rec.ID != en.Name() {
				return nil, fmt.Errorf("session dir %s holds run id %q (directory/metadata mismatch); refusing to prune", en.Name(), rec.ID)
			}
		}
		if onDisk != len(runs) {
			return nil, fmt.Errorf("found %d session(s) on disk but only %d readable; refusing to prune with an incomplete reference scan", onDisk, len(runs))
		}
	} else if !os.IsNotExist(rerr) {
		return nil, rerr
	}
	ref := map[string]bool{}
	for _, r := range runs {
		for _, s := range r.Steps {
			for _, en := range s.Manifest.Files {
				ref[en.Hash] = true
			}
		}
	}
	imports := filepath.Join(e.rwDir, "imports")
	werr := filepath.Walk(imports, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || filepath.Base(filepath.Dir(p)) != "steps" || filepath.Ext(p) != ".json" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		var s session.Step
		if err := json.Unmarshal(b, &s); err != nil {
			return fmt.Errorf("unreadable imported step %s: %w", p, err)
		}
		for _, en := range s.Manifest.Files {
			ref[en.Hash] = true
		}
		return nil
	})
	if werr != nil && !os.IsNotExist(werr) {
		// Walk returns nil error for a missing root via the callback in
		// practice; a non-nil error here is a genuine read failure.
		if _, serr := os.Stat(imports); serr == nil {
			return nil, werr
		}
	}
	return ref, nil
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

// parseDurationFlexible accepts Go durations ("720h") plus a day suffix
// ("30d"), which time.ParseDuration rejects.
func parseDurationFlexible(s string) (time.Duration, error) {
	if strings.HasSuffix(s, "d") {
		num, err := strconv.ParseFloat(strings.TrimSuffix(s, "d"), 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(num * float64(24*time.Hour)), nil
	}
	d, err := time.ParseDuration(s)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q", s)
	}
	return d, nil
}

// cmdPrune garbage-collects blobs no recorded manifest references, and
// optionally deletes whole runs older than --older-than (retention: old
// runs keep their blobs alive, so blob GC alone never shrinks history).
// The newest --keep-last runs are always kept. `--dry-run` reports only.
// Prune fails closed: any unreadable session data aborts before deletion.
func (e env) cmdPrune(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if err := e.ensureInit(); err != nil {
		return err
	}
	lk, err := acquireLock(e.rwDir)
	if err != nil {
		return err
	}
	defer lk.Release()

	var olderThan time.Duration
	if f.olderThan != "" {
		olderThan, err = parseDurationFlexible(f.olderThan)
		if err != nil {
			return err
		}
	}
	// Fail-closed reference scan BEFORE deleting anything.
	if _, err := e.referencedHashes(); err != nil {
		return fmt.Errorf("prune aborted, nothing deleted: %w", err)
	}

	if olderThan > 0 {
		runs, err := e.loadRuns()
		if err != nil {
			return fmt.Errorf("prune aborted, nothing deleted: %w", err)
		}
		keep := map[string]bool{}
		for i := 0; i < f.keepLast && i < len(runs); i++ {
			keep[runs[len(runs)-1-i].ID] = true
		}
		cutoff := time.Now().Add(-olderThan)
		var doomed []session.Run
		for _, r := range runs {
			if keep[r.ID] {
				continue
			}
			end := r.FinishedAt
			if end.IsZero() {
				end = r.StartedAt
			}
			if end.Before(cutoff) {
				doomed = append(doomed, r)
			}
		}
		if len(doomed) > 0 {
			fmt.Fprintf(stdout, "retention: %d run(s) older than %s (keeping newest %d)\n", len(doomed), f.olderThan, f.keepLast)
			for _, r := range doomed {
				fmt.Fprintf(stdout, "  %s %s\n", r.ID, r.StartedAt.Format("2006-01-02"))
				if !f.dryRun {
					if !validRunID(r.ID) {
						return fmt.Errorf("refusing to delete run with unsafe id %q", r.ID)
					}
					if err := os.RemoveAll(filepath.Join(e.rwDir, "runs", r.ID)); err != nil {
						return err
					}
				}
			}
			if f.dryRun {
				fmt.Fprintln(stdout, "dry-run: nothing deleted")
				return nil
			}
		}
	}

	// Re-scan references after any retention deletions, then GC blobs.
	ref, err := e.referencedHashes()
	if err != nil {
		return fmt.Errorf("prune aborted before blob deletion: %w", err)
	}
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
		fmt.Fprintln(stdout, "dry-run: nothing deleted (run `agent-rewind prune` to delete)")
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
