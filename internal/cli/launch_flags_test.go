package cli

import (
	"strings"
	"testing"
)

// A misspelled option is an error, not an argument of the agent with
// everything after it.
func TestLaunchRefusesAnUnknownOption(t *testing.T) {
	ok, err := launchCmd([]string{"launch", "codex", "--modle", "gpt-5", "run"})
	if !ok || err == nil || !strings.Contains(err.Error(), "unknown option --modle") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !strings.Contains(err.Error(), "after --") {
		t.Errorf("the error doesn't say where the agent's own options go: %v", err)
	}
}
