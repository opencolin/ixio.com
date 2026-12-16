package agent

import (
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// opencode-magpie: OpenCode started through magpie with OPENCODE_CONFIG_DIR at
// a folder of magpie's own (<config>/opencode-launch). OpenCode reads that
// folder after the user's own config, so what magpie writes there (its
// provider, its model) wins for that start, and ~/.config/opencode is never
// written. See claude_launch.go and codex_launch.go.

// OpenCodeLaunchID is the launch folder's agent id: its stash keys go under it.
const OpenCodeLaunchID = "opencode#launch"

// openCodeLaunchDir is OpenCode's config folder for a launched start; a var
// so tests can put it in their own folder.
var openCodeLaunchDir = func() string { return filepath.Join(appdir.Config(), "opencode-launch") }

// OpenCodeLaunchDir is the folder `opencode` is started with as
// OPENCODE_CONFIG_DIR.
func OpenCodeLaunchDir() string { return openCodeLaunchDir() }

// opencodeLaunch is the launch folder as an agent: OpenCode at this home, its
// config the launch folder's.
func opencodeLaunch(home string) *Agent {
	dir := openCodeLaunchDir()
	a := openCodeLike(place{home: home, id: OpenCodeLaunchID}, "opencode", "OpenCode", "opencode", "opencode",
		dir, filepath.Join(dir, "auth.json"), []string{"opencode"})
	a.ID = OpenCodeLaunchID
	a.Name = "opencode-magpie"
	a.Aliases = nil
	return a
}
