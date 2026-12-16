package launcher

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// The Luxor sandbox is Token Relay's (tokenrelay's packages/cli/src/lib/
// sandbox/luxor-session.ts) done through the luxor CLI, which creates the
// sandbox, writes a file into it, runs a command in it and gives this
// terminal an ssh to it. The sandbox is made once and kept: ixio and the
// agent are installed in it, the agent runs in tmux, and the terminal is
// handed to `luxor sandbox ssh` attached to that tmux session. Running ixio
// and picking the same again re-attaches, waking the sandbox first if Luxor
// paused it. What the agent runs on is the one provider picked, copied into
// the sandbox as its providers.json (written from a file of this computer's,
// never on a command line), and an ixio of the same version started there:
// the gateway is inside the sandbox, as this computer's can't be reached.

const (
	luxorHome    = "/home/tenki"
	luxorWorkDir = luxorHome + "/work"
	luxorTag     = "ixio"
	luxorTmux    = "ixio"
	luxorMaxRun  = "2h"
	// releases is where a sandbox gets ixio from
	releases = "https://github.com/opencolin/magpie/releases/download"
)

// LuxorOpts is what a start in Luxor needs besides the choice.
type LuxorOpts struct {
	Kind    agent.LaunchKind
	Choice  Choice
	Model   ModelRow
	Version string // this ixio's, which the sandbox installs
	Out     io.Writer
	// Attach gives this terminal to the luxor command and waits for it
	Attach func(bin string, args []string) error
}

var releaseVersion = regexp.MustCompile(`^\d+\.\d+\.\d+([-.][0-9A-Za-z.]+)?$`)

// StartLuxor makes or wakes the sandbox for the agent in this folder,
// prepares it, and attaches this terminal to the agent running in it.
func StartLuxor(o LuxorOpts) error {
	cli := LuxorCLI()
	if cli == "" {
		return errors.New("the luxor CLI isn't installed: " + LuxorDocs)
	}
	if o.Model.Account {
		return fmt.Errorf("%s is on a sign-in, which stays on this computer", o.Model.Label)
	}
	if !releaseVersion.MatchString(o.Version) {
		return fmt.Errorf("this ixio (%s) is not a release, so a sandbox has none to install: start in a sandbox from a released ixio", o.Version)
	}
	dir := o.Choice.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	repo, branch := gitOrigin(dir)
	if repo != "" && branch != "" && !remoteHasBranch(dir, branch) {
		fmt.Fprintf(o.Out, "ixio: branch %s is not on origin, so the sandbox clones the repository's default branch: push it first to work on it there\n", branch)
		branch = ""
	}
	if repo == "" {
		fmt.Fprintln(o.Out, "ixio: this folder has no git origin, so the sandbox starts with an empty work folder (it clones your pushed state)")
	} else {
		fmt.Fprintf(o.Out, "ixio: the sandbox clones %s%s; local uncommitted changes are NOT included\n", repo, branchNote(branch))
	}

	name := SandboxName(o.Kind.ID, repo, dir)
	lx := func(args ...string) error {
		cmd := proc.Command(cli, args...)
		cmd.Stdout, cmd.Stderr = o.Out, o.Out
		return cmd.Run()
	}
	exists := proc.Command(cli, "sandbox", "get", "--session", name).Run() == nil
	if exists {
		fmt.Fprintf(o.Out, "ixio: Luxor sandbox %s exists: waking it if it is paused…\n", name)
		// a running sandbox has nothing to resume: its answer is not an error
		_ = lx("sandbox", "resume", "--session", name, "--wait")
	} else {
		fmt.Fprintf(o.Out, "ixio: creating Luxor sandbox %s…\n", name)
		if err := lx("sandbox", "create", "--name", name, "--tags", luxorTag, "--max-duration", luxorMaxRun); err != nil {
			return fmt.Errorf("creating the sandbox failed: %w", err)
		}
	}

	// the one provider, from a file of ours that only this user can read
	body, err := provider.ExportFor(o.Model.ProviderID)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "ixio-luxor-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	local := filepath.Join(tmp, "providers.json")
	if err := os.WriteFile(local, body, 0o600); err != nil {
		return err
	}
	if err := lx("sandbox", "exec", "--session", name, "-c", "mkdir -p ~/.config/ixio && chmod 700 ~/.config/ixio"); err != nil {
		return fmt.Errorf("the sandbox doesn't answer: %w", err)
	}
	if err := lx("sandbox", "write", "--session", name, "--path", luxorHome+"/.config/ixio/providers.json", "--data-file", local); err != nil {
		return fmt.Errorf("copying %s into the sandbox failed: %w", o.Model.ProviderName, err)
	}
	if err := lx("sandbox", "exec", "--session", name, "--stream", "-c", "chmod 600 ~/.config/ixio/providers.json && "+bootstrap(o, repo, branch)); err != nil {
		return fmt.Errorf("preparing the sandbox failed (it was kept: `luxor sandbox ssh %s` to look): %w", name, err)
	}

	fmt.Fprintf(o.Out, "ixio: attaching to %s. Detach with Ctrl-b d: the agent keeps running.\n", name)
	// if the agent has exited, fall back to a shell in the work folder
	remote := `tmux attach -t =` + luxorTmux + ` || { cd ` + luxorWorkDir + ` 2>/dev/null; exec "$SHELL" -l; }`
	attachErr := o.Attach(cli, []string{"sandbox", "ssh", name, "--", "-t", remote})
	fmt.Fprintf(o.Out, "\nixio: left %s; it is still running on Luxor and pauses by itself after two hours.\n"+
		"  Re-attach:  run ixio and pick the same again\n"+
		"  Pause now:  luxor sandbox pause %s\n"+
		"  Remove:     luxor sandbox rm %s\n", name, name, name)
	return attachErr
}

