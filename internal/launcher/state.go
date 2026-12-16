// Package launcher is what `ixio` with no arguments offers: pick an agent, a
// model and a sandbox, and start. It holds the choices (which agents are
// installed, which models magpie serves them, which sandboxes are ready),
// remembers the last ones, and builds what a start runs. The screen is
// internal/tui/launcher.go; the starting is internal/cli/launch_cli.go.
package launcher

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
)

// State is what the launcher remembers between starts, in launcher.json
// beside the rest of ixio's settings. The next start opens on the last
// choice, so Enter alone repeats it.
//
// Room for a memory layer: the file is versioned and read leniently (unknown
// keys are kept out of the way, a newer file is not an error), so what a
// memory of past sessions needs to keep can be added here without a move.
// Nothing of that is built.
type State struct {
	Version int `json:"version"`
	// Agent and Sandbox are those of the last start.
	Agent   string `json:"agent,omitempty"`
	Sandbox string `json:"sandbox,omitempty"`
	// Models is the catalog model each agent was last started on.
	Models map[string]string `json:"models,omitempty"`
	// Used is when each agent was last started, in Unix seconds: the agents
	// are listed last used first.
	Used map[string]int64 `json:"used,omitempty"`
}

const stateVersion = 1

var stateMu sync.Mutex

// StatePath is launcher.json.
func StatePath() string { return filepath.Join(appdir.Config(), "launcher.json") }

// Load is the remembered choices, empty when there are none or the file
// can't be read: a launcher that forgets is not an error.
func Load() State {
	stateMu.Lock()
	defer stateMu.Unlock()
	return load()
}

func load() State {
	var s State
	b, err := os.ReadFile(StatePath())
	if err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Models == nil {
		s.Models = map[string]string{}
	}
	if s.Used == nil {
		s.Used = map[string]int64{}
	}
	return s
}

// Save writes s as the remembered choices.
func (s State) Save() error {
	stateMu.Lock()
	defer stateMu.Unlock()
	return s.write()
}

func (s State) write() error {
	s.Version = stateVersion
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(StatePath()), 0o700); err != nil {
		return err
	}
	return edit.WriteAtomic(StatePath(), append(b, '\n'))
}

// Remember keeps c as the last start, at the time at.
func Remember(c Choice, at time.Time) error {
	stateMu.Lock()
	defer stateMu.Unlock()
	s := load()
	s.Agent, s.Sandbox = c.Agent, c.Sandbox
	if c.Model != "" {
		s.Models[c.Agent] = c.Model
	}
	s.Used[c.Agent] = at.Unix()
	return s.write()
}

// order is ids with the most recently used first; ids never used keep their
// order, after those used.
func (s State) order(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.SliceStable(out, func(i, j int) bool { return s.Used[out[i]] > s.Used[out[j]] })
	return out
}
