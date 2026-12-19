// Package cli implements the rewind command line.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
	"github.com/oomerevren-beep/agent-rewind/internal/snapshot"
	"github.com/oomerevren-beep/agent-rewind/internal/store"
)

var version = "dev"

const helpText = `agent-rewind — local checkpoints for coding agents

Usage:
  agent-rewind run [--interval 1s] [--name N] -- <agent command...>   record a run
  agent-rewind list                                                   list runs & steps
  agent-rewind timeline                                               step-by-step tree
  agent-rewind diff <from> <to>                                       compare two recorded steps
  agent-rewind plan <step>                                            preview files changed by a rewind
  agent-rewind show <step>                                            diff of one step
  agent-rewind <step> [--yes] [--dry-run]                             rewind workspace to a step
  agent-rewind goto <step> [--yes] [--dry-run]                        same as above
  agent-rewind fork <step> -- <command...>                            rewind, then run a new command from there
  agent-rewind ui                                                     interactive timeline picker
  agent-rewind export <step> [--from <step>] [--step-only] [--no-log] [--redact-command] [--redact-name] [--exclude pattern] [--out file]
  agent-rewind import <file.rewind.tar.gz>                            import a bundle
  agent-rewind init                                                   create .rewind/ in this directory
  agent-rewind doctor                                                 verify store integrity
  agent-rewind prune [--dry-run] [--older-than 30d] [--keep-last 1]   delete old runs + unreferenced blobs
  agent-rewind version

Steps are addressed as:  3            (step 3 of the latest run)
                         r2s3         (step 3 of run 2)
                         <full id>    (e.g. 20260101-120000-ab12cds3, prefixes work)

Run from your project root. Examples:
  agent-rewind run -- claude
  agent-rewind run --interval 500ms -- codex "fix the tests"
  agent-rewind timeline
  agent-rewind r1s2
  agent-rewind fork r1s2 -- codex "use a different approach"
`

type env struct {
	root      string
	rwDir     string
	st        *store.Store
	recovered bool
}

func newEnv(in io.Reader) (env, error) {
	root, err := os.Getwd()
	if err != nil {
		return env{}, err
	}
	// env var override used by tests / embedding; harmless for end users.
	if v := os.Getenv("REWIND_ROOT"); v != "" {
		if abs, err := filepath.Abs(v); err == nil {
			root = abs
		}
	}
	rw := filepath.Join(root, ".rewind")
	return env{root: root, rwDir: rw, st: store.New(filepath.Join(rw, "store"))}, nil
}

// Run is the program entry point. It returns a process exit code.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	e, err := newEnv(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	cmd, rest := args[0], args[1:]
	if cmd != "help" && cmd != "-h" && cmd != "--help" && cmd != "version" && cmd != "-v" && cmd != "--version" {
		e.recovered, err = e.recoverInterruptedRestore()
		if err != nil {
			fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
			return 2
		}
		if e.recovered {
			fmt.Fprintln(stderr, "[agent-rewind] recovered the workspace to its pre-restore state after an interrupted restore")
		}
	}
	switch cmd {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, helpText)
		return 0
	case "version", "-v", "--version":
		fmt.Fprintf(stdout, "agent-rewind %s\n", version)
		return 0
	case "init":
		return code(e.init(stdout, stderr), stderr)
	case "run":
		return e.cmdRun(rest, stdin, stdout, stderr)
	case "list", "ls":
		return code(e.cmdList(stdout), stderr)
	case "timeline":
		return code(e.cmdTimeline(stdout), stderr)
	case "diff":
		return code(e.cmdDiff(rest, stdout), stderr)
	case "plan", "preview":
		return code(e.cmdPlan(rest, stdout), stderr)
	case "show":
		return code(e.cmdShow(rest, stdout), stderr)
	case "goto":
		return e.cmdGoto(rest, stdin, stdout, stderr)
	case "fork":
		return e.cmdFork(rest, stdin, stdout, stderr)
	case "ui":
		return e.cmdUI(stdin, stdout, stderr)
	case "export":
		return code(e.cmdExport(rest, stdout), stderr)
	case "import":
		return code(e.cmdImport(rest, stdout), stderr)
	case "doctor":
		return code(e.cmdDoctor(stdout), stderr)
	case "prune":
		return code(e.cmdPrune(rest, stdout), stderr)
	default:
		// Bare step reference: `agent-rewind 3` / `agent-rewind r2s1 --yes`
		if ref, yes, dryRun, ok := parseBareRef(cmd, rest); ok {
			return e.gotoRef(ref, yes, dryRun, stdin, stdout, stderr)
		}
		fmt.Fprintf(stderr, "agent-rewind: unknown command %q\n\n%s", cmd, helpText)
		return 2
	}
}

