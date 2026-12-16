package launcher

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// The Docker sandbox runs the agent itself in a container, with this
// computer's terminal attached: the agent's own program from an image ixio
// builds once (node, git and the agent's npm package), the folder the start
// is in shared as /work, and the gateway reached through the host. No other
// file of this computer is in the container (its network is this computer's,
// though: see hostName). The agent's settings are ixio's
// own copy of the launch settings with the gateway's address changed, in a
// folder made for the start and removed after it, and the agent's own home
// in the container is a volume of ixio's per agent (ixio-home-<agent>), so
// its sign-in screens and sessions are there next time.

// dockerfile is the image of an agent: %s is its npm package.
const dockerfile = `FROM node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends git ca-certificates curl ripgrep less procps openssh-client && rm -rf /var/lib/apt/lists/*
RUN npm install -g %s && npm cache clean --force
RUN mkdir -p /home/ixio /work && chmod 777 /home/ixio /work
ENV HOME=/home/ixio
WORKDIR /work
`

// npmPackage is the package an agent's program comes in.
var npmPackage = map[string]string{
	"claude":   "@anthropic-ai/claude-code",
	"codex":    "@openai/codex",
	"opencode": "opencode-ai",
}

// dockerPackage is the npm package of kind at version, the newest for "".
func dockerPackage(kind, version string) string {
	if version == "" {
		return npmPackage[kind]
	}
	return npmPackage[kind] + "@" + version
}

// DockerImage is the image tag of kind at version: it names the recipe, so a
// change to the recipe or to the agent's version builds a new image.
func DockerImage(kind, version string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf(dockerfile, dockerPackage(kind, version))))
	return "ixio-agent-" + kind + ":" + hex.EncodeToString(sum[:])[:10]
}

var semver = lazyre.New(`\d+\.\d+\.\d+`)

