package launcher

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/lazyre"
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
// never on a command line, and only after what is installed there has been
// installed), and an ixio of the same version started there: the gateway is
// inside the sandbox, as this computer's can't be reached.

const (
	// luxorHome is the home of the sandbox's user when the sandbox doesn't say
	// (guestHome): `luxor sandbox ssh` is that user, tenki, by default
	luxorHome   = "/home/tenki"
	luxorTag    = "ixio"
	luxorTmux   = "ixio"
	luxorMaxRun = "2h"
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

var releaseVersion = lazyre.New(`^\d+\.\d+\.\d+([-.][0-9A-Za-z.]+)?$`)

// guestPath is a line that is a folder of the sandbox, and nothing else.
var guestPath = lazyre.New(`^/[A-Za-z0-9._/-]+$`)

// slugBad is what a sandbox's name leaves out of a project's.
var slugBad = lazyre.New(`[^a-z0-9]+`)

// StartLuxor makes or wakes the sandbox for the agent in this folder,
// prepares it, and attaches this terminal to the agent running in it.
func StartLuxor(o LuxorOpts) error {
	cli := LuxorCLI()
	if cli == "" {
		return errors.New("the luxor CLI isn't installed: " + LuxorDocs)
	}
	if why := o.Model.RemoteRefusal(); why != "" {
		return errors.New(why)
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

	// the one provider, from a file of ours that only this user can read: made
	// first, so a provider that can't be copied leaves no sandbox behind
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

	home := guestHome(cli, name)
	work := home + "/work"
	conf := home + "/.config/ixio"
	if err := lx("sandbox", "exec", "--session", name, "-c", "mkdir -p "+sq(conf)+" && chmod 700 "+sq(conf)+" && echo luxor > "+sq(conf+"/"+insideFile)); err != nil {
		return fmt.Errorf("the sandbox doesn't answer: %w", err)
	}
	// what is installed from the network comes first, while no key is in the
	// sandbox yet
	if err := lx("sandbox", "exec", "--session", name, "--stream", "-c", install(o, repo, branch, work)); err != nil {
		return fmt.Errorf("preparing the sandbox failed (it was kept: `luxor sandbox ssh %s` to look): %w", name, err)
	}
	if err := lx("sandbox", "write", "--session", name, "--path", conf+"/providers.json", "--data-file", local); err != nil {
		return fmt.Errorf("copying %s into the sandbox failed: %w", o.Model.ProviderName, err)
	}
	if err := lx("sandbox", "exec", "--session", name, "--stream", "-c", start(o, work, conf+"/providers.json")); err != nil {
		return fmt.Errorf("starting %s in the sandbox failed (it was kept: `luxor sandbox ssh %s` to look): %w", o.Kind.Name, name, err)
	}

	fmt.Fprintf(o.Out, "ixio: attaching to %s. Detach with Ctrl-b d: the agent keeps running.\n", name)
	// if the agent has exited, fall back to a shell in the work folder
	remote := `tmux attach -t =` + luxorTmux + ` || { cd ` + sq(work) + ` 2>/dev/null; exec "$SHELL" -l; }`
	attachErr := o.Attach(cli, []string{"sandbox", "ssh", name, "--", "-t", remote})
	fmt.Fprintf(o.Out, "\nixio: left %s; it is still running on Luxor and pauses by itself after two hours.\n"+
		"  Re-attach:  run ixio and pick the same again\n"+
		"  Pause now:  luxor sandbox pause %s\n"+
		"  Remove:     luxor sandbox rm %s\n", name, name, name)
	return attachErr
}

// guestHome is the home folder of the sandbox's user, as the sandbox says it:
// luxorHome when it doesn't answer with a folder.
func guestHome(cli, name string) string {
	out, err := proc.Command(cli, "sandbox", "exec", "--session", name, "-c", `printf '%s\n' "$HOME"`).Output()
	if err != nil {
		return luxorHome
	}
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(l); guestPath.MatchString(l) {
			return strings.TrimRight(l, "/")
		}
	}
	return luxorHome
}

func branchNote(b string) string {
	if b == "" {
		return ""
	}
	return " (" + b + ")"
}

// SandboxName is a stable name for one agent on one repository, so the same
// choice finds the same sandbox: ixio-claude-nemocode-3fa2c1. The end is a
// hash of the whole repository address (of the folder, with no repository), so
// two projects whose names are alike or are cut short the same don't share
// a sandbox.
func SandboxName(agentID, repo, dir string) string {
	base := filepath.Base(dir)
	id := dir
	if abs, err := filepath.Abs(dir); err == nil {
		id = abs
	}
	if repo != "" {
		r := strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")
		id = strings.ToLower(r)
		if i := strings.LastIndexAny(r, "/:"); i >= 0 {
			r = r[i+1:]
		}
		if r != "" {
			base = r
		}
	}
	slug := strings.Trim(slugBad.ReplaceAllString(strings.ToLower(base), "-"), "-")
	if len(slug) > 32 {
		slug = strings.TrimRight(slug[:32], "-")
	}
	if slug == "" {
		slug = "work"
	}
	sum := sha256.Sum256([]byte(id))
	return "ixio-" + agentID + "-" + slug + "-" + hex.EncodeToString(sum[:])[:6]
}

// sq quotes s for a shell.
func sq(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// install is the script that prepares the sandbox: its tools, ixio of this
// version, the agent, and the repository. Every step is guarded, so running it
// again against the same sandbox (a re-attach, or after a resume) changes
// nothing: tools are installed once, and the repository is cloned once.
func install(o LuxorOpts, repo, branch, work string) string {
	k := o.Kind
	clone := "mkdir -p " + sq(work)
	if repo != "" {
		b := ""
		if branch != "" {
			b = "-b " + sq(branch) + " "
		}
		// `--` before the URL: quoting stops shell injection, but not git's
		// own option parsing (a hostile checkout's origin could be --upload-pack=…)
		clone = "[ -d " + sq(work+"/.git") + " ] || git clone " + b + "-- " + sq(repo) + " " + sq(work)
	}
	rel := releases + "/v" + o.Version
	return strings.Join([]string{
		"set -eu",
		"export DEBIAN_FRONTEND=noninteractive",
		`export PATH="$HOME/.local/bin:$PATH"`,
		`SUDO=""; if [ "$(id -u)" -ne 0 ] && command -v sudo >/dev/null 2>&1; then SUDO="sudo -n"; fi`,
		"command -v curl >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq curl ca-certificates; }",
		"command -v git >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq git; }",
		"command -v tmux >/dev/null 2>&1 || { $SUDO apt-get update -qq && $SUDO apt-get install -y -qq tmux; }",
		"command -v npm >/dev/null 2>&1 || { curl -fsSL https://deb.nodesource.com/setup_22.x | $SUDO bash - >/dev/null && $SUDO apt-get install -y -qq nodejs; }",
		// ixio, of the version that asked for this sandbox, checked against the
		// checksums the release carries before it is unpacked
		`if [ "$(ixio --version 2>/dev/null | awk '{print $2}')" != ` + sq(o.Version) + ` ]; then`,
		`  case "$(uname -m)" in x86_64|amd64) A=amd64;; *) A=arm64;; esac`,
		`  F="ixio-linux-$A.tar.gz"; T="$(mktemp -d)"`,
		`  curl -fsSL -o "$T/$F" ` + sq(rel+"/") + `"$F"`,
		`  curl -fsSL -o "$T/SHA256SUMS" ` + sq(rel+"/SHA256SUMS"),
		`  (cd "$T" && grep " $F\$" SHA256SUMS | sha256sum -c - >/dev/null) || { echo "ixio: $F doesn't match the checksum in the release" >&2; exit 1; }`,
		`  mkdir -p "$HOME/.local/bin" && tar xz -C "$HOME/.local/bin" -f "$T/$F" ixio && rm -rf "$T"`,
		"fi",
		"command -v " + k.Bin + " >/dev/null 2>&1 || $SUDO npm install -g " + npmPackage[k.ID],
		clone,
		"echo ixio-installed",
	}, "\n")
}

// start is the script that makes the key's file private to its user, and
// leaves the agent running in tmux, in the work folder; an agent that is
// running is left alone. One that ends in its first seconds fails the start
// with what it said: attached to, all there was to see was tmux's "no
// sessions" and a shell.
func start(o LuxorOpts, work, keyFile string) string {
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
	return strings.Join([]string{
		"set -eu",
		"chmod 600 " + sq(keyFile),
		`export PATH="$HOME/.local/bin:$PATH"`,
		"cd " + sq(work),
		"if ! tmux has-session -t =" + luxorTmux + " 2>/dev/null; then",
		// the tmux server inherits this shell's environment (PATH); an ended
		// agent's pane is kept while it is watched, for what is on it
		"  tmux new-session -d -s " + luxorTmux + " " + sq(launch) + ` \; set-option remain-on-exit on`,
		"  for i in 1 2 3 4 5 6 7 8 9 10 11 12; do",
		"    sleep 0.25",
		"    if [ \"$(tmux list-panes -t =" + luxorTmux + ": -F '#{pane_dead}')\" = 1 ]; then",
		// from the top of its history, with wrapped lines whole: tmux scrolls
		// the pane by a line to say that it is dead
		"      tmux capture-pane -p -J -S - -t =" + luxorTmux + ": | sed -e '/^ *$/d' -e '/^Pane is dead/d' >&2",
		"      tmux kill-session -t =" + luxorTmux,
		"      exit 1",
		"    fi",
		"  done",
		"  tmux set-option -t =" + luxorTmux + ": remain-on-exit off",
		"fi",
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
