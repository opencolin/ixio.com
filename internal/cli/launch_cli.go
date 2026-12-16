package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/launcher"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/tui"
)

// `ixio launch <agent> [--model m] [args…]` and `ixio codex run`,
// `ixio opencode run` start one agent on the gateway, each on a settings
// folder of ixio's own so the user's own settings stay as they are. Claude
// Code's is claude_launch_cli.go's `claude run`, which this reuses.

// launchBin is where the agent's command is, "" when it isn't installed.
// Tests set it.
var launchBin = func(kind agent.LaunchKind) string {
	if kind.ID == "claude" {
		return claudeFind()
	}
	a, err := agent.Find(kind.ID)
	if err != nil {
		return ""
	}
	return a.BinPath()
}

// notInstalled is the answer for an agent that isn't on this computer.
func notInstalled(kind agent.LaunchKind) error {
	if kind.ID == "claude" {
		if claudecode.DownloadOff() {
			return errors.New("Claude Code isn't installed: " + claudecode.Hint())
		}
		return errors.New("Claude Code isn't installed: install it from https://claude.com/claude-code, " + claudecode.InstallHint)
	}
	return fmt.Errorf("%s isn't installed: its command, %s, isn't on your PATH", kind.Name, kind.Bin)
}

// launchHere starts kind on this computer, on model (a LaunchModel's Value,
// "" for the one the launch folder is on), and waits for it. The agent's
// own settings are never written.
func launchHere(kind agent.LaunchKind, model string, args []string) error {
	bin := launchBin(kind)
	if bin == "" {
		return notInstalled(kind)
	}
	if self, err := os.Executable(); err == nil && sameProgram(self, bin) {
		return fmt.Errorf("the %s on your PATH is ixio itself; install %s", kind.Bin, kind.Name)
	}
	home, _ := os.UserHomeDir()
	plugin.ServePages(false)
	startUp()
	plan, err := agent.LaunchPrepare(kind.ID, home, model)
	if err != nil {
		return fmt.Errorf("writing %s's settings: %w", kind.Name, err)
	}
	if err := ensureGateway(claudeGatewayUp, os.Stderr); err != nil {
		return err
	}
	var mark agent.ClaudeModelMark
	if kind.ID == "claude" {
		mark = agent.ClaudeLaunchBefore(home)
	}
	claudeLetGo()
	runErr := claudeRunExec(bin, append(append([]string{}, plan.Args...), args...), append(os.Environ(), plan.Env...))
	if kind.ID == "claude" {
		if err := agent.ClaudeLaunchAfter(home, mark); err != nil {
			fmt.Fprintln(os.Stderr, "ixio: putting your settings.json's model back:", err)
		}
	}
	return runErr
}

const launchUsage = `ixio                           a launcher: pick an agent, a model and a sandbox, and start
ixio launch <agent> [--model <model>] [--sandbox here|docker|luxor] [args…]
                               the same without the screen; <agent> is claude, codex or opencode,
                               <model> one of ixio's (` + "`ixio models`" + `) or of a provider's whole list
ixio codex run [args…]         start Codex through ixio, here
ixio opencode run [args…]      start OpenCode through ixio, here

Each starts on settings ixio keeps for it; your own ~/.claude, ~/.codex and OpenCode
config stay as they are. Every argument after run, or after --, is the agent's.
`

// fromTerminal says ixio is run from a terminal, which the launcher needs.
func fromTerminal() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// runLauncher is `ixio` with no arguments: the launcher, then what it
// started. The settings pages (s) open the old screen, and the launcher is
// back when they are closed, as it is, on the same picks, after a sandbox was
// set up.
func runLauncher() error {
	var at launcher.Choice
	for {
		res, err := tui.RunLauncher(at)
		if err != nil {
			return err
		}
		switch {
		case res.Settings:
			gateway.Serves = "tui"
			if err := runTUI(); err != nil {
				return err
			}
			// g on the Agents page started Claude Code, and it has ended
			if tui.LaunchRequested() {
				return nil
			}
		case res.SetUp:
			at = res.Choice
			if err := setUpLuxor(os.Stdin, os.Stderr); err != nil {
				// said here, as the launcher's screen would cover it
				fmt.Fprintf(os.Stderr, "\nixio: %v\nPress Enter to go back. ", err)
				fmt.Scanln()
			}
		case res.Start:
			return runChoice(res.Choice)
		default:
			return nil
		}
	}
}

