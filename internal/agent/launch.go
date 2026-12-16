package agent

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/edit"
)

// The launcher (internal/launcher, `ixio` with no arguments) starts one of a
// few agents on a model of magpie's, each on a settings folder of magpie's
// own, so the user's own ~/.claude, ~/.codex and OpenCode config stay as they
// are (claude_launch.go, codex_launch.go, opencode_launch.go). This file is
// what it asks of the agents: the agents it starts, the models a start can
// pick among, and what a start needs to run.

// LaunchKind is an agent the launcher starts.
type LaunchKind struct {
	ID   string // claude, codex, opencode
	Name string
	Bin  string // the command it is started with
}

// LaunchKinds are the agents the launcher starts, in the order it first
// offers them.
var LaunchKinds = []LaunchKind{
	{ID: "claude", Name: "Claude Code", Bin: "claude"},
	{ID: "codex", Name: "Codex", Bin: "codex"},
	{ID: "opencode", Name: "OpenCode", Bin: "opencode"},
}

// LaunchKindOf is the launch kind id names, or its alias.
func LaunchKindOf(id string) (LaunchKind, bool) {
	id = strings.ToLower(strings.TrimSpace(id))
	switch id {
	case "claude-code", "cc":
		id = "claude"
	case "oc":
		id = "opencode"
	}
	for _, k := range LaunchKinds {
		if k.ID == id {
			return k, true
		}
	}
	return LaunchKind{}, false
}

// launchAgent is the launch folder of kind as an agent.
func launchAgent(kind, home string) (*Agent, error) {
	switch kind {
	case "claude":
		return claudeLaunch(home), nil
	case "codex":
		return codexLaunch(home), nil
	case "opencode":
		return opencodeLaunch(home), nil
	}
	return nil, fmt.Errorf("magpie doesn't start %q", kind)
}

// LaunchModel is one model a start of an agent can pick.
type LaunchModel struct {
	Value string // what the agent's model field is set to
	Ref   string // the catalog model, the same in every agent
	Label string
	Group string // the provider's name, as the picker groups it
	Note  string
	// Context is the tokens the model takes, when known
	Context int
	// Now says the launch folder is on this model now
	Now bool
}

// LaunchModels are the models of magpie's the launch folder of kind can start
// on, with the one it is on marked. The agent's own models, which it asks its
// own sign-in for with magpie not in the way, are left out: a start goes
// through the gateway.
func LaunchModels(kind, home string) ([]LaunchModel, error) {
	a, err := launchAgent(kind, home)
	if err != nil {
		return nil, err
	}
	f := a.Field("model")
	if f == nil {
		return nil, fmt.Errorf("%s has no model to pick", a.Name)
	}
	now := f.Get()
	var out []LaunchModel
	for _, o := range a.Picks(*f, a.Values()) {
		if o.Value == "" || o.Ref == "" && !o.Served {
			continue
		}
		ref := o.Ref
		if ref == "" {
			ref = o.Value
		}
		label := o.Label
		if label == "" {
			label = o.Value
		}
		out = append(out, LaunchModel{
			Value: o.Value, Ref: ref, Label: label, Group: o.Group, Note: o.Note,
			Context: o.Context, Now: o.Value == now,
		})
	}
	return out, nil
}

// LaunchPlan is what a start of an agent needs beside the user's own
// arguments.
type LaunchPlan struct {
	// Args go before the user's own
	Args []string
	// Env is KEY=value, over the environment the start has
	Env []string
	// Dir is the settings folder (or file, for Claude Code) the start reads
	Dir string
}

// LaunchValue is the value of the model field that starts the launch folder
// of kind on model: model is one of its LaunchModels by value, catalog ref or
// label, and the answer the agent's own spelling of it (OpenCode's
// magpie/<ref>, Claude Code's dashed one).
func LaunchValue(kind, home, model string) (string, error) {
	ms, err := LaunchModels(kind, home)
	if err != nil {
		return "", err
	}
	for _, by := range []func(LaunchModel) string{
		func(m LaunchModel) string { return m.Value },
		func(m LaunchModel) string { return m.Ref },
		func(m LaunchModel) string { return m.Label },
	} {
		for _, m := range ms {
			if strings.EqualFold(by(m), model) {
				return m.Value, nil
			}
		}
	}
	return "", fmt.Errorf("%s isn't a model ixio serves for %s: `ixio models` lists them", model, kind)
}

