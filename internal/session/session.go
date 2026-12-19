// Package session persists runs and their steps under .rewind/runs/.
//
// Layout:
//
//	.rewind/runs/<runID>/run.json          run metadata (no steps)
//	.rewind/runs/<runID>/steps/0001.json   step record (embeds its manifest)
//	.rewind/runs/<runID>/output.log        captured terminal output
package session

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
)

// Run is one wrapped command execution.
type Run struct {
	ID         string    `json:"id"`
	Name       string    `json:"name,omitempty"`
	Command    []string  `json:"command"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitempty"`
	ExitCode   int       `json:"exit_code"`
	ParentStep string    `json:"parent_step,omitempty"` // set when forked from a step
	// Incomplete marks runs where recording gaps occurred (failed poll-tick
	// captures or step saves). Affected steps may be merged or missing
	// detail; the flag keeps that visible in the persisted record.
	Incomplete bool   `json:"incomplete,omitempty"`
	Steps      []Step `json:"-"` // stored in separate files
}

// Step is one recorded point in a run's timeline.
type Step struct {
	RunID     string            `json:"run_id"`
	Index     int               `json:"index"`
	CreatedAt time.Time         `json:"created_at"`
	Added     []string          `json:"added,omitempty"`
	Modified  []string          `json:"modified,omitempty"`
	Deleted   []string          `json:"deleted,omitempty"`
	Manifest  snapshot.Manifest `json:"manifest"`
}

// ID returns the addressable step id, e.g. "r2s3".
func (s Step) ID() string { return fmt.Sprintf("%ss%d", s.RunID, s.Index) }

// ChangedCount is the total number of files changed at this step.
func (s Step) ChangedCount() int { return len(s.Added) + len(s.Modified) + len(s.Deleted) }

// NewRunID generates a run id like "20260101-120000-ab12cd".
func NewRunID() string {
	var b [3]byte
	rand.Read(b[:])
	return fmt.Sprintf("%s-%s", time.Now().Format("20060102-150405"), hex.EncodeToString(b[:]))
}

func runDir(rwDir, runID string) string { return filepath.Join(rwDir, "runs", runID) }

// LogPath returns the captured-output path for a run.
func LogPath(rwDir, runID string) string { return filepath.Join(runDir(rwDir, runID), "output.log") }

func writeJSONAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveRun persists steps before publishing the run metadata. A failed step
// write must not mark an unfinished recording as complete.
func SaveRun(rwDir string, r Run) error {
	for _, s := range r.Steps {
		p := filepath.Join(runDir(rwDir, r.ID), "steps", fmt.Sprintf("%04d.json", s.Index))
		if err := writeJSONAtomic(p, s); err != nil {
			return err
		}
	}
	return writeJSONAtomic(filepath.Join(runDir(rwDir, r.ID), "run.json"), r)
}

// LoadRuns reads every run under rwDir/runs, sorted by start time.
func LoadRuns(rwDir string) ([]Run, error) {
	runsDir := filepath.Join(rwDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var runs []Run
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		p := filepath.Join(runsDir, e.Name(), "run.json")
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var r Run
		if json.Unmarshal(b, &r) != nil {
			continue
		}
		steps, err := loadSteps(filepath.Join(runsDir, e.Name(), "steps"))
		if err != nil {
			return nil, err
		}
		r.Steps = steps
		runs = append(runs, r)
	}
	sort.Slice(runs, func(i, j int) bool {
		if runs[i].StartedAt.Equal(runs[j].StartedAt) {
			return runs[i].ID < runs[j].ID
		}
		return runs[i].StartedAt.Before(runs[j].StartedAt)
	})
	return runs, nil
}

func loadSteps(dir string) ([]Step, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var steps []Step
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		var s Step
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("step %s: %w", e.Name(), err)
		}
		steps = append(steps, s)
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Index < steps[j].Index })
	return steps, nil
}

// AllSteps flattens runs into a chronological step list.
func AllSteps(runs []Run) []Step {
	var out []Step
	for _, r := range runs {
		out = append(out, r.Steps...)
	}
	return out
}

// DisplayID returns the short human address of a step within runs,
// e.g. "r2s3" = step 3 of the 2nd run (chronological). ResolveStep accepts it.
func DisplayID(runs []Run, s Step) string {
	for i, r := range runs {
		if r.ID == s.RunID {
			return fmt.Sprintf("r%ds%d", i+1, s.Index)
		}
	}
	return s.ID()
}

var displayRefRe = regexp.MustCompile(`^r(\d+)s(\d+)$`)

// ResolveStep resolves a user reference to a (run, step):
//   - "3"      -> step 3 of the latest run
//   - "r2s3"   -> exact step id (uses the run's short display id when set)
//   - "abc123" -> unique prefix of any step id
func ResolveStep(runs []Run, ref string) (Run, Step, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Run{}, Step{}, fmt.Errorf("empty step reference")
	}
	// Numeric: index within the latest run.
	if n, err := strconv.Atoi(ref); err == nil {
		if len(runs) == 0 {
			return Run{}, Step{}, fmt.Errorf("no runs recorded yet (run `agent-rewind run -- <cmd>` first)")
		}
		latest := runs[len(runs)-1]
		for _, s := range latest.Steps {
			if s.Index == n {
				return latest, s, nil
			}
		}
		return Run{}, Step{}, fmt.Errorf("latest run %s has no step %d", latest.ID, n)
	}
	// Display id r<N>s<M>: Nth run (chronological), step M.
	if m := displayRefRe.FindStringSubmatch(ref); m != nil {
		rn, _ := strconv.Atoi(m[1])
		sn, _ := strconv.Atoi(m[2])
		if rn >= 1 && rn <= len(runs) {
			r := runs[rn-1]
			for _, s := range r.Steps {
				if s.Index == sn {
					return r, s, nil
				}
			}
			return Run{}, Step{}, fmt.Errorf("run r%d has no step %d", rn, sn)
		}
		// fall through: a literal run id may still match exactly below
	}
	// Exact step id, then unique prefix.
	var exact []Step
	var prefixed []Step
	for _, r := range runs {
		for _, s := range r.Steps {
			if s.ID() == ref {
				exact = append(exact, s)
			} else if strings.HasPrefix(s.ID(), ref) {
				prefixed = append(prefixed, s)
			}
		}
	}
	pick := func(cands []Step) (Run, Step, error) {
		s := cands[0]
		for _, r := range runs {
			if r.ID == s.RunID {
				return r, s, nil
			}
		}
		return Run{}, Step{}, fmt.Errorf("run %s not found", s.RunID)
	}
	if len(exact) == 1 {
		return pick(exact)
	}
	if len(prefixed) == 1 {
		return pick(prefixed)
	}
	if len(prefixed) > 1 {
		return Run{}, Step{}, fmt.Errorf("ambiguous step %q matches %d steps; use a fuller id", ref, len(prefixed))
	}
	return Run{}, Step{}, fmt.Errorf("no step matches %q", ref)
}