// runChoice starts what the launcher was given: the model made one the agent
// can be started on (added to what ixio serves, when it was one of a
// provider's whole list), the choice remembered, and the agent started where
// the choice says.
func runChoice(c launcher.Choice) error {
	kind, ok := agent.LaunchKindOf(c.Agent)
	if !ok {
		return fmt.Errorf("%q isn't an agent ixio starts (claude, codex, opencode)", c.Agent)
	}
	if c.Sandbox == "" {
		c.Sandbox = "here"
	}
	if sb, ok := launcher.SandboxOf(c.Sandbox); ok && !sb.Ready && sb.Setup != "" && fromTerminal() {
		if err := setUpLuxor(os.Stdin, os.Stderr); err != nil {
			return err
		}
	}
	if err := c.Validate(); err != nil {
		return err
	}
	var row launcher.ModelRow
	if c.Model == "" {
		// the model the agent was last started on, else the first there is
		rows, err := launcher.Models(c.Agent)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return errors.New("no model yet: add a provider first, `ixio provider add aisa <key>`, or press a in `ixio`")
		}
		c.Model = rows[0].Ref
		for _, r := range rows {
			if r.Now {
				c.Model = r.Ref
				break
			}
		}
	}
	{
		row0, serve, err := launcher.Find(c.Agent, c.Model)
		if err != nil {
			return err
		}
		// refused before anything is changed: a model of a provider's whole
		// list is added to what ixio serves only for a start that goes on
		if sb, _ := launcher.SandboxOf(c.Sandbox); sb.Remote {
			if why := row0.RemoteRefusal(); why != "" {
				return errors.New(why)
			}
		}
		row = row0
		if serve {
			if row, err = launcher.Serve(c.Agent, row0); err != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "ixio: added %s to %s's models\n", row.Label, row.ProviderName)
		}
		c.Model = row.Ref
	}
	if err := launcher.Remember(c, time.Now()); err != nil {
		fmt.Fprintln(os.Stderr, "ixio: not remembering this choice:", err)
	}
	switch c.Sandbox {
	case "docker":
		return launchDocker(kind, c)
	case "luxor":
		return launchLuxor(kind, c, row)
	}
	return launchHere(kind, c.Model, c.Args)
}

// launchDocker starts kind in a container (launcher/docker.go), with this
// terminal attached.
func launchDocker(kind agent.LaunchKind, c launcher.Choice) error {
	home, _ := os.UserHomeDir()
	plugin.ServePages(false)
	startUp()
	plan, err := agent.LaunchPrepare(kind.ID, home, c.Model)
	if err != nil {
		return fmt.Errorf("writing %s's settings: %w", kind.Name, err)
	}
	if err := ensureGateway(claudeGatewayUp, os.Stderr); err != nil {
		return err
	}
	dp, err := launcher.PrepareDocker(kind, plan, c, gateway.URL(), os.Stderr)
	if err != nil {
		return err
	}
	defer dp.Cleanup()
	claudeLetGo()
	return claudeRunExec(dp.Bin, dp.Args, append(os.Environ(), dp.Env...))
}

// launchLuxor starts kind in a Luxor sandbox (launcher/luxor.go).
func launchLuxor(kind agent.LaunchKind, c launcher.Choice, row launcher.ModelRow) error {
	plugin.ServePages(false)
	startUp()
	claudeLetGo()
	return launcher.StartLuxor(launcher.LuxorOpts{
		Kind: kind, Choice: c, Model: row, Version: version, Out: os.Stderr,
		Attach: func(bin string, args []string) error { return claudeRunExec(bin, args, os.Environ()) },
	})
}

// launchCmd is `ixio launch …`, `ixio codex run …` and `ixio opencode run …`;
// ok false for another form.
func launchCmd(args []string) (ok bool, err error) {
	if len(args) == 0 {
		return false, nil
	}
	if (args[0] == "codex" || args[0] == "opencode") && len(args) > 1 && args[1] == "run" {
		kind, _ := agent.LaunchKindOf(args[0])
		return true, launchHere(kind, "", args[2:])
	}
	if args[0] != "launch" {
		return false, nil
	}
	rest := args[1:]
	if len(rest) == 0 {
		if !fromTerminal() {
			fmt.Print(launchUsage)
			return true, nil
		}
		return true, runLauncher()
	}
	if rest[0] == "-h" || rest[0] == "--help" || rest[0] == "help" {
		fmt.Print(launchUsage)
		return true, nil
	}
	kind, found := agent.LaunchKindOf(rest[0])
	if !found {
		return true, fmt.Errorf("ixio launch: %q isn't an agent ixio starts (claude, codex, opencode)", rest[0])
	}
	c := launcher.Choice{Agent: kind.ID, Sandbox: "here"}
	rest = rest[1:]
flags:
	for len(rest) > 0 {
		name, val, has := strings.Cut(rest[0], "=")
		switch name {
		case "--model", "--sandbox":
			if !has {
				if len(rest) < 2 {
					return true, fmt.Errorf("ixio launch: %s needs a value", name)
				}
				val, rest = rest[1], rest[1:]
			}
			if name == "--model" {
				c.Model = val
			} else {
				c.Sandbox = val
			}
			rest = rest[1:]
		case "--":
			rest = rest[1:]
			break flags
		default:
			if strings.HasPrefix(name, "-") {
				// a misspelled option would otherwise go to the agent, with
				// everything after it
				return true, fmt.Errorf("ixio launch: unknown option %s (options for %s itself go after --)", name, kind.Name)
			}
			break flags
		}
	}
	c.Args = rest
	return true, runChoice(c)
}
