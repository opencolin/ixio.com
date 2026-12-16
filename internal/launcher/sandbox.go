package launcher

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// Sandbox is a place the Sandbox step starts an agent in.
type Sandbox struct {
	ID   string // here, docker, luxor, e2b, daytona
	Name string
	// Ready: it can start an agent now; when not, Needs says what it needs,
	// in one plain line
	Ready bool
	Needs string
	// Setup: what ixio does about Needs itself when the user says so, "" when
	// it is the user's to do
	Setup string
	// Note says what starting there does
	Note string
	// Remote: it is another computer, where only a provider with a key can
	// be reached: a Claude or ChatGPT sign-in stays on this one
	Remote bool
}

// The probes ask the machine whether a sandbox is ready; tests set them.
var (
	dockerProbe = probeDocker
	luxorProbe  = probeLuxor
)

// Sandboxes are the places an agent starts in, This computer first. One that
// isn't ready stays in the list, with what it needs.
func Sandboxes() []Sandbox {
	var out []Sandbox
	for _, id := range SandboxIDs() {
		sb, _ := SandboxOf(id)
		out = append(out, sb)
	}
	return out
}

// SandboxIDs are the places the Sandbox step lists: in a sandbox, that one.
func SandboxIDs() []string {
	if Inside() != "" {
		return []string{"here"}
	}
	return []string{"here", "docker", "luxor", "e2b", "daytona"}
}

// insideFile is in the settings folder of a sandbox ixio made, and names its
// kind: StartLuxor writes it.
const insideFile = "sandbox"

// Inside is the kind of sandbox this ixio runs in ("luxor"), "" on the user's
// own computer. The launcher opened in a sandbox's shell listed Luxor there
// too, and asked for the luxor CLI to be installed in it.
func Inside() string {
	b, err := os.ReadFile(filepath.Join(appdir.Config(), insideFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// SandboxOf is the sandbox id names, asked whether it is ready now.
func SandboxOf(id string) (Sandbox, bool) {
	sb, ok := sandboxOf(id)
	if !ok || Inside() == "" {
		return sb, ok
	}
	if sb.ID == "here" {
		sb.Name, sb.Note = "This sandbox", "Runs here, in the sandbox you are in."
		return sb, true
	}
	sb.Ready, sb.Setup, sb.Needs = false, "", "this is a sandbox already, start the agent here"
	return sb, true
}

func sandboxOf(id string) (Sandbox, bool) {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "", "here", "local", "computer", "this", "this-computer":
		return Sandbox{ID: "here", Name: "This computer", Ready: true,
			Note: "Runs here, in this folder, with your own files and tools."}, true
	case "docker":
		ok, needs := dockerProbe()
		return Sandbox{ID: "docker", Name: "Docker", Ready: ok, Needs: needs,
			Note: "Runs in a container. Only this folder's files are shared with it; it can still reach services on this computer's network."}, true
	case "luxor":
		ok, needs := luxorProbe()
		return Sandbox{ID: "luxor", Name: "Luxor", Ready: ok, Needs: needs, Setup: luxorSetup(), Remote: true,
			Note: "Runs in a Luxor cloud sandbox with your repository's pushed state; it keeps running when you leave."}, true
	case "e2b":
		return Sandbox{ID: "e2b", Name: "E2B", Needs: "not available yet", Remote: true,
			Note: "A cloud sandbox. ixio can't give an agent a terminal there yet."}, true
	case "daytona":
		return Sandbox{ID: "daytona", Name: "Daytona", Needs: "not available yet", Remote: true,
			Note: "A cloud sandbox. ixio can't give an agent a terminal there yet."}, true
	}
	return Sandbox{}, false
}

func probeDocker() (bool, string) {
	bin, err := proc.LookPath("docker")
	if err != nil {
		return false, "install Docker, then start it"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := proc.CommandContext(ctx, bin, "info", "--format", "{{.ServerVersion}}").Output()
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return false, "start Docker"
	}
	return true, ""
}

// LuxorDocs is where Luxor's CLI is explained.
const LuxorDocs = "https://luxor.ai/docs/sandbox/cli"

// LuxorCLI is the luxor command (or the older tenki), "" when neither is
// installed.
func LuxorCLI() string {
	names := []string{"luxor", "tenki"}
	for _, name := range names {
		if p, err := proc.LookPath(name); err == nil {
			return p
		}
	}
	// where Luxor's installer puts it, which isn't on every PATH
	dir := cmp.Or(os.Getenv("LUXOR_INSTALL_DIR"), os.Getenv("TENKI_INSTALL_DIR"))
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".local", "bin")
	}
	for _, name := range names {
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// luxorLogin is the line `luxor login` saves its token in.
var luxorLogin = lazyre.New(`(?m)^auth_token:\s*["']?([^"'\s#]+)["']?\s*$`)

// luxorSignedIn says there is a Luxor credential: in the environment, as the
// Luxor SDK reads it, or the login `luxor login` saved.
func luxorSignedIn() bool {
	for _, k := range []string{"LUXOR_AUTH_TOKEN", "LUXOR_API_KEY", "TENKI_AUTH_TOKEN", "TENKI_API_KEY"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join(home, ".config", "luxor", "config.yaml"))
	return err == nil && luxorLogin.Match(b)
}

// LuxorMissing is what this computer is without for a start in Luxor: its
// command, and a sign-in.
func LuxorMissing() (tool, signIn bool) { return LuxorCLI() == "", !luxorSignedIn() }

func probeLuxor() (bool, string) {
	switch tool, signIn := LuxorMissing(); {
	case tool && signIn:
		return false, "install the luxor CLI, then run `luxor login`"
	case tool:
		return false, "install the luxor CLI (" + LuxorDocs + ")"
	case signIn:
		return false, "run `luxor login`"
	}
	return true, ""
}

// luxorSetup is what setting Luxor up does here. Its installer is a shell
// script, so on Windows it is the user's to do.
func luxorSetup() string {
	if runtime.GOOS == "windows" {
		return ""
	}
	switch tool, signIn := LuxorMissing(); {
	case tool && signIn:
		return "installs its command-line tool and signs you in"
	case tool:
		return "installs its command-line tool"
	case signIn:
		return "signs you in"
	}
	return ""
}