func code(err error, stderr io.Writer) int {
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 1
	}
	return 0
}

func (e env) init(stdout, stderr io.Writer) error {
	for _, d := range []string{e.rwDir, filepath.Join(e.rwDir, "store"), filepath.Join(e.rwDir, "runs")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// Keep .rewind out of git when a .gitignore exists.
	gi := filepath.Join(e.root, ".gitignore")
	if b, err := os.ReadFile(gi); err == nil {
		if !strings.Contains(string(b), ".rewind") {
			f, err := os.OpenFile(gi, os.O_APPEND|os.O_WRONLY, 0o644)
			if err == nil {
				fmt.Fprintln(f, ".rewind/")
				f.Close()
				fmt.Fprintln(stdout, "added .rewind/ to .gitignore")
			}
		}
	}
	fmt.Fprintf(stdout, "initialized %s\nnext: agent-rewind run -- <your agent command>\n", e.rwDir)
	return nil
}

// parseFlagArgs splits [--name v] [--interval d] [--out f] [--yes] [--] [rest...]
type flagArgs struct {
	name          string
	interval      time.Duration
	out           string
	from          string
	yes           bool
	dryRun        bool
	stepOnly      bool
	noLog         bool
	redactCommand bool
	redactName    bool
	exclude       []string
	olderThan     string
	keepLast      int
	rest          []string
	afterDD       []string
}

func parseFlags(args []string) flagArgs {
	f := flagArgs{interval: time.Second, keepLast: 1}
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "--":
			f.afterDD = args[i+1:]
			return f
		case a == "--yes", a == "-y":
			f.yes = true
			i++
		case a == "--dry-run":
			f.dryRun = true
			i++
		case a == "--step-only":
			f.stepOnly = true
			i++
		case a == "--no-log":
			f.noLog = true
			i++
		case a == "--redact-command":
			f.redactCommand = true
			i++
		case a == "--redact-name":
			f.redactName = true
			i++
		case a == "--exclude" && i+1 < len(args):
			f.exclude = append(f.exclude, args[i+1])
			i += 2
		case a == "--older-than" && i+1 < len(args):
			f.olderThan = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--older-than="):
			f.olderThan = strings.TrimPrefix(a, "--older-than=")
			i++
		case a == "--keep-last" && i+1 < len(args):
			if n, err := strconv.Atoi(args[i+1]); err == nil {
				f.keepLast = n
			}
			i += 2
		case strings.HasPrefix(a, "--keep-last="):
			if n, err := strconv.Atoi(strings.TrimPrefix(a, "--keep-last=")); err == nil {
				f.keepLast = n
			}
			i++
		case a == "--name" && i+1 < len(args):
			f.name = args[i+1]
			i += 2
		case a == "--interval" && i+1 < len(args):
			if d, err := time.ParseDuration(args[i+1]); err == nil {
				f.interval = d
			}
			i += 2
		case a == "--out" && i+1 < len(args):
			f.out = args[i+1]
			i += 2
		case a == "--from" && i+1 < len(args):
			f.from = args[i+1]
			i += 2
		case strings.HasPrefix(a, "--interval="):
			if d, err := time.ParseDuration(strings.TrimPrefix(a, "--interval=")); err == nil {
				f.interval = d
			}
			i++
		case strings.HasPrefix(a, "--out="):
			f.out = strings.TrimPrefix(a, "--out=")
			i++
		case strings.HasPrefix(a, "--from="):
			f.from = strings.TrimPrefix(a, "--from=")
			i++
		case strings.HasPrefix(a, "--exclude="):
			f.exclude = append(f.exclude, strings.TrimPrefix(a, "--exclude="))
			i++
		case strings.HasPrefix(a, "--name="):
			f.name = strings.TrimPrefix(a, "--name=")
			i++
		default:
			f.rest = append(f.rest, a)
			i++
		}
	}
	return f
}

