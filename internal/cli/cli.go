// Package cli implements the rewind command line.
package cli

import (
	"bufio"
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

const version = "0.1.1"

const helpText = `agent-rewind — time machine for coding agents

Usage:
  rewind run [--interval 1s] [--name N] -- <agent command...>   record a run
  rewind list                                                   list runs & steps
  rewind timeline                                               step-by-step tree
  rewind show <step>                                            diff of one step
  rewind <step> [--yes]                                         rewind workspace to a step
  rewind goto <step> [--yes]                                    same as above
  rewind fork <step> -- <command...>                            rewind, then run a new command from there
  rewind ui                                                     interactive timeline picker
  rewind export <step> [--out file.rewind.tar.gz]               shareable session bundle
  rewind import <file.rewind.tar.gz>                            import a bundle
  rewind init                                                   create .rewind/ in this directory
  rewind doctor                                                 verify store integrity
  rewind prune [--dry-run] [--older-than 30d] [--keep-last 1]   delete old runs + unreferenced blobs
  rewind version

Steps are addressed as:  3            (step 3 of the latest run)
                         r2s3         (step 3 of run 2)
                         <full id>    (e.g. 20260101-120000-ab12cds3, prefixes work)

Run from your project root. Examples:
  rewind run -- claude
  rewind run --interval 500ms -- codex "fix the tests"
  rewind timeline
  rewind 2
  rewind fork 2 -- codex "use a different approach"
`

type env struct {
	root  string
	rwDir string
	st    *store.Store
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
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	cmd, rest := args[0], args[1:]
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
		// Bare step reference: `rewind 3` / `rewind r2s1 --yes`
		if ref, yes, ok := parseBareRef(cmd, rest); ok {
			return e.gotoRef(ref, yes, stdin, stdout, stderr)
		}
		fmt.Fprintf(stderr, "rewind: unknown command %q\n\n%s", cmd, helpText)
		return 2
	}
}

func code(err error, stderr io.Writer) int {
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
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
	fmt.Fprintf(stdout, "initialized %s\nnext: rewind run -- <your agent command>\n", e.rwDir)
	return nil
}

