package cli

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

// RunOptions controls ExecuteRun.
type RunOptions struct {
	Name       string
	Interval   time.Duration
	ParentStep string // display/full id when forked
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer // progress notices go here
}

// summarize renders a diff compactly: +new ~changed -deleted (max 3 names each).
func summarize(d snapshot.DiffResult) string {
	part := func(prefix string, xs []string) string {
		if len(xs) == 0 {
			return ""
		}
		show := xs
		suffix := ""
		if len(show) > 3 {
			show = show[:3]
			suffix = fmt.Sprintf(" +%d more", len(xs)-3)
		}
		return fmt.Sprintf("%s%s%s ", prefix, strings.Join(show, ","), suffix)
	}
	return strings.TrimSpace(part("+", d.Added) + part("~", d.Modified) + part("-", d.Deleted))
}

// ExecuteRun wraps a command: it snapshots a baseline, streams output to the
// terminal and to .rewind/runs/<id>/output.log, and polls the tree so every
// burst of file changes becomes a timeline step. It returns the child's exit code.
func ExecuteRun(root, rwDir string, st *store.Store, command []string, opts RunOptions) (session.Run, int, error) {
	if len(command) == 0 {
		return session.Run{}, 2, fmt.Errorf("no command given (usage: agent-rewind run -- <cmd...>)")
	}
	if opts.Interval <= 0 {
		opts.Interval = time.Second
	}
	if opts.Stdout == nil {
		opts.Stdout = os.Stdout
	}
	if opts.Stderr == nil {
		opts.Stderr = os.Stderr
	}
	if opts.Stdin == nil {
		opts.Stdin = os.Stdin
	}

	// Hold the workspace lock for the whole run: prune/restore/import must
	// not race a live recorder (e.g. deleting blobs not yet manifested).
	lk, err := acquireLock(rwDir)
	if err != nil {
		return session.Run{}, 2, err
	}
	defer lk.Release()

	run := session.Run{
		ID: session.NewRunID(), Name: opts.Name, Command: command,
		StartedAt: time.Now(), ParentStep: opts.ParentStep,
	}

	// Baseline step 1: tree state before the command runs.
	base, err := snapshot.Capture(root, st, nil)
	if err != nil {
		return session.Run{}, 2, err
	}
	var mu sync.Mutex
	last := base
	run.Steps = append(run.Steps, session.Step{
		RunID: run.ID, Index: 1, CreatedAt: time.Now(), Manifest: base,
	})
	if err := session.SaveRun(rwDir, run); err != nil {
		return session.Run{}, 2, err
	}
	logPath := session.LogPath(rwDir, run.ID)
	os.MkdirAll(filepath.Dir(logPath), 0o755)
	logF, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return session.Run{}, 2, err
	}
	defer logF.Close()

	fmt.Fprintf(opts.Stderr, "[agent-rewind] run %s: %s (recording to .rewind/runs/%s/)\n",
		run.ID, strings.Join(command, " "), run.ID)

	cmd := exec.Command(command[0], command[1:]...)
	cmd.Dir = root
	cmd.Stdin = opts.Stdin
	cmd.Stdout = io.MultiWriter(opts.Stdout, logF)
	cmd.Stderr = io.MultiWriter(opts.Stderr, logF)

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(opts.Interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				mu.Lock()
				cur, cerr := snapshot.Capture(root, st, &last)
				if cerr == nil {
					if d := snapshot.Diff(last, cur); !d.Empty() {
						idx := len(run.Steps) + 1
						run.Steps = append(run.Steps, session.Step{
							RunID: run.ID, Index: idx, CreatedAt: time.Now(),
							Added: d.Added, Modified: d.Modified, Deleted: d.Deleted,
							Manifest: cur,
						})
						last = cur
						_ = session.SaveRun(rwDir, run) // persist each step as the run proceeds
						fmt.Fprintf(opts.Stderr, "[agent-rewind] step %d: %s\n", idx, summarize(d))
					}
				}
				mu.Unlock()
			}
		}
	}()

	runErr := cmd.Run()
	close(done)
	wg.Wait()

	exitCode := 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			exitCode = 1
		}
	}

	// Final snapshot: catch changes after the last poll tick.
	mu.Lock()
	final, ferr := snapshot.Capture(root, st, &last)
	if ferr == nil {
		if d := snapshot.Diff(last, final); !d.Empty() {
			idx := len(run.Steps) + 1
			run.Steps = append(run.Steps, session.Step{
				RunID: run.ID, Index: idx, CreatedAt: time.Now(),
				Added: d.Added, Modified: d.Modified, Deleted: d.Deleted,
				Manifest: final,
			})
			fmt.Fprintf(opts.Stderr, "[agent-rewind] step %d: %s\n", idx, summarize(d))
		}
	}
	mu.Unlock()

	run.FinishedAt = time.Now()
	run.ExitCode = exitCode
	if err := session.SaveRun(rwDir, run); err != nil {
		return run, exitCode, err
	}
	// A failed final capture must not vanish silently: changes after the
	// last poll were not recorded, so say so explicitly (the run record
	// above is still saved). Poll-tick capture failures stay best-effort —
	// the next tick, or this final one, retries.
	if ferr != nil {
		return run, exitCode, fmt.Errorf("final snapshot capture failed for run %s; changes after the last successful poll were not recorded: %w", run.ID, ferr)
	}
	fmt.Fprintf(opts.Stderr, "[agent-rewind] done: %d step(s), exit %d. Rewind with: agent-rewind %d (baseline) .. agent-rewind %d (final), or `agent-rewind timeline`.\n",
		len(run.Steps), exitCode, 1, len(run.Steps))
	return run, exitCode, nil
}
