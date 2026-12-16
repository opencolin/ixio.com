package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/yetone/magpie/internal/launcher"
	"github.com/yetone/magpie/internal/provider"
)

// The sandboxes read in the background put the Sandbox cursor on the last
// start's, unless the user has moved it since.
func TestLauncherSandboxesKeepTheUsersPick(t *testing.T) {
	read := sandboxesMsg{{ID: "here", Ready: true}, {ID: "docker", Ready: true}, {ID: "luxor", Ready: true}}
	start := func(moved bool) launcherModel {
		return launcherModel{
			st:        launcher.State{Sandbox: "docker"},
			sandboxes: []launcher.Sandbox{{ID: "here", Ready: true}, {ID: "docker"}, {ID: "luxor"}},
			sbMoved:   moved,
		}
	}
	got, _ := start(false).Update(read)
	if i := got.(launcherModel).cur[paneSandbox]; i != 1 {
		t.Errorf("with nothing moved the cursor is on %d, not the last start's (1)", i)
	}
	m := start(true)
	m.cur[paneSandbox] = 2
	got, _ = m.Update(read)
	if i := got.(launcherModel).cur[paneSandbox]; i != 2 {
		t.Errorf("the user's pick moved from 2 to %d", i)
	}
}

// A model picked from a provider's whole list, not served yet, is still the
// pick when the lists are read again.
func TestLauncherModelsKeepACataloguePick(t *testing.T) {
	m := launcherModel{
		agents: []launcher.AgentRow{{ID: "claude"}},
		models: []launcher.ModelRow{{Ref: "openrouter/some/model", Label: "m"}},
	}
	got, _ := m.Update(modelsMsg{})
	g := got.(launcherModel)
	if len(g.models) == 0 || g.models[0].Ref != "openrouter/some/model" || g.cur[paneModel] != 0 {
		t.Errorf("the pick is gone: %+v at %d", g.models, g.cur[paneModel])
	}
}

// While searching, lists read again leave the search going, with results and a
// cursor that agree.
func TestLauncherModelsDuringASearch(t *testing.T) {
	m := launcherModel{
		agents: []launcher.AgentRow{{ID: "claude"}},
		mode:   launchFind,
		find:   newInput(""),
		found:  []launcher.ModelRow{{Ref: "openrouter/a", Label: "a"}, {Ref: "openrouter/b", Label: "b"}},
	}
	m.cur[paneModel] = 1
	got, _ := m.Update(modelsMsg{})
	g := got.(launcherModel)
	if g.mode != launchFind || !g.hasCat {
		t.Errorf("the search ended or lost its lists: mode %v, hasCat %v", g.mode, g.hasCat)
	}
	if n := len(g.found); g.cur[paneModel] < 0 || n > 0 && g.cur[paneModel] >= n {
		t.Errorf("the cursor %d is outside the %d results", g.cur[paneModel], n)
	}
}

// Enter on a sandbox ixio can set up asks for that, with the picks; on one it
// can't, or with a model that can't go there, it says why.
func TestLauncherEnterSetsASandboxUp(t *testing.T) {
	enter := func(sb launcher.Sandbox, r launcher.ModelRow) launcherModel {
		m := launcherModel{agents: []launcher.AgentRow{{ID: "claude", Name: "Claude Code"}}, models: []launcher.ModelRow{r}, sandboxes: []launcher.Sandbox{sb}}
		got, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		return got.(launcherModel)
	}
	luxor := launcher.Sandbox{ID: "luxor", Name: "Luxor", Remote: true, Needs: "install the luxor CLI", Setup: "installs its command-line tool"}
	model := launcher.ModelRow{Ref: "aisa/x", Label: "X"}
	want := LauncherResult{SetUp: true, Choice: launcher.Choice{Agent: "claude", Model: "aisa/x", Sandbox: "luxor"}}
	if g := enter(luxor, model); g.result.SetUp != want.SetUp || g.result.Start || g.result.Choice.Sandbox != "luxor" || g.result.Choice.Model != "aisa/x" {
		t.Errorf("got %+v, want %+v", g.result, want)
	}
	if g := enter(luxor, launcher.ModelRow{Ref: "claude/x", Label: "X", Account: true}); g.result.SetUp || !strings.Contains(g.flash, "sign-in") {
		t.Errorf("a model that can't go there: %+v, %q", g.result, g.flash)
	}
	if g := enter(launcher.Sandbox{ID: "docker", Name: "Docker", Needs: "start Docker"}, model); g.result.SetUp || g.result.Start || !strings.Contains(g.flash, "start Docker") {
		t.Errorf("one that is the user's to set up: %+v, %q", g.result, g.flash)
	}
	luxor.Ready, luxor.Setup = true, ""
	if g := enter(luxor, model); !g.result.Start || g.result.SetUp {
		t.Errorf("one that is ready: %+v", g.result)
	}
}

// After a set-up the launcher is back on what was picked, a model of a
// provider's whole list included, not on the last start's.
func TestLauncherOpensOnItsPicks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the agents are found by their scripts")
	}
	bin := t.TempDir()
	for _, n := range []string{"claude", "codex"} {
		if err := os.WriteFile(filepath.Join(bin, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "m1"}, {"id": "m2"}}})
	}))
	defer srv.Close()
	p := provider.Provider{ID: "relay", Name: "Relay", Key: "k", Chat: srv.URL + "/v1", Models: []string{"m1"}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	defer provider.Delete("relay")
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := newLauncher(launcher.Choice{Agent: "codex", Model: "relay/m2", Sandbox: "luxor"})
	if a := m.agent(); a == nil || a.ID != "codex" {
		t.Errorf("the agent is %+v", a)
	}
	if r := m.model(); r == nil || r.Ref != "relay/m2" {
		t.Errorf("the model is %+v", r)
	}
	// set up, or turned down: it is under the cursor either way
	for _, ready := range []bool{true, false} {
		got, _ := m.Update(sandboxesMsg{{ID: "here", Ready: true}, {ID: "docker"}, {ID: "luxor", Ready: ready}})
		g := got.(launcherModel)
		if sb := g.sandbox(); sb.ID != "luxor" || sb.Ready != ready {
			t.Errorf("the sandbox is %+v", sb)
		}
	}
}