// parseFlagArgs splits [--name v] [--interval d] [--out f] [--yes] [--] [rest...]
type flagArgs struct {
	name      string
	interval  time.Duration
	out       string
	yes       bool
	dryRun    bool
	olderThan string
	keepLast  int
	rest      []string
	afterDD   []string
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
		case strings.HasPrefix(a, "--interval="):
			if d, err := time.ParseDuration(strings.TrimPrefix(a, "--interval=")); err == nil {
				f.interval = d
			}
			i++
		case strings.HasPrefix(a, "--out="):
			f.out = strings.TrimPrefix(a, "--out=")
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

func parseBareRef(first string, rest []string) (string, bool, bool) {
	yes := false
	for _, a := range rest {
		if a == "--yes" || a == "-y" {
			yes = true
		}
	}
	// numeric step or r<N>s<M>
	if _, err := strconv.Atoi(first); err == nil {
		return first, yes, true
	}
	if strings.HasPrefix(first, "r") && strings.Contains(first, "s") {
		return first, yes, true
	}
	return "", false, false
}

func (e env) ensureInit() error {
	if _, err := os.Stat(e.rwDir); os.IsNotExist(err) {
		return fmt.Errorf("no .rewind/ here — run `rewind init` (or `rewind run -- ...`, which initializes automatically)")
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
		fmt.Fprintln(stderr, "rewind: usage: rewind run -- <cmd...>")
		return 2
	}
	if err := e.init(io.Discard, io.Discard); err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	_, exit, err := ExecuteRun(e.root, e.rwDir, e.st, command, RunOptions{
		Name: f.name, Interval: f.interval, Stdin: stdin, Stdout: stdout, Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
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
		fmt.Fprintln(stdout, "no runs yet — try: rewind run -- <your agent command>")
		return nil
	}
	for i, r := range runs {
		cmd := strings.Join(r.Command, " ")
		if len(cmd) > 56 {
			cmd = cmd[:56] + "…"
		}
		fmt.Fprintf(stdout, "r%d  %s  %s  steps=%d exit=%d  %s\n",
			i+1, r.ID, r.StartedAt.Format("2006-01-02 15:04:05"), len(r.Steps), r.ExitCode, cmd)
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
		fmt.Fprintln(stdout, "no runs yet — try: rewind run -- <your agent command>")
		return nil
	}
	for i, r := range runs {
		fmt.Fprintf(stdout, "\nrun r%d — %s  (%s)\n", i+1, strings.Join(r.Command, " "), r.StartedAt.Format("15:04:05"))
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

func (e env) cmdShow(args []string, stdout io.Writer) error {
	f := parseFlags(args)
	if len(f.rest) == 0 {
		return fmt.Errorf("usage: rewind show <step>")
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
		fmt.Fprintln(stderr, "rewind: usage: rewind goto <step> [--yes]")
		return 2
	}
	return e.gotoRef(f.rest[0], f.yes, stdin, stdout, stderr)
}

func (e env) gotoRef(ref string, yes bool, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := e.ensureInit(); err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	_, step, err := session.ResolveStep(runs, ref)
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	disp := session.DisplayID(runs, step)
	if !yes {
		cur, cerr := snapshot.Capture(e.root, e.st, &step.Manifest)
		if cerr != nil {
			fmt.Fprintf(stderr, "rewind: %v\n", cerr)
			return 2
		}
		d := snapshot.Diff(step.Manifest, cur)
		fmt.Fprintf(stdout, "Rewind workspace to step %s? (%d file(s) removed, %d restored, %d revived) [y/N] ",
			disp, len(d.Added), len(d.Modified), len(d.Deleted))
		reader := bufio.NewReader(stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(strings.ToLower(line))
		if line != "y" && line != "yes" {
			fmt.Fprintln(stdout, "aborted (use --yes to skip this prompt)")
			return 1
		}
	}
	if err := e.restoreWithBackup(runs, step, ref); err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "rewound workspace to step %s.\n", disp)
	return 0
}

// restoreWithBackup snapshots the current tree as an undoable run, then
// restores the target step's manifest.
func (e env) restoreWithBackup(runs []session.Run, target session.Step, ref string) error {
	lk, err := acquireLock(e.rwDir)
	if err != nil {
		return err
	}
	defer lk.Release()
	cur, err := snapshot.Capture(e.root, e.st, &target.Manifest)
	if err != nil {
		return err
	}
	if d := snapshot.Diff(target.Manifest, cur); d.Empty() {
		return nil // already there
	}
	backup := session.Run{
		ID:        session.NewRunID(),
		Name:      fmt.Sprintf("auto-backup before rewind to %s", session.DisplayID(runs, target)),
		Command:   []string{"rewind", "goto", ref},
		StartedAt: time.Now(), ParentStep: target.ID(),
		Steps: []session.Step{{RunID: "", Index: 1, CreatedAt: time.Now(), Manifest: cur}},
	}
	backup.Steps[0].RunID = backup.ID
	if err := session.SaveRun(e.rwDir, backup); err != nil {
		return fmt.Errorf("saving safety backup: %w", err)
	}
	if err := snapshot.Restore(e.root, e.st, target.Manifest); err != nil {
		return fmt.Errorf("restore failed (your pre-rewind state is saved as run %s): %w", backup.ID, err)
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
		fmt.Fprintln(stderr, "rewind: usage: rewind fork <step> -- <command...>")
		return 2
	}
	if err := e.ensureInit(); err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	_, step, err := session.ResolveStep(runs, ref)
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 2
	}
	if err := e.restoreWithBackup(runs, step, ref); err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "fork: workspace at step %s; starting: %s\n", session.DisplayID(runs, step), strings.Join(command, " "))
	_, exit, err := ExecuteRun(e.root, e.rwDir, e.st, command, RunOptions{
		ParentStep: step.ID(), Stdin: stdin, Stdout: stdout, Stderr: stderr,
	})
	if err != nil {
		fmt.Fprintf(stderr, "rewind: %v\n", err)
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
		check(true, fmt.Sprintf("store holds %d blob(s), %d unreferenced (see `rewind prune`)", len(inv), unref))
	}
	if failed {
		return fmt.Errorf("doctor found problems")
	}
	fmt.Fprintln(stdout, "doctor: healthy")
	return nil
}
