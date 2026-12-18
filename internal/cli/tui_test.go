package cli

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/oomerevren-beep/agent-rewind/internal/session"
)

func sampleTUIModel() (tuiModel, *uiAction) {
	runs := []session.Run{{ID: "run1"}}
	steps := []session.Step{{RunID: "run1", Index: 1}}
	action := &uiAction{kind: "quit"}
	return newTUIModel(runs, steps, action), action
}

func TestTUIViewAtSmallTerminalSizes(t *testing.T) {
	for _, size := range []struct{ width, height int }{{1, 1}, {20, 5}, {40, 12}, {120, 40}} {
		m, _ := sampleTUIModel()
		updated, _ := m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		view := updated.(tuiModel).View()
		if !strings.Contains(view, "timeline") {
			t.Errorf("size %dx%d: expected timeline view, got %q", size.width, size.height, view)
		}
	}
}

func TestTUIQuitAndCtrlC(t *testing.T) {
	for _, key := range []string{"q", "ctrl+c"} {
		m, action := sampleTUIModel()
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if key == "ctrl+c" {
			_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
		}
		if cmd == nil {
			t.Fatalf("key %q should quit the TUI", key)
		}
		if action.kind != "quit" {
			t.Fatalf("key %q action = %q, want quit", key, action.kind)
		}
	}
}

func TestTUIEscapeCancelsForkWithoutAction(t *testing.T) {
	m, action := sampleTUIModel()
	m.mode = modeFork
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if got := updated.(tuiModel).mode; got != modeMenu {
		t.Fatalf("escape from fork mode returned to mode %d, want menu", got)
	}
	if action.kind != "quit" {
		t.Fatalf("cancelled fork changed action to %q", action.kind)
	}
}
