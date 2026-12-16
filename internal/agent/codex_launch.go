package agent

import (
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// codex-magpie: Codex started through magpie on a folder of its own, while a
// plain `codex` stays on the user's own ~/.codex. It is claude-magpie
// (claude_launch.go) for Codex, which has no --settings flag but reads
// $CODEX_HOME: magpie keeps <config>/codex-launch, wires it as it would wire
// Codex's own folder (its gateway, key, models), and the launcher starts
// codex with CODEX_HOME there. ~/.codex, the user's sign-in and their
// sessions are never written.

// CodexLaunchID is the launch folder's agent id: its stash keys go under it.
const CodexLaunchID = "codex#launch"

// codexLaunchDir is Codex's home for a launched start; a var so tests can put
// it in their own folder.
var codexLaunchDir = func() string { return filepath.Join(appdir.Config(), "codex-launch") }

// CodexLaunchDir is the folder `codex` is started with as CODEX_HOME.
func CodexLaunchDir() string { return codexLaunchDir() }

// codexLaunch is the launch folder as an agent: Codex at this home, its
// config the launch folder's. It is listed nowhere, so the Agents page sees
// only the user's own Codex.
func codexLaunch(home string) *Agent {
	a := codexIn(place{home: home, id: CodexLaunchID, dir: codexLaunchDir()})
	a.ID = CodexLaunchID
	a.Name = "codex-magpie"
	a.Aliases = nil
	return a
}
