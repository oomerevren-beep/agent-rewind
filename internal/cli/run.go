package cli

import (
	"errors"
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

// errLaunchFailed marks commands that could not be started at all (as
// opposed to starting and exiting non-zero). Callers such as fork use it
// to tell the user the command never ran and what state the workspace is in.
var errLaunchFailed = errors.New("command could not be started")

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
		// Until the final save succeeds, a process exit can leave gaps.
		Incomplete: true,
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

	// Recording health during the run: poll-tick capture/save failures must
	// never vanish silently. The first failure of an episode warns on
	// stderr, a later success reports recovery, and any failure marks the
	// run incomplete so the gap stays visible in the persisted record.
	// All of this is only touched under mu (poll loop and final capture).
	recordFailures := 0
	consecutiveFailures := 0
	recordingIncomplete := false
	noteFailure := func(kind string, err error) {
		recordFailures++
		consecutiveFailures++
		recordingIncomplete = true
		if consecutiveFailures == 1 {
			fmt.Fprintf(opts.Stderr, "[agent-rewind] warning: %s failed: %v — recording continues, but this window may be missing from the step record\n", kind, err)
		}
	}
	noteSuccess := func() {
		if consecutiveFailures > 0 {
			fmt.Fprintf(opts.Stderr, "[agent-rewind] recording recovered after %d failed attempt(s)\n", consecutiveFailures)
			consecutiveFailures = 0
		}
	}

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
				if cerr != nil {
					noteFailure("snapshot capture", cerr)
					mu.Unlock()
					continue
				}
				if d := snapshot.Diff(last, cur); !d.Empty() {
					idx := len(run.Steps) + 1
					run.Steps = append(run.Steps, session.Step{
						RunID: run.ID, Index: idx, CreatedAt: time.Now(),
						Added: d.Added, Modified: d.Modified, Deleted: d.Deleted,
						Manifest: cur,
					})
					last = cur
					// Persist each step as the run proceeds; a failed save
					// warns and marks the run incomplete (later saves and
					// the final save still persist every step in memory).
					if serr := session.SaveRun(rwDir, run); serr != nil {
						noteFailure("step record save", serr)
					} else {
						noteSuccess()
					}
					fmt.Fprintf(opts.Stderr, "[agent-rewind] step %d: %s\n", idx, summarize(d))
				} else {
					noteSuccess()
				}
				mu.Unlock()
			}
		}
	}()

	runErr := cmd.Run()
	close(done)
	wg.Wait()

	exitCode := 0
	var startErr error
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exitCode = ee.ExitCode()
		} else {
			// The child never started (e.g. executable not found). That is
			// a launch failure, not a completed run: record exit 127 and
			// surface it as an error below instead of disguising it as 1.
			startErr = runErr
			exitCode = 127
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
	if ferr != nil {
		recordingIncomplete = true
	}
	run.Incomplete = recordingIncomplete
	if err := session.SaveRun(rwDir, run); err != nil {
		return run, exitCode, err
	}
	// A failed final capture must not vanish silently: changes after the
	// last poll were not recorded, so say so explicitly (the run record
	// above is still saved, marked incomplete). Poll-tick failures warn at
	// the first failure of an episode, report recovery, and likewise mark
	// the run incomplete — never swallowed.
	if startErr != nil {
		return run, exitCode, fmt.Errorf("%w: %s: %v", errLaunchFailed, strings.Join(command, " "), startErr)
	}
	if ferr != nil {
		return run, exitCode, fmt.Errorf("final snapshot capture failed for run %s; changes after the last successful poll were not recorded: %w", run.ID, ferr)
	}
	fmt.Fprintf(opts.Stderr, "[agent-rewind] done: %d step(s), exit %d. Rewind with: agent-rewind %d (baseline) .. agent-rewind %d (final), or `agent-rewind timeline`.\n",
		len(run.Steps), exitCode, 1, len(run.Steps))
	if recordingIncomplete {
		fmt.Fprintf(opts.Stderr, "[agent-rewind] warning: recording incomplete (%d failed capture/save attempt(s)); affected steps may be merged or missing detail\n", recordFailures)
	}
	return run, exitCode, nil
}
