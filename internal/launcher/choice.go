package launcher

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/agent"
)

// Choice is what the launcher starts: the three picks, and what the start
// needs besides them.
type Choice struct {
	Agent   string // claude, codex, opencode
	Model   string // a catalog model ("openrouter/google/gemini-4-neon"); "" for the one the agent was last on
	Sandbox string // here, docker, luxor
	Dir     string // the folder the agent works in; "" is the working directory
	Args    []string
}

// AgentName is the name of the agent a choice starts.
func (c Choice) AgentName() string {
	if k, ok := agent.LaunchKindOf(c.Agent); ok {
		return k.Name
	}
	return c.Agent
}

// Describe says in words what a start of c does, for the line the screen
// keeps under its choices: "Claude Code on Kimi K2.6, on this computer".
// model is the name the model is shown by.
func (c Choice) Describe(model string) string {
	var b strings.Builder
	b.WriteString(c.AgentName())
	if model != "" {
		b.WriteString(" on " + model)
	}
	b.WriteString(", ")
	b.WriteString(SandboxPhrase(c.Sandbox))
	return b.String()
}

// SandboxPhrase is where a start runs, as a phrase: "on this computer",
// "in Docker".
func SandboxPhrase(id string) string {
	switch id {
	case "", "here":
		if Inside() != "" {
			return "in this sandbox"
		}
		return "on this computer"
	case "docker":
		return "in Docker"
	case "luxor":
		return "in a Luxor sandbox"
	case "e2b":
		return "in an E2B sandbox"
	case "daytona":
		return "in a Daytona sandbox"
	}
	return "in " + id
}

// Validate is why c can't be started, "" when it can: its agent isn't one
// ixio starts, its sandbox isn't one, or isn't ready.
func (c Choice) Validate() error {
	if _, ok := agent.LaunchKindOf(c.Agent); !ok {
		return fmt.Errorf("%q isn't an agent ixio starts (claude, codex, opencode)", c.Agent)
	}
	sb, ok := SandboxOf(c.Sandbox)
	if !ok {
		return fmt.Errorf("%q isn't a sandbox ixio starts in (here, docker, luxor)", c.Sandbox)
	}
	if !sb.Ready {
		return fmt.Errorf("%s isn't ready: %s", sb.Name, sb.Needs)
	}
	return nil
}