func parseBareRef(first string, rest []string) (string, bool, bool, bool) {
	yes := false
	dryRun := false
	for _, a := range rest {
		if a == "--yes" || a == "-y" {
			yes = true
		} else if a == "--dry-run" {
			dryRun = true
		}
	}
	// numeric step or r<N>s<M>
	if _, err := strconv.Atoi(first); err == nil {
		return first, yes, dryRun, true
	}
	if strings.HasPrefix(first, "r") && strings.Contains(first, "s") {
		return first, yes, dryRun, true
	}
	return "", false, false, false
}

func (e env) ensureInit() error {
	if _, err := os.Stat(e.rwDir); os.IsNotExist(err) {
		return fmt.Errorf("no .rewind/ here — run `agent-rewind init` (or `agent-rewind run -- ...`, which initializes automatically)")
	}
	return nil
}

func (e env) loadRuns() ([]session.Run, error) {
	return session.LoadRuns(e.rwDir)
}

func (e env) cmdRun(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f := parseFlags(args)
	command := f.afterDD
	if len(command) == 0 {
		command = f.rest
	}
	if len(command) == 0 {
		fmt.Fprintln(stderr, "agent-rewind: usage: agent-rewind run -- <cmd...>")
		return 2
	}
	if err := e.init(io.Discard, io.Discard); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	_, exit, err := ExecuteRun(e.root, e.rwDir, e.st, command, RunOptions{
		Name: f.name, Interval: f.interval, Stdin: stdin, Stdout: stdout, Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	return exit
}

func stepLine(s session.Step) string {
	parts := []string{}
	if len(s.Added) > 0 {
		parts = append(parts, "+"+strings.Join(s.Added, ","))
	}
	if len(s.Modified) > 0 {
		parts = append(parts, "~"+strings.Join(s.Modified, ","))
	}
	if len(s.Deleted) > 0 {
		parts = append(parts, "-"+strings.Join(s.Deleted, ","))
	}
	what := strings.Join(parts, " ")
	if what == "" {
		what = fmt.Sprintf("baseline — %d files tracked", len(s.Manifest.Files))
	}
	return what
}

func (e env) cmdList(stdout io.Writer) error {
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, "no runs yet — try: agent-rewind run -- <your agent command>")
		return nil
	}
	for i, r := range runs {
		cmd := strings.Join(r.Command, " ")
		if len(cmd) > 56 {
			cmd = cmd[:56] + "…"
		}
		fmt.Fprintf(stdout, "r%d  %s  %s  steps=%d exit=%d  %s\n",
			i+1, r.ID, r.StartedAt.Format("2006-01-02 15:04:05"), len(r.Steps), r.ExitCode, cmd)
		if r.Incomplete {
			fmt.Fprintln(stdout, "    recording incomplete or still running")
		}
		if r.ParentStep != "" {
			fmt.Fprintf(stdout, "    forked from %s\n", r.ParentStep)
		}
	}
	return nil
}

func (e env) cmdTimeline(stdout io.Writer) error {
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	if len(runs) == 0 {
		fmt.Fprintln(stdout, "no runs yet — try: agent-rewind run -- <your agent command>")
		return nil
	}
	for i, r := range runs {
		fmt.Fprintf(stdout, "\nrun r%d — %s  (%s)\n", i+1, strings.Join(r.Command, " "), r.StartedAt.Format("15:04:05"))
		if r.Incomplete {
			fmt.Fprintln(stdout, "  recording incomplete or still running")
		}
		if r.ParentStep != "" {
			fmt.Fprintf(stdout, "  forked from step %s\n", r.ParentStep)
		}
		for _, s := range r.Steps {
			fmt.Fprintf(stdout, "  └─ %s  step %d  %s  %s\n",
				session.DisplayID(runs, s), s.Index, s.CreatedAt.Format("15:04:05"), stepLine(s))
		}
	}
	return nil
}

