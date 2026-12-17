package cli

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
)

// cmdUIPrompt is the line-based timeline picker used when stdin/stdout is
// not a terminal. It drives the same operations as the scriptable commands.
func (e env) cmdUIPrompt(stdin io.Reader, stdout, stderr io.Writer) int {
	if err := e.ensureInit(); err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	steps := session.AllSteps(runs)
	if len(steps) == 0 {
		fmt.Fprintln(stdout, "no steps recorded yet — try: agent-rewind run -- <your agent command>")
		return 0
	}
	reader := bufio.NewReader(stdin)
	prompt := func(label string) (string, bool) {
		fmt.Fprint(stdout, label)
		line, err := reader.ReadString('\n')
		if err != nil && line == "" {
			return "", false
		}
		return strings.TrimSpace(line), true
	}

	for {
		fmt.Fprintln(stdout, "\n=== rewind timeline ===")
		for i, s := range steps {
			fmt.Fprintf(stdout, "%2d) %-10s step %-3d %s\n", i+1, session.DisplayID(runs, s), s.Index, stepLine(s))
		}
		choice, ok := prompt("step number (q = quit): ")
		if !ok || strings.EqualFold(choice, "q") {
			return 0
		}
		n, err := strconv.Atoi(choice)
		if err != nil || n < 1 || n > len(steps) {
			fmt.Fprintln(stdout, "please enter a number from the list, or q")
			continue
		}
		target := steps[n-1]
		fmt.Fprintf(stdout, "\nstep %s: %s\n  1) rewind workspace here\n  2) show details\n  3) fork: rewind + run a new command\n  4) back\n", session.DisplayID(runs, target), stepLine(target))
		action, ok := prompt("action: ")
		if !ok {
			return 0
		}
		switch action {
		case "1":
			// Refresh runs: ids/positions may have shifted after earlier actions.
			runs, _ = e.loadRuns()
			current, plan, err := e.makeRewindPlan(target.Manifest)
			if err == nil {
				writeRewindPlan(stdout, session.DisplayID(runs, target), plan, target.Manifest)
				err = e.restoreWithBackup(runs, target, target.ID(), &current)
			}
			if err != nil {
				fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
			} else {
				fmt.Fprintf(stdout, "rewound to %s (previous state auto-saved as a backup run)\n", session.DisplayID(runs, target))
			}
			runs, _ = e.loadRuns()
			steps = session.AllSteps(runs)
		case "2":
			_ = e.cmdShow([]string{session.DisplayID(runs, target)}, stdout)
		case "3":
			cmdline, ok := prompt("command to run from this step (e.g. codex \"try again\"): ")
			if !ok || cmdline == "" {
				fmt.Fprintln(stdout, "cancelled")
				continue
			}
			parts, serr := splitCommandLine(cmdline)
			if serr != nil || len(parts) == 0 {
				fmt.Fprintf(stdout, "invalid command (%v) — quote arguments with \"...\"; cancelled\n", serr)
				continue
			}
			runs, _ = e.loadRuns()
			current, plan, err := e.makeRewindPlan(target.Manifest)
			if err == nil {
				writeRewindPlan(stdout, session.DisplayID(runs, target), plan, target.Manifest)
				err = e.restoreWithBackup(runs, target, target.ID(), &current)
			}
			if err != nil {
				fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
				continue
			}
			fmt.Fprintf(stdout, "fork: workspace at step %s; starting: %s\n", session.DisplayID(runs, target), cmdline)
			_, _, _ = ExecuteRun(e.root, e.rwDir, e.st, parts, RunOptions{
				ParentStep: target.ID(), Stdin: reader, Stdout: stdout, Stderr: stderr,
			})
			runs, _ = e.loadRuns()
			steps = session.AllSteps(runs)
		default:
			continue
		}
	}
}
