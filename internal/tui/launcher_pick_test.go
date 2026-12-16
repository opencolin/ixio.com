package tui

import (
	"testing"

	"github.com/yetone/magpie/internal/launcher"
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