// hostVersion is the version of the agent installed on this computer, or why
// it can't be told. The container runs that version: ixio wrote the agent's
// settings for it (an OpenCode newer than the one they were written for
// didn't find the model in them).
func hostVersion(kind agent.LaunchKind) (string, error) {
	bin := FindBin(kind)
	if bin == "" {
		return "", fmt.Errorf("%s isn't installed here", kind.Name)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, err := proc.CommandContext(ctx, bin, "--version").Output()
	if err != nil {
		return "", err
	}
	v := semver.FindString(string(out))
	if v == "" {
		return "", errors.New("its --version has no version in it")
	}
	return v, nil
}

// DockerPlan is what a start in Docker runs.
type DockerPlan struct {
	Bin  string
	Args []string
	// Env is KEY=value for the docker command: values that are secrets are
	// given to the container by name, not on its command line
	Env []string
	// Cleanup removes what the start made on this computer
	Cleanup func()
}

// hostName is how the container reaches this computer's gateway: Docker
// Desktop, Colima and OrbStack name the host host.docker.internal, and take
// a connection to it to a service listening on 127.0.0.1. Linux Docker has
// no such route to loopback, so the container shares the host's network
// there and says 127.0.0.1.
func hostName() string {
	if runtime.GOOS == "linux" {
		return "127.0.0.1"
	}
	return "host.docker.internal"
}

// PrepareDocker builds what a start of kind in Docker runs: the image, made
// first if it isn't there (said on out), the settings for the container, and
// the docker command. gw is the gateway's address on this computer.
func PrepareDocker(kind agent.LaunchKind, plan agent.LaunchPlan, c Choice, gw string, out io.Writer) (DockerPlan, error) {
	bin, err := proc.LookPath("docker")
	if err != nil {
		return DockerPlan{}, errors.New("Docker isn't installed: install Docker Desktop, Colima or OrbStack and start it")
	}
	want, why := hostVersion(kind)
	if why != nil {
		fmt.Fprintf(out, "ixio: can't tell which version of %s is installed here (%v), so the container gets the newest: if it doesn't find the model, update %s here and start again\n", kind.Name, why, kind.Name)
	}
	version, err := ensureImage(bin, kind, want, out)
	if err != nil {
		return DockerPlan{}, err
	}
	dir := c.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	dir, err = shareableDir(dir)
	if err != nil {
		return DockerPlan{}, err
	}
	// under ixio's own folder, not the system's temp folder: Docker Desktop,
	// Colima and OrbStack share the user's home with their VM, and not every
	// folder beside it
	stageRoot := filepath.Join(appdir.Config(), "docker-tmp")
	if err := os.MkdirAll(stageRoot, 0o700); err != nil {
		return DockerPlan{}, err
	}
	tmp, err := os.MkdirTemp(stageRoot, "start-")
	if err != nil {
		return DockerPlan{}, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	reach, err := containerGateway(gw)
	if err != nil {
		cleanup()
		return DockerPlan{}, err
	}
	script, env, err := stage(kind, plan, tmp, gw, reach)
	if err != nil {
		cleanup()
		return DockerPlan{}, err
	}

	args := []string{"run", "--rm", "-i"}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		args = append(args, "-t")
	}
	args = append(args, "--name", fmt.Sprintf("ixio-%s-%d", kind.ID, os.Getpid()))
	if runtime.GOOS == "linux" {
		args = append(args, "--network", "host", "-u", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()))
		fmt.Fprintln(out, "ixio: on Linux the container shares this computer's network, so the agent can reach what listens on localhost (a database, a dev server), not only ixio's gateway")
	} else {
		args = append(args, "--add-host", "host.docker.internal:host-gateway")
	}
	// how many files the shared folder has, for the container to say if it
	// sees none (a folder the Docker VM doesn't share shows up empty)
	if ents, err := os.ReadDir(dir); err == nil {
		env = append(env, fmt.Sprintf("IXIO_WORK_FILES=%d", len(ents)))
	}
	args = append(args,
		"-v", dir+":/work",
		"-v", "ixio-home-"+kind.ID+":/home/ixio",
		"-v", tmp+":/ixio:ro",
		"-w", "/work",
		"-e", "HOME=/home/ixio",
	)
	for _, k := range []string{"TERM", "COLORTERM", "LANG", "LC_ALL"} {
		if os.Getenv(k) != "" {
			args = append(args, "-e", k)
		}
	}
	var denv []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if secret(k) {
			// by name: the value is in the docker command's environment
			args = append(args, "-e", k)
			denv = append(denv, kv)
			continue
		}
		args = append(args, "-e", kv)
	}
	args = append(args, DockerImage(kind.ID, version), "sh", "-c", script, "ixio-start")
	args = append(args, c.Args...)
	return DockerPlan{Bin: bin, Args: args, Env: denv, Cleanup: cleanup}, nil
}

func secret(k string) bool {
	return strings.Contains(k, "TOKEN") || strings.Contains(k, "KEY")
}

// systemDirs are folders of the system itself: one is refused as the shared
// folder, and so is a folder that holds one (/ holds them all).
var systemDirs = []string{"/bin", "/sbin", "/usr", "/var", "/lib", "/lib32", "/lib64", "/boot", "/dev", "/proc", "/sys",
	"/etc", "/root", "/home", "/Users", "/System", "/Library", "/Applications", "/Volumes", "/private", "/private/var",
	"/private/tmp", "/tmp", "/mnt", "/media", "/opt", "/srv"}

// systemTrees are refused with everything in them.
var systemTrees = []string{"/etc", "/boot", "/dev", "/proc", "/sys", "/System", "/private/etc"}

// homeSecrets are the folders of a home where keys and settings are kept: one,
// and anything in one, is refused as the shared folder.
var homeSecrets = []string{".ssh", ".aws", ".azure", ".config", ".docker", ".gnupg", ".kube", ".password-store",
	".claude", ".codex", ".terraform.d", ".oci"}

// holds says folder is dir or is inside it.
func holds(dir, folder string) bool {
	return folder == dir || dir != "/" && strings.HasPrefix(folder, strings.TrimSuffix(dir, "/")+"/")
}

