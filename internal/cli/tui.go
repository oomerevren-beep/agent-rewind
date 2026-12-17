package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/oomerevren-beep/agent-rewind/internal/session"
)

// cmdUI chooses the full-screen TUI on a real terminal and falls back to the
// line-based picker otherwise (pipes, scripts, CI).
func (e env) cmdUI(stdin io.Reader, stdout, stderr io.Writer) int {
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
	f, isFile := stdin.(*os.File)
	if !isFile || !term.IsTerminal(int(f.Fd())) {
		return e.cmdUIPrompt(stdin, stdout, stderr)
	}
	action := &uiAction{kind: "quit"}
	m := newTUIModel(runs, steps, action)
	prog := tea.NewProgram(m, tea.WithAltScreen(), tea.WithInput(stdin))
	if _, err := prog.Run(); err != nil {
		// Terminal misbehaved (e.g. dumb term): degrade gracefully.
		return e.cmdUIPrompt(stdin, stdout, stderr)
	}
	return e.execUIAction(action, stdin, stdout, stderr)
}

type uiAction struct {
	kind    string // quit | rewind | show | fork
	step    session.Step
	command []string
}

func (e env) execUIAction(a *uiAction, stdin io.Reader, stdout, stderr io.Writer) int {
	if a == nil || a.kind == "quit" {
		return 0
	}
	runs, err := e.loadRuns()
	if err != nil {
		fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
		return 2
	}
	disp := session.DisplayID(runs, a.step)
	switch a.kind {
	case "show":
		return code(e.cmdShow([]string{disp}, stdout), stderr)
	case "rewind":
		current, plan, err := e.makeRewindPlan(a.step.Manifest)
		if err == nil {
			writeRewindPlan(stdout, disp, plan, a.step.Manifest)
			err = e.restoreWithBackup(runs, a.step, a.step.ID(), &current)
		}
		if err != nil {
			fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "rewound to %s (previous state auto-saved as a backup run)\n", disp)
		return 0
	case "fork":
		if len(a.command) == 0 {
			return 0
		}
		current, plan, err := e.makeRewindPlan(a.step.Manifest)
		if err == nil {
			writeRewindPlan(stdout, disp, plan, a.step.Manifest)
			err = e.restoreWithBackup(runs, a.step, a.step.ID(), &current)
		}
		if err != nil {
			fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "fork: workspace at step %s; starting: %s\n", disp, strings.Join(a.command, " "))
		_, exit, err := ExecuteRun(e.root, e.rwDir, e.st, a.command, RunOptions{
			ParentStep: a.step.ID(), Stdin: stdin, Stdout: stdout, Stderr: stderr,
		})
		if err != nil {
			fmt.Fprintf(stderr, "agent-rewind: %v\n", err)
			return 2
		}
		return exit
	}
	return 0
}

const (
	modeList = iota
	modeMenu
	modeFork
)

type tuiModel struct {
	runs       []session.Run
	steps      []session.Step
	cursor     int
	menuCursor int
	mode       int
	input      textinput.Model
	w, h       int
	action     *uiAction
	forkErr    string
}

var menuItems = []string{"rewind workspace here", "show details", "fork: rewind + run new command", "back"}

func newTUIModel(runs []session.Run, steps []session.Step, action *uiAction) tuiModel {
	ti := textinput.New()
	ti.Placeholder = "codex \"fix it differently\""
	ti.CharLimit = 300
	ti.Width = 60
	return tuiModel{runs: runs, steps: steps, mode: modeList, input: ti, action: action}
}

func (m tuiModel) Init() tea.Cmd { return textinput.Blink }

func (m *tuiModel) cur() session.Step { return m.steps[m.cursor] }

func (m tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tea.KeyMsg:
		switch m.mode {
		case modeList:
			switch msg.String() {
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.steps)-1 {
					m.cursor++
				}
			case "enter":
				m.mode = modeMenu
				m.menuCursor = 0
			case "q", "ctrl+c":
				m.action.kind = "quit"
				return m, tea.Quit
			}
		case modeMenu:
			switch msg.String() {
			case "up", "k":
				if m.menuCursor > 0 {
					m.menuCursor--
				}
			case "down", "j":
				if m.menuCursor < len(menuItems)-1 {
					m.menuCursor++
				}
			case "esc", "backspace":
				m.mode = modeList
			case "enter":
				switch m.menuCursor {
				case 0:
					m.action.kind = "rewind"
					m.action.step = m.cur()
					return m, tea.Quit
				case 1:
					m.action.kind = "show"
					m.action.step = m.cur()
					return m, tea.Quit
				case 2:
					m.mode = modeFork
					return m, textinput.Blink
				default:
					m.mode = modeList
				}
			case "q", "ctrl+c":
				m.action.kind = "quit"
				return m, tea.Quit
			}
		case modeFork:
			m.forkErr = ""
			switch msg.String() {
			case "esc":
				m.mode = modeMenu
			case "enter":
				parts, serr := splitCommandLine(m.input.Value())
				if serr != nil {
					m.forkErr = serr.Error() + " (check quotes)"
					break
				}
				if len(parts) == 0 {
					m.mode = modeMenu
					break
				}
				m.action.kind = "fork"
				m.action.step = m.cur()
				m.action.command = parts
				return m, tea.Quit
			default:
				var cmd tea.Cmd
				m.input, cmd = m.input.Update(msg)
				return m, cmd
			}
		}
	}
	return m, nil
}

func (m tuiModel) View() string {
	var b strings.Builder
	switch m.mode {
	case modeList:
		b.WriteString("agent-rewind — timeline   ↑/↓ or j/k move · enter: actions · q: quit\n\n")
		maxLines := m.h - 4
		if maxLines < 5 {
			maxLines = 5
		}
		start := 0
		if len(m.steps) > maxLines {
			start = m.cursor - maxLines/2
			if start < 0 {
				start = 0
			}
			if start+maxLines > len(m.steps) {
				start = len(m.steps) - maxLines
			}
		}
		end := start + maxLines
		if end > len(m.steps) {
			end = len(m.steps)
		}
		for i := start; i < end; i++ {
			s := m.steps[i]
			marker := "   "
			disp := session.DisplayID(m.runs, s)
			line := fmt.Sprintf("%-10s step %-3d %s", disp, s.Index, stepLine(s))
			if i == m.cursor {
				marker = "▶  "
				line = "\x1b[36m" + line + "\x1b[0m"
			}
			b.WriteString(marker + line + "\n")
		}
	case modeMenu:
		s := m.cur()
		fmt.Fprintf(&b, "step %s\n  %s\n\n", session.DisplayID(m.runs, s), stepLine(s))
		for i, item := range menuItems {
			marker := "   "
			if i == m.menuCursor {
				marker = "▶  "
				item = "\x1b[36m" + item + "\x1b[0m"
			}
			b.WriteString(marker + item + "\n")
		}
		b.WriteString("\nenter: confirm · esc: back\n")
	case modeFork:
		s := m.cur()
		fmt.Fprintf(&b, "fork from step %s — type the new command (quotes group arguments):\n\n  %s\n\nenter: run (workspace is rewound first) · esc: cancel\n",
			session.DisplayID(m.runs, s), m.input.View())
		if m.forkErr != "" {
			b.WriteString("\n\x1b[31m" + m.forkErr + "\x1b[0m\n")
		}
	}
	return b.String()
}
