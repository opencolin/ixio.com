package launcher

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
)

// In a new sandbox a provider's key is there and its model list isn't: a start
// on one of its models asks it for the list, where it ended with "isn't a
// model ixio serves".
func TestFindAsksAProviderNeverListed(t *testing.T) {
	code := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{{"id": "deepseek-v4.1-flash"}, {"id": "glm-5.4"}}})
	}))
	defer srv.Close()
	for _, id := range []string{"fresh", "refuses"} {
		if err := provider.Save(provider.Provider{ID: id, Name: id, Key: "k", Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		defer provider.Delete(id)
	}
	row, _, err := Find("claude", "fresh/glm-5.4")
	if err != nil || row.Ref != "fresh/glm-5.4" {
		t.Errorf("a model of a provider never asked: %+v, %v", row, err)
	}
	if _, _, err := Find("claude", "fresh/no-such-model"); err == nil || !strings.Contains(err.Error(), "isn't a model ixio serves") {
		t.Errorf("a model the list doesn't have: %v", err)
	}
	// a vendor that doesn't answer is what is said, not that there is no such
	// model
	code = http.StatusUnauthorized
	if _, _, err := Find("claude", "refuses/glm-5.4"); err == nil || !strings.Contains(err.Error(), "asking refuses for its models") {
		t.Errorf("a provider that refuses: %v", err)
	}
}

// The start script waits for the agent's first seconds: one that ended fails
// the start with what it said, one that runs is attached to, and one left
// running by an earlier start isn't started again.
func TestLuxorStartSaysWhyAnAgentEnded(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script runs in the sandbox's sh")
	}
	kind, _ := agent.LaunchKindOf("claude")
	run := func(t *testing.T, hasSession, dead string) (out, log string, err error) {
		home := t.TempDir()
		bin := filepath.Join(home, ".local", "bin")
		work := filepath.Join(home, "work")
		for _, d := range []string{bin, work} {
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		key := filepath.Join(home, "providers.json")
		write := func(path, body string) {
			if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		write(key, "{}")
		write(filepath.Join(bin, "sleep"), "#!/bin/sh\n")
		write(filepath.Join(bin, "tmux"), `#!/bin/sh
echo "$*" >> "$HOME/tmux.log"
case "$1" in
has-session) exit `+hasSession+` ;;
list-panes) echo `+dead+` ;;
capture-pane) printf "magpie: aisa/x isn't a model ixio serves\\n\\nPane is dead (status 1)\\n" ;;
esac
`)
		cmd := proc.Command("sh", "-c", start(LuxorOpts{Kind: kind, Model: ModelRow{Ref: "aisa/x"}}, work, key))
		cmd.Env = append(os.Environ(), "HOME="+home)
		var b bytes.Buffer
		cmd.Stdout, cmd.Stderr = &b, &b
		err = cmd.Run()
		l, _ := os.ReadFile(filepath.Join(home, "tmux.log"))
		return b.String(), string(l), err
	}
	t.Run("ended", func(t *testing.T) {
		out, log, err := run(t, "1", "1")
		if err == nil || strings.Contains(out, "ixio-session-ready") {
			t.Errorf("an agent that ended is a start that went well: %v\n%s", err, out)
		}
		if !strings.Contains(out, "aisa/x isn't a model ixio serves") || strings.Contains(out, "Pane is dead") {
			t.Errorf("what the agent said isn't there, or tmux's own words are:\n%s", out)
		}
		if !strings.Contains(log, "kill-session") {
			t.Errorf("the ended agent's session is left for the next start to attach to:\n%s", log)
		}
	})
	t.Run("running", func(t *testing.T) {
		out, log, err := run(t, "1", "0")
		if err != nil || !strings.Contains(out, "ixio-session-ready") {
			t.Errorf("an agent that runs: %v\n%s", err, out)
		}
		if !strings.Contains(log, "remain-on-exit off") || strings.Contains(log, "kill-session") {
			t.Errorf("its session isn't left as it is:\n%s", log)
		}
	})
	t.Run("left running", func(t *testing.T) {
		out, log, err := run(t, "0", "0")
		if err != nil || !strings.Contains(out, "ixio-session-ready") || strings.Contains(log, "new-session") {
			t.Errorf("an agent already there is started again: %v\n%s\n%s", err, out, log)
		}
	})
}

// The same with tmux itself, where it is installed: a message longer than the
// pane is wide comes back whole, and nothing is left running.
func TestLuxorStartWithTmux(t *testing.T) {
	if _, err := proc.LookPath("tmux"); err != nil {
		t.Skip("tmux isn't installed")
	}
	// a socket's path has room for a short folder only
	home, err := os.MkdirTemp("/tmp", "ixio")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	bin, key := filepath.Join(home, ".local", "bin"), filepath.Join(home, "providers.json")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	const says = "magpie: aisa/deepseek-v4.1-flash isn't a model ixio serves: run the models command to see the list of them"
	for path, body := range map[string]string{key: "{}", filepath.Join(bin, "ixio"): "#!/bin/sh\necho \"" + says + "\" >&2\nexit 1\n"} {
		if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	env := append(os.Environ(), "HOME="+home, "TMUX_TMPDIR="+home, "TMUX=")
	tmux := func(args ...string) error {
		cmd := proc.Command("tmux", args...)
		cmd.Env = env
		return cmd.Run()
	}
	defer tmux("kill-server")
	kind, _ := agent.LaunchKindOf("claude")
	cmd := proc.Command("sh", "-c", start(LuxorOpts{Kind: kind, Model: ModelRow{Ref: "aisa/deepseek-v4.1-flash"}}, home, key))
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), says) {
		t.Errorf("%v, and it said:\n%s", err, out)
	}
	if tmux("has-session", "-t", "=ixio") == nil {
		t.Error("the ended agent's session is still there")
	}
}

// In a sandbox ixio made, the launcher has that sandbox to offer and no other:
// it asked for the luxor CLI to be installed in Luxor.
func TestInsideASandbox(t *testing.T) {
	if got := len(Sandboxes()); got != 5 || Inside() != "" {
		t.Fatalf("on the user's computer: %d places, inside %q", got, Inside())
	}
	mark := filepath.Join(appdir.Config(), insideFile)
	if err := os.MkdirAll(filepath.Dir(mark), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mark, []byte("luxor\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(mark)
	sbs := Sandboxes()
	if len(sbs) != 1 || sbs[0].ID != "here" || sbs[0].Name != "This sandbox" || !sbs[0].Ready {
		t.Errorf("in a sandbox the places are %+v", sbs)
	}
	if got := SandboxPhrase("here"); got != "in this sandbox" {
		t.Errorf("a start there is %q", got)
	}
	err := Choice{Agent: "claude", Sandbox: "luxor"}.Validate()
	if sb, _ := SandboxOf("luxor"); err == nil || sb.Setup != "" {
		t.Errorf("Luxor in Luxor: %v, set up by %q", err, sb.Setup)
	}
}

// Luxor's installer puts the command in ~/.local/bin, which isn't on every
// PATH, and what is still missing is what a set-up does.
func TestLuxorSetup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Luxor's installer is a shell script")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", t.TempDir())
	for _, k := range []string{"LUXOR_AUTH_TOKEN", "LUXOR_API_KEY", "TENKI_AUTH_TOKEN", "TENKI_API_KEY", "LUXOR_INSTALL_DIR", "TENKI_INSTALL_DIR"} {
		t.Setenv(k, "")
	}
	luxor := func() Sandbox { sb, _ := SandboxOf("luxor"); return sb }
	if sb := luxor(); sb.Ready || !strings.Contains(sb.Setup, "installs") || !strings.Contains(sb.Setup, "signs you in") {
		t.Errorf("with nothing there: %+v", sb)
	}
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "luxor"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if sb := luxor(); sb.Ready || strings.Contains(sb.Setup, "installs") || !strings.Contains(sb.Setup, "signs you in") {
		t.Errorf("with the command off the PATH and no sign-in: %+v", sb)
	}
	t.Setenv("LUXOR_API_KEY", "k")
	if sb := luxor(); !sb.Ready || sb.Setup != "" {
		t.Errorf("with both: %+v", sb)
	}
}