// shareableDir is dir as the container is given it, refused for the folders
// whose sharing would be the whole computer, a system folder, or the folders
// where keys are kept.
func shareableDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	home, _ := os.UserHomeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	sep := string(filepath.Separator)
	if abs == sep || home != "" && abs == home {
		return "", fmt.Errorf("Docker would be given all of %s: start from a project folder instead", abs)
	}
	for _, d := range systemDirs {
		if holds(abs, d) {
			return "", fmt.Errorf("Docker would be given %s, which is or holds a folder of the system: start from a project folder instead", abs)
		}
	}
	for _, d := range systemTrees {
		if holds(d, abs) {
			return "", fmt.Errorf("Docker would be given %s, a folder of the system: start from a project folder instead", abs)
		}
	}
	if home != "" && holds(home, abs) {
		first, _, _ := strings.Cut(strings.TrimPrefix(abs, home+sep), sep)
		if slices.Contains(homeSecrets, first) {
			return "", fmt.Errorf("Docker would be given %s, where your settings and keys are kept: start from a project folder instead", abs)
		}
	}
	if cfg := appdir.Config(); cfg != "" {
		if real, err := filepath.EvalSymlinks(cfg); err == nil {
			cfg = real
		}
		if holds(abs, cfg) || holds(cfg, abs) {
			return "", fmt.Errorf("Docker would be given %s, where ixio keeps your provider keys: start from a project folder instead", abs)
		}
	}
	return abs, nil
}

// containerGateway is the gateway's host and port as the container reaches
// them.
func containerGateway(gw string) (string, error) {
	u, err := url.Parse(gw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("the gateway's address %q isn't one a container can be given", gw)
	}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return hostName() + ":" + port, nil
}

// ensureImage builds the image of kind at version when it isn't there, and
// answers the version it has: the newest, with a word said, when the one
// this computer has isn't one npm can give.
func ensureImage(bin string, kind agent.LaunchKind, version string, out io.Writer) (string, error) {
	if _, ok := npmPackage[kind.ID]; !ok {
		return "", fmt.Errorf("no Docker image for %s", kind.Name)
	}
	if proc.Command(bin, "image", "inspect", DockerImage(kind.ID, version)).Run() == nil {
		return version, nil
	}
	fmt.Fprintf(out, "ixio: building the Docker image for %s %s (once; a minute or two)…\n", kind.Name, version)
	err := buildImage(bin, kind, version)
	if err != nil && version != "" {
		fmt.Fprintf(out, "ixio: %s %s isn't on npm: building the newest instead\n", kind.Name, version)
		if proc.Command(bin, "image", "inspect", DockerImage(kind.ID, "")).Run() == nil {
			return "", nil
		}
		return "", buildImage(bin, kind, "")
	}
	return version, err
}

func buildImage(bin string, kind agent.LaunchKind, version string) error {
	cmd := proc.Command(bin, "build", "-t", DockerImage(kind.ID, version), "-")
	cmd.Stdin = strings.NewReader(fmt.Sprintf(dockerfile, dockerPackage(kind.ID, version)))
	var tail bytes.Buffer
	cmd.Stdout, cmd.Stderr = &tail, &tail
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(tail.String()), "\n")
		if len(lines) > 12 {
			lines = lines[len(lines)-12:]
		}
		return fmt.Errorf("building the Docker image failed: %w\n%s", err, strings.Join(lines, "\n"))
	}
	return nil
}

// gatewayRewriter answers a function that changes the gateway's address in
// settings (its host, or 127.0.0.1 or localhost, with its port) to reach, the
// address as the container reaches it. It changes whole addresses only: not
// the end or the start of a longer name or number, which is some other
// service's.
func gatewayRewriter(gw, reach string) func([]byte) []byte {
	host, port := "127.0.0.1", "80"
	if u, err := url.Parse(gw); err == nil && u.Hostname() != "" {
		host = u.Hostname()
		if u.Port() != "" {
			port = u.Port()
		}
	}
	re := regexp.MustCompile(`(^|[^A-Za-z0-9._-])(?:` + regexp.QuoteMeta(host) + `|127\.0\.0\.1|localhost):` + regexp.QuoteMeta(port) + `\b`)
	return func(b []byte) []byte { return re.ReplaceAll(b, []byte("${1}"+reach)) }
}

