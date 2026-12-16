package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// g on the Agents page closes the screen to start Claude Code, and the page's
// footer says so; with no g pressed, nothing is asked of the caller.
func TestGStartsClaudeCode(t *testing.T) {
	home(t)
	launchClaude.Store(false)
	t.Cleanup(func() { launchClaude.Store(false) })
	m := newModel()
	m.w, m.h = 160, 40
	if m.page != pageAgents || len(m.agents) == 0 {
		t.Skip("no Agents page with an agent here")
	}
	if !strings.Contains(m.View(), "launch Claude Code") {
		t.Fatalf("the Agents page doesn't say g starts Claude Code:\n%s", m.View())
	}
	if LaunchRequested() {
		t.Fatal("a launch was asked for before any key")
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("g")})
	_ = next
	if cmd == nil {
		t.Fatal("g did nothing")
	}
	if msg := cmd(); msg != tea.Quit() {
		t.Fatalf("g returned %v, not a quit", msg)
	}
	if !LaunchRequested() {
		t.Fatal("g quit without asking the caller to start Claude Code")
	}
}