// LaunchPrepare sets the launch folder of kind up for a start: connected the
// first time as Connect connects the agent, brought up to the catalog and to
// the gateway's address after that, and set on model (a LaunchModel's Value,
// Ref or Label) when that is not "". It answers what the start needs.
func LaunchPrepare(kind, home, model string) (LaunchPlan, error) {
	if kind == "claude" {
		path, err := ClaudeLaunch(home)
		if err != nil {
			return LaunchPlan{}, err
		}
		if model != "" {
			v, err := LaunchValue(kind, home, model)
			if err != nil {
				return LaunchPlan{}, err
			}
			if err := claudeLaunch(home).Pick("model", v); err != nil {
				return LaunchPlan{}, err
			}
		}
		return claudeLaunchPlan(path), nil
	}
	a, err := launchAgent(kind, home)
	if err != nil {
		return LaunchPlan{}, err
	}
	switch {
	case !a.Wired():
		if _, err := a.ConnectHow(); err != nil {
			return LaunchPlan{}, err
		}
	case a.Drift() != nil:
		if _, errs := setAgain([]*Agent{a}); len(errs) > 0 {
			return LaunchPlan{}, errs[0]
		}
	default:
		if a.Sync != nil {
			if err := a.Sync(); err != nil {
				return LaunchPlan{}, err
			}
		}
	}
	if model != "" {
		v, err := LaunchValue(kind, home, model)
		if err != nil {
			return LaunchPlan{}, err
		}
		if err := a.Pick("model", v); err != nil {
			return LaunchPlan{}, err
		}
	}
	switch kind {
	case "codex":
		return LaunchPlan{Env: []string{"CODEX_HOME=" + CodexLaunchDir()}, Dir: CodexLaunchDir()}, nil
	default:
		return LaunchPlan{Env: []string{"OPENCODE_CONFIG_DIR=" + OpenCodeLaunchDir()}, Dir: OpenCodeLaunchDir()}, nil
	}
}

// claudeLaunchPlan is what claude needs with its launch file at path: the
// file, and the gateway's address and key in the environment as well. Claude
// Code applies a --settings file's env only once it has its first-run state
// (Claude Code 2.1.348, in a home it never ran in: the first request went
// to Anthropic with magpie's key, a 401), so the same two variables, the
// file's own values, are set beside it. The file's blanks (an API key, the
// cloud switches) are set there too, for the same reason: a shell that exports
// one would otherwise send the first request past magpie. A start puts these
// after the shell's environment, and the last of a repeated name is the one
// the child gets.
func claudeLaunchPlan(path string) LaunchPlan {
	p := LaunchPlan{Args: []string{"--settings", path}, Dir: path}
	for _, k := range []string{"ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN"} {
		if v, ok := edit.GetJSON(path, "env."+k); ok && v != "" {
			p.Env = append(p.Env, k+"="+v)
		}
	}
	for _, k := range claudeLaunchBlanks() {
		p.Env = append(p.Env, k+"=")
	}
	return p
}

// LaunchFolder is where the launch settings of kind are kept, for the
// launcher to copy into a sandbox: a folder, or Claude Code's one file.
func LaunchFolder(kind string) string {
	switch kind {
	case "claude":
		return filepath.Dir(ClaudeLaunchPath())
	case "codex":
		return CodexLaunchDir()
	case "opencode":
		return OpenCodeLaunchDir()
	}
	return ""
}

// LaunchHas says the launch folder of kind has models in it: a start that
// would find none is told so before the agent is started.
func LaunchHas(kind, home string) bool {
	ms, err := LaunchModels(kind, home)
	return err == nil && slices.ContainsFunc(ms, func(m LaunchModel) bool { return m.Ref != "" })
}

// LaunchName is the name of the agent a launch kind id names, the id itself
// for one that isn't.
func LaunchName(id string) string {
	if k, ok := LaunchKindOf(id); ok {
		return k.Name
	}
	return id
}

// ClaudeLaunchEnv is the gateway's address and key as the launch file at path
// has them, KEY=value, for the environment of a claude started with it (see
// claudeLaunchPlan).
func ClaudeLaunchEnv(path string) []string { return claudeLaunchPlan(path).Env }