func writeFileList(stdout io.Writer, heading string, paths []string) {
	if len(paths) == 0 {
		return
	}
	fmt.Fprintf(stdout, "%s (%d):\n", heading, len(paths))
	for _, p := range paths {
		fmt.Fprintf(stdout, "  %s\n", p)
	}
}

func (e env) cmdDiff(args []string, stdout io.Writer) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: agent-rewind diff <from-step> <to-step>")
	}
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	_, from, err := session.ResolveStep(runs, args[0])
	if err != nil {
		return fmt.Errorf("resolving source step: %w", err)
	}
	_, to, err := session.ResolveStep(runs, args[1])
	if err != nil {
		return fmt.Errorf("resolving target step: %w", err)
	}
	d := snapshot.Diff(from.Manifest, to.Manifest)
	fmt.Fprintf(stdout, "diff %s -> %s: %d added, %d modified, %d deleted; %d captured ignore rule(s), %d export-preserve rule(s)\n",
		session.DisplayID(runs, from), session.DisplayID(runs, to), len(d.Added), len(d.Modified), len(d.Deleted), len(to.Manifest.Ignored), len(to.Manifest.Preserve))
	writeFileList(stdout, "+ added", d.Added)
	writeFileList(stdout, "~ modified", d.Modified)
	writeFileList(stdout, "- deleted", d.Deleted)
	if d.Empty() {
		fmt.Fprintln(stdout, "  no file changes")
	}
	return nil
}

func (e env) cmdPlan(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) != 1 {
		return fmt.Errorf("usage: agent-rewind plan <step>")
	}
	if err := e.ensureInit(); err != nil {
		return err
	}
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	_, target, err := session.ResolveStep(runs, f.rest[0])
	if err != nil {
		return err
	}
	_, plan, err := e.makeRewindPlan(target.Manifest)
	if err != nil {
		return err
	}
	writeRewindPlan(stdout, session.DisplayID(runs, target), plan, target.Manifest)
	return nil
}

func (e env) makeRewindPlan(target snapshot.Manifest) (snapshot.Manifest, snapshot.DiffResult, error) {
	// Preflight with exactly the checks Restore applies, against the live
	// ignore rules: a plan must never look executable when Restore would
	// refuse it (e.g. a path the target contains is now ignored).
	if err := snapshot.ValidateRestoreTarget(target, snapshot.LoadIgnorePatterns(e.root)); err != nil {
		return snapshot.Manifest{}, snapshot.DiffResult{}, err
	}
	if e.st != nil {
		verified := map[string]bool{}
		for _, en := range target.Files {
			if verified[en.Hash] {
				continue
			}
			if err := e.st.Verify(en.Hash); err != nil {
				return snapshot.Manifest{}, snapshot.DiffResult{}, fmt.Errorf("plan target blob unavailable: %w", err)
			}
			verified[en.Hash] = true
		}
	}
	current, err := snapshot.Capture(e.root, nil, nil)
	if err != nil {
		return snapshot.Manifest{}, snapshot.DiffResult{}, err
	}
	return current, snapshot.DiffForRestore(target, current), nil
}

func writeRewindPlan(stdout io.Writer, target string, d snapshot.DiffResult, manifest snapshot.Manifest) {
	fmt.Fprintf(stdout, "agent-rewind plan to %s: %d removed, %d replaced, %d restored\n",
		target, len(d.Added), len(d.Modified), len(d.Deleted))
	writeFileList(stdout, "- removed from workspace", d.Added)
	writeFileList(stdout, "~ replaced with recorded version", d.Modified)
	writeFileList(stdout, "+ restored from history", d.Deleted)
	if len(manifest.Ignored) > 0 {
		fmt.Fprintf(stdout, "  respecting %d ignore rule(s) captured with this step\n", len(manifest.Ignored))
	}
	if len(manifest.Preserve) > 0 {
		fmt.Fprintf(stdout, "  preserving local files matching: %s\n", strings.Join(manifest.Preserve, ", "))
	}
	if d.Empty() {
		fmt.Fprintln(stdout, "  workspace already matches this step")
	}
}

