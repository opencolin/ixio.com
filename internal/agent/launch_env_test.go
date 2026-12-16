package agent

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A claude started on the launch file gets the gateway's address and key, and
// the file's blanks, in its environment too: a shell that exports an API key
// or a cloud switch doesn't take the first request past magpie.
func TestClaudeLaunchPlanBlanksTheShellsKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"env":{"ANTHROPIC_BASE_URL":"http://127.0.0.1:1","ANTHROPIC_AUTH_TOKEN":"k"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := claudeLaunchPlan(path).Env
	for _, kv := range []string{"ANTHROPIC_BASE_URL=http://127.0.0.1:1", "ANTHROPIC_AUTH_TOKEN=k"} {
		if !slices.Contains(env, kv) {
			t.Errorf("%s isn't in the environment: %v", kv, env)
		}
	}
	for _, k := range claudeLaunchBlanks() {
		if !slices.Contains(env, k+"=") {
			t.Errorf("%s isn't blanked in the environment: %v", k, env)
		}
	}
}