func branchNote(b string) string {
	if b == "" {
		return ""
	}
	return " (" + b + ")"
}

// SandboxName is a stable name for one agent on one repository, so the same
// choice finds the same sandbox: ixio-claude-nemocode.
func SandboxName(agentID, repo, dir string) string {
	base := filepath.Base(dir)
	if repo != "" {
		r := strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")
		if i := strings.LastIndexAny(r, "/:"); i >= 0 {
			r = r[i+1:]
		}
		if r != "" {
			base = r
		}
	}
	slug := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(base), "-"), "-")
	if len(slug) > 40 {
		slug = slug[:40]
	}
	if slug == "" {
		slug = "work"
	}
	return "ixio-" + agentID + "-" + slug
}

// sq quotes s for a shell.
func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// bootstrap is the script that prepares the sandbox and leaves the agent
// running in tmux. Every step is guarded, so running it again against the
// same sandbox (a re-attach, or after a resume) changes nothing: tools are
// installed once, the repository is cloned once, and an agent that is
// running is left alone.
func bootstrap(o LuxorOpts, repo, branch string) string {
	k := o.Kind
	launch := "ixio launch " + k.ID + " --sandbox here"
	if o.Model.Ref != "" {
		launch += " --model " + sq(o.Model.Ref)
	}
	if len(o.Choice.Args) > 0 {
		launch += " --"
		for _, a := range o.Choice.Args {
			launch += " " + sq(a)
		}
	}
	clone := "mkdir -p " + luxorWorkDir
	if repo != "" {
		b := ""
		if branch != "" {
			b = "-b " + sq(branch) + " "
		}
		// `--` before the URL: quoting stops shell injection, but not git's
		// own option parsing (a hostile checkout's origin could be --upload-pack=…)
		clone = "[ -d " + luxorWorkDir + "/.git ] || git clone " + b + "-- " + sq(repo) + " " + luxorWorkDir
	}
	return strings.Join([]string{
		"set -eu",
		"export DEBIAN_FRONTEND=noninteractive",
		`export PATH="$HOME/.local/bin:$PATH"`,
		`SUDO=""; if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then SUDO="sudo -n"; fi`,
		"command -v curl >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq curl ca-certificates; }",
		"command -v git >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq git; }",
		"command -v tmux >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq tmux; }",
		"command -v npm >/dev/null 2>&1 || { curl -fsSL https://deb.nodesource.com/setup_22.x | $SUDO bash - >/dev/null && $SUDO apt-get install -y -qq nodejs; }",
		// ixio, of the version that asked for this sandbox
		`if [ "$(ixio --version 2>/dev/null | awk '{print $2}')" != ` + sq(o.Version) + ` ]; then`,
		`  case "$(uname -m)" in x86_64|amd64) A=amd64;; *) A=arm64;; esac`,
		`  mkdir -p "$HOME/.local/bin"`,
		`  curl -fsSL ` + sq(releases+"/v"+o.Version+"/ixio-linux-") + `"$A".tar.gz | tar xz -C "$HOME/.local/bin" ixio`,
		"fi",
		"command -v " + k.Bin + " >/dev/null 2>&1 || $SUDO npm install -g " + npmPackage[k.ID],
		clone,
		"cd " + luxorWorkDir,
		// the tmux server inherits this shell's environment (PATH)
		"tmux has-session -t =" + luxorTmux + " 2>/dev/null || tmux new-session -d -s " + luxorTmux + " " + sq(launch),
		"echo ixio-session-ready",
	}, "\n")
}

// gitOrigin is the origin URL and the current branch of the repository dir
// is in, "" for each when there is none.
func gitOrigin(dir string) (repo, branch string) {
	out, err := proc.Command("git", "-C", dir, "remote", "get-url", "origin").Output()
	if err != nil {
		return "", ""
	}
	repo = strings.TrimSpace(string(out))
	if b, err := proc.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output(); err == nil {
		branch = strings.TrimSpace(string(b))
	}
	if branch == "HEAD" {
		branch = ""
	}
	return repo, branch
}

// remoteHasBranch says whether branch is on origin: the sandbox clones from
// the remote, so a branch never pushed can't be cloned. It answers true when
// it can't tell (offline, a password asked), leaving the clone to say.
func remoteHasBranch(dir, branch string) bool {
	cmd := proc.Command("git", "-C", dir, "ls-remote", "--exit-code", "--heads", "origin", branch)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	err := cmd.Run()
	var ee interface{ ExitCode() int }
	if errors.As(err, &ee) && ee.ExitCode() == 2 {
		return false
	}
	return true
}