func (e env) cmdShow(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: agent-rewind show <step>")
	}
	runs, err := e.loadRuns()
	if err != nil {
		return err
	}
	run, step, err := session.ResolveStep(runs, f.rest[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "step %s (run %s, index %d, %s)\n", session.DisplayID(runs, step), run.ID, step.Index, step.CreatedAt.Format("2006-01-02 15:04:05"))
	fmt.Fprintf(stdout, "command: %s\n", strings.Join(run.Command, " "))
	if run.Incomplete {
		fmt.Fprintln(stdout, "recording incomplete or still running")
	}
	fmt.Fprintf(stdout, "changes from previous step: %s\n", stepLine(step))
	fmt.Fprintf(stdout, "files tracked at this step: %d\n", len(step.Manifest.Files))
	// tail of the captured log
	logPath := session.LogPath(e.rwDir, run.ID)
	if b, err := os.ReadFile(logPath); err == nil {
		lines := strings.Split(string(b), "\n")
		tail := lines
		if len(tail) > 15 {
			tail = tail[len(tail)-15:]
		}
		fmt.Fprintln(stdout, "--- terminal output (tail) ---")
		fmt.Fprintln(stdout, strings.Join(tail, "\n"))
	}
	return nil
}

func (e env) cmdGoto(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		fmt.Fprintln(stderr, "agent-rewind: usage: agent-rewind goto <step> [--yes] [--dry-run]")
		return 2
	}
	return e.gotoRef(f.rest[0], f.yes, f.dryRun, stdin, stdout, stderr)
}

func (e env) gotoRef(ref string, yes, dryRun bool, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := e.ensureInit(); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	_, step, err := session.ResolveStep(runs, ref)
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	disp := session.DisplayID(runs, step)
	current, plan, err := e.makeRewindPlan(step.Manifest)
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	writeRewindPlan(stdout, disp, plan, step.Manifest)
	if dryRun {
		return 0
	}
	if plan.Empty() {
		return 0
	}
	if !yes {
		fmt.Fprintf(stdout, "Apply this rewind to step %s? [y/N] ", disp)
		reader := bufio.NewReader(stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(strings.ToLower(line))
		if line != "y" && line != "yes" {
			fmt.Fprintln(stdout, "aborted (use --yes to skip this prompt)")
			return 1
		}
	}
	if err := e.restoreWithBackup(runs, step, ref, &current); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "rewound workspace to step %s.\n", disp)
	return 0
}

// restoreWithBackup snapshots the current tree as an undoable run, then
// restores the target step's manifest.
//
// The stale-plan equality check is a point-in-time check taken under the
// workspace lock: it catches changes since the plan was shown by other
// rewind processes and any other lock-cooperating tool. Processes that
// ignore .rewind/lock — arbitrary editors, for example — can still write
// during the restore itself; the OS advisory lock coordinates cooperating
// processes only, it is not a freeze on other writers.
func (e env) restoreWithBackup(runs []session.Run, target session.Step, ref string, expected *snapshot.Manifest) error {
	return e.restoreWithBackupCheckpoint(runs, target, ref, expected, nil)
}

