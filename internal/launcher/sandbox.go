package launcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	for _, id := range sandboxIDs {
		sb, _ := SandboxOf(id)
		out = append(out, sb)
	}
	return out
}

var sandboxIDs = []string{"here", "docker", "luxor", "e2b", "daytona"}

// SandboxOf is the sandbox id names, asked whether it is ready now.
func SandboxOf(id string) (Sandbox, bool) {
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
		return Sandbox{ID: "luxor", Name: "Luxor", Ready: ok, Needs: needs, Remote: true,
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
	for _, name := range []string{"luxor", "tenki"} {
		if p, err := proc.LookPath(name); err == nil {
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

func probeLuxor() (bool, string) {
	cli, in := LuxorCLI(), luxorSignedIn()
	switch {
	case cli == "" && !in:
		return false, "install the luxor CLI, then run `luxor login`"
	case cli == "":
		return false, "install the luxor CLI (" + LuxorDocs + ")"
	case !in:
		return false, "run `luxor login`"
	}
	return true, ""
}
