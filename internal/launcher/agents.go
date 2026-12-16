package launcher

import (
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudecode"
)

// AgentRow is an agent installed on this computer, for the Agent step.
type AgentRow struct {
	ID   string // claude, codex, opencode
	Name string
	Bin  string // its command
	// Last is when it was last started from the launcher, zero when never
	Last time.Time
}

// FindBin is where an agent's command is, "" when it isn't installed; tests
// set it.
var FindBin = func(k agent.LaunchKind) string {
	if k.ID == "claude" {
		return claudecode.Find()
	}
	a, err := agent.Find(k.ID)
	if err != nil {
		return ""
	}
	return a.BinPath()
}

// Agents are the agents installed here, the one started last first.
func Agents(s State) []AgentRow {
	var ids []string
	for _, k := range agent.LaunchKinds {
		ids = append(ids, k.ID)
	}
	var out []AgentRow
	for _, id := range s.order(ids) {
		k, _ := agent.LaunchKindOf(id)
		bin := FindBin(k)
		if bin == "" {
			continue
		}
		r := AgentRow{ID: k.ID, Name: k.Name, Bin: bin}
		if t := s.Used[k.ID]; t > 0 {
			r.Last = time.Unix(t, 0)
		}
		out = append(out, r)
	}
	return out
}

// InstallHints says how to get each agent, for a computer that has none.
func InstallHints() []string {
	return []string{
		"Claude Code: https://claude.com/claude-code",
		"Codex: npm install -g @openai/codex",
		"OpenCode: https://opencode.ai",
	}
}