// stage puts the settings the container reads in tmp, made from the launch
// settings with the gateway's address as the container reaches it, and
// answers the shell script that starts the agent there and the environment
// it is given.
func stage(kind agent.LaunchKind, plan agent.LaunchPlan, tmp, gw, reach string) (script string, env []string, err error) {
	toContainer := gatewayRewriter(gw, reach)
	copyFile := func(from, to string, rewrite func([]byte) []byte) error {
		b, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		if rewrite != nil {
			b = rewrite(b)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o600)
	}
	const trust = `[ -e /ixio ] && [ -n "$(ls -A /ixio 2>/dev/null)" ] || { echo "ixio: Docker can't see ixio's folder: share your home folder with Docker (Colima and Docker Desktop do by default)" >&2; exit 1; }; ` +
		`[ "${IXIO_WORK_FILES:-0}" = 0 ] || [ -n "$(ls -A /work 2>/dev/null)" ] || echo "ixio: /work looks empty in Docker though this folder isn't: is it shared with Docker?" >&2; ` +
		`git config --global --add safe.directory /work 2>/dev/null; `
	switch kind.ID {
	case "claude":
		if err := copyFile(plan.Dir, filepath.Join(tmp, "claude", "settings.json"), toContainer); err != nil {
			return "", nil, err
		}
		for _, kv := range plan.Env {
			if strings.HasSuffix(kv, "=") {
				// a blank for this computer's shell: the container has none of it
				continue
			}
			env = append(env, string(toContainer([]byte(kv))))
		}
		// the first start: no onboarding screens (the trust question for /work is still asked)
		script = `[ -e "$HOME/.claude.json" ] || echo '{"hasCompletedOnboarding":true}' > "$HOME/.claude.json"; ` +
			trust + `exec claude --settings /ixio/claude/settings.json "$@"`
	case "codex":
		home := "/home/ixio/.codex"
		for _, f := range []string{"config.toml", "magpie-models.json"} {
			from := filepath.Join(plan.Dir, f)
			if _, err := os.Stat(from); err != nil {
				continue
			}
			rewrite := func(b []byte) []byte {
				return []byte(strings.ReplaceAll(string(toContainer(b)), plan.Dir, home))
			}
			if err := copyFile(from, filepath.Join(tmp, "codex", f), rewrite); err != nil {
				return "", nil, err
			}
		}
		env = []string{"CODEX_HOME=" + home}
		script = `mkdir -p "$CODEX_HOME" && cp /ixio/codex/* "$CODEX_HOME"/; ` + trust + `exec codex "$@"`
	case "opencode":
		if err := copyFile(filepath.Join(plan.Dir, "opencode.json"), filepath.Join(tmp, "opencode", "opencode.json"), toContainer); err != nil {
			return "", nil, err
		}
		// the plugin that fills magpie's provider with its models as OpenCode starts
		plugins, _ := filepath.Glob(filepath.Join(plan.Dir, "plugins", "*"))
		for _, f := range plugins {
			if err := copyFile(f, filepath.Join(tmp, "opencode", "plugins", filepath.Base(f)), toContainer); err != nil {
				return "", nil, err
			}
		}
		env = []string{"OPENCODE_CONFIG_DIR=/home/ixio/.config/ixio-opencode"}
		script = `mkdir -p "$OPENCODE_CONFIG_DIR/plugins" && cp /ixio/opencode/opencode.json "$OPENCODE_CONFIG_DIR"/ && cp /ixio/opencode/plugins/* "$OPENCODE_CONFIG_DIR/plugins"/; ` + trust + `exec opencode "$@"`
	default:
		return "", nil, fmt.Errorf("no Docker start for %s", kind.Name)
	}
	return script, env, nil
}
