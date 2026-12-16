package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/lazyre"
)

// Every pattern the package keeps compiles.
func TestAllCompile(t *testing.T) {
	if n := lazyre.MustAll(); n == 0 {
		t.Fatal("no patterns were made")
	}
}

// A sandbox is found again by its name, and only by the project it is for.
func TestSandboxNameKeepsProjectsApart(t *testing.T) {
	if a, b := SandboxName("claude", "", "/work/one/api"), SandboxName("claude", "", "/work/two/api"); a == b {
		t.Errorf("two folders both called api share the sandbox %s", a)
	}
	// one repository is one sandbox, from any folder and however it is spelled
	if a, b := SandboxName("claude", "https://github.com/o/r.git", "/x/r"), SandboxName("claude", "https://github.com/O/R/", "/y/other"); a != b {
		t.Errorf("one repository, two sandboxes: %s and %s", a, b)
	}
	long := strings.Repeat("a", 60)
	a := SandboxName("opencode", "https://github.com/o/"+long+"1", "/x")
	b := SandboxName("opencode", "https://github.com/o/"+long+"2", "/x")
	if a == b {
		t.Errorf("two repositories with one long start share the sandbox %s", a)
	}
	if len(a) > 63 {
		t.Errorf("%s is %d long: a sandbox name has room for 63", a, len(a))
	}
}

// The container is never given the whole computer, a system folder or the
// folders where keys are kept.
func TestShareableDir(t *testing.T) {
	home, _ := os.UserHomeDir()
	mk := func(parts ...string) string {
		d := filepath.Join(append([]string{home}, parts...)...)
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, d := range []string{"/", "/etc", "/usr", "/home", "/Users", home, mk(".ssh"), mk(".aws", "profiles"), mk(".config", "ixio")} {
		if got, err := shareableDir(d); err == nil {
			t.Errorf("%s is given to the container (as %s)", d, got)
		}
	}
	proj := mk("work", "project")
	if got, err := shareableDir(proj); err != nil {
		t.Errorf("a project folder is refused: %v", err)
	} else if real, _ := filepath.EvalSymlinks(proj); got != real {
		t.Errorf("the project folder is given as %s, not %s", got, real)
	}
}

// Only the gateway's whole address is changed in the settings the container
// reads: not another service's that ends or starts alike.
func TestGatewayRewriter(t *testing.T) {
	in := `{"a":"http://127.0.0.1:3435/v1","b":"localhost:3435","c":"http://localhost:34350/x","d":"http://mylocalhost:3435","e":"http://127.0.0.1:3436"}`
	want := `{"a":"http://host.docker.internal:3435/v1","b":"host.docker.internal:3435","c":"http://localhost:34350/x","d":"http://mylocalhost:3435","e":"http://127.0.0.1:3436"}`
	if got := string(gatewayRewriter("http://127.0.0.1:3435", "host.docker.internal:3435")([]byte(in))); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// What is installed from the network is installed before the key is in the
// sandbox, and ixio is checked against the release's checksums.
func TestLuxorScripts(t *testing.T) {
	kind, _ := agent.LaunchKindOf("claude")
	o := LuxorOpts{Kind: kind, Version: "0.1.0-ixio.3", Model: ModelRow{Ref: "openrouter/x"}}
	in := install(o, "https://github.com/o/r.git", "main", "/home/tenki/work")
	if strings.Contains(in, "providers.json") {
		t.Error("the install script knows the key's file")
	}
	for _, want := range []string{"sha256sum -c", "SHA256SUMS", "git clone -b 'main' -- 'https://github.com/o/r.git'", "set -eu"} {
		if !strings.Contains(in, want) {
			t.Errorf("the install script has no %q:\n%s", want, in)
		}
	}
	st := start(o, "/home/tenki/work", "/home/tenki/.config/ixio/providers.json")
	for _, want := range []string{"chmod 600 '/home/tenki/.config/ixio/providers.json'", "tmux new-session -d -s ixio", sq("ixio launch claude --sandbox here --model " + sq("openrouter/x")), "cd '/home/tenki/work'"} {
		if !strings.Contains(st, want) {
			t.Errorf("the start script has no %q:\n%s", want, st)
		}
	}
}

// A sign-in and a routing group stay with this computer's gateway.
func TestRemoteRefusal(t *testing.T) {
	if why := (ModelRow{Label: "m"}).RemoteRefusal(); why != "" {
		t.Errorf("a plain model is refused: %s", why)
	}
	for name, m := range map[string]ModelRow{"a sign-in": {Label: "m", Account: true}, "a group": {Label: "m", Group: true}} {
		if (m).RemoteRefusal() == "" {
			t.Errorf("%s isn't refused in a sandbox on another computer", name)
		}
	}
}