// restoreWithBackupCheckpoint is the restore implementation with an optional
// interruption callback used by child-process regression tests.
func (e env) restoreWithBackupCheckpoint(runs []session.Run, target session.Step, ref string, expected *snapshot.Manifest, checkpoint func(string)) error {
	lk, err := acquireLock(e.rwDir)
	if err != nil {
		return err
	}
	defer lk.Release()
	cur, err := snapshot.Capture(e.root, e.st, &target.Manifest)
	if err != nil {
		return err
	}
	if expected != nil && !manifestsEqual(*expected, cur) {
		return fmt.Errorf("workspace changed after the rewind plan was shown; run the command again to review the updated plan")
	}
	if d := snapshot.DiffForRestore(target.Manifest, cur); d.Empty() {
		return nil // already there
	}
	backup := session.Run{
		ID:        session.NewRunID(),
		Name:      fmt.Sprintf("auto-backup before rewind to %s", session.DisplayID(runs, target)),
		Command:   []string{"agent-rewind", "goto", ref},
		StartedAt: time.Now(), ParentStep: target.ID(),
		Steps: []session.Step{{RunID: "", Index: 1, CreatedAt: time.Now(), Manifest: cur}},
	}
	backup.Steps[0].RunID = backup.ID
	if err := session.SaveRun(e.rwDir, backup); err != nil {
		return fmt.Errorf("saving safety backup: %w", err)
	}
	journal := restoreJournal{Version: 1, State: "applying", StartedAt: time.Now(), Before: cur, Target: target.Manifest}
	if err := writeRestoreJournal(e.restoreJournalPath(), journal); err != nil {
		return fmt.Errorf("writing restore recovery journal: %w", err)
	}
	var restoreErr error
	if checkpoint == nil {
		restoreErr = snapshot.Restore(e.root, e.st, target.Manifest)
	} else {
		restoreErr = snapshot.RestoreWithCheckpoint(e.root, e.st, target.Manifest, func(stage string) {
			checkpoint("restore-" + stage)
		})
	}
	if restoreErr != nil {
		rollbackErr := snapshot.RestoreRecovery(e.root, e.st, cur)
		if rollbackErr == nil {
			_ = os.Remove(e.restoreJournalPath())
			return fmt.Errorf("restore failed; the workspace was returned to its previous state and saved as run %s: %w", backup.ID, restoreErr)
		}
		return fmt.Errorf("restore failed and immediate recovery also failed; run any rewind command to retry recovery (backup run %s): restore: %v; recovery: %w", backup.ID, restoreErr, rollbackErr)
	}
	if checkpoint != nil {
		checkpoint("after-restore-before-journal-removal")
	}
	// The journal stays in "applying" until it is removed. If the process is
	// interrupted before cleanup, the next command rolls back to cur. Avoid
	// rewriting an existing journal here: replacement semantics differ across
	// operating systems, while rollback-on-interruption is safe everywhere.
	if err := os.Remove(e.restoreJournalPath()); err != nil && !os.IsNotExist(err) {
		rollbackErr := snapshot.RestoreRecovery(e.root, e.st, cur)
		if rollbackErr != nil {
			return fmt.Errorf("restore completed but its recovery journal could not be removed; recovery failed too (run any rewind command to retry): journal: %v; recovery: %w", err, rollbackErr)
		}
		return fmt.Errorf("restore completed but its recovery journal could not be removed; workspace was returned to its previous state: %w", err)
	}
	return nil
}

func (e env) cmdFork(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// ref is everything before the first "--"
	var ref string
	var command []string
	for i, a := range args {
		if a == "--" {
			command = args[i+1:]
			break
		}
		if ref == "" {
			ref = a
		}
	}
	if ref == "" || len(command) == 0 {
		fmt.Fprintln(stderr, "agent-rewind: usage: agent-rewind fork <step> -- <command...>")
		return 2
	}
	if err := e.ensureInit(); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	_, step, err := session.ResolveStep(runs, ref)
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	current, plan, err := e.makeRewindPlan(step.Manifest)
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	writeRewindPlan(stdout, session.DisplayID(runs, step), plan, step.Manifest)
	if err := e.restoreWithBackup(runs, step, ref, &current); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "fork: workspace at step %s; starting: %s\n", session.DisplayID(runs, step), strings.Join(command, " "))
	_, exit, err := ExecuteRun(e.root, e.rwDir, e.st, command, RunOptions{
		ParentStep: step.ID(), Stdin: stdin, Stdout: stdout, Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		if errors.Is(err, errLaunchFailed) {
			fmt.Fprintf(stderr, "fork: workspace remains restored to step %s; the new command did not start. Your pre-fork workspace is preserved in the auto-backup run (see `agent-rewind timeline`).\n", session.DisplayID(runs, step))
		}
		return 2
	}
	return exit
}

func (e env) cmdDoctor(stdout io.Writer) error {
	failed := false
	check := func(ok bool, msg string) {
		mark := "ok  "
		if !ok {
			mark = "FAIL"
			failed = true
		}
		fmt.Fprintf(stdout, "[%s] %s\n", mark, msg)
	}
	_, err := os.Stat(e.rwDir)
	check(err == nil, fmt.Sprintf(".rewind directory (%s)", e.rwDir))
	if err != nil {
		return fmt.Errorf("doctor found problems")
	}
	runs, err := e.loadRuns()
	check(err == nil, "session files readable")
	hashes := map[string]bool{}
	hashPaths := map[string][]string{}
	steps := 0
	for _, r := range runs {
		steps += len(r.Steps)
		for _, s := range r.Steps {
			for p, en := range s.Manifest.Files {
				hashes[en.Hash] = true
				hashPaths[en.Hash] = append(hashPaths[en.Hash], p)
			}
		}
	}
	missing, corrupt := 0, 0
	for h := range hashes {
		if !e.st.Has(h) {
			missing++
		} else if err := e.st.Verify(h); err != nil {
			corrupt++
		}
	}
	check(missing == 0, fmt.Sprintf("all %d referenced blobs present (missing: %d)", len(hashes), missing))
	check(corrupt == 0, fmt.Sprintf("blob contents intact (corrupt: %d)", corrupt))
	check(true, fmt.Sprintf("%d run(s), %d step(s) recorded", len(runs), steps))
	// Sensitive-looking paths recorded by older captures (current captures
	// exclude them by default). Warning only — doctor still passes.
	sensitive := map[string]bool{}
	for _, r := range runs {
		for _, s := range r.Steps {
			for p := range s.Manifest.Files {
				if snapshot.IsSensitivePath(p) {
					sensitive[p] = true
				}
			}
		}
	}
	if len(sensitive) > 0 {
		names := make([]string, 0, len(sensitive))
		for p := range sensitive {
			names = append(names, p)
		}
		sort.Strings(names)
		shown := names
		suffix := ""
		if len(shown) > 5 {
			shown = shown[:5]
			suffix = " …"
		}
		fmt.Fprintf(stdout, "[warn] %d sensitive-looking tracked file(s) in session history: %s%s\n (excluded from new captures; treat bundles containing them as secret)\n", len(names), strings.Join(shown, ", "), suffix)
	}
	// Content heuristic: tracked blobs whose bytes look like credential
	// material (matched content itself is never printed).
	credHits := map[string]bool{}
	for h, ps := range hashPaths {
		if data, err := e.st.Get(h); err == nil && looksLikeCredential(data) {
			for _, p := range ps {
				credHits[p] = true
			}
		}
	}
	if len(credHits) > 0 {
		names := make([]string, 0, len(credHits))
		for p := range credHits {
			names = append(names, p)
		}
		sort.Strings(names)
		shown := names
		suffix := ""
		if len(shown) > 5 {
			shown = shown[:5]
			suffix = " …"
		}
		fmt.Fprintf(stdout, "[warn] %d tracked file(s) whose content looks like credential material: %s%s\n (heuristic match; review and rotate if real)\n", len(names), strings.Join(shown, ", "), suffix)
	}
	inv := e.blobInventory()
	unref := 0
	for h := range inv {
		if !hashes[h] {
			unref++
		}
	}
	if len(inv) > 0 {
		check(true, fmt.Sprintf("store holds %d blob(s), %d unreferenced (see `agent-rewind prune`)", len(inv), unref))
	}
	if failed {
		return fmt.Errorf("doctor found problems")
	}
	fmt.Fprintln(stdout, "doctor: healthy")
	return nil
}
