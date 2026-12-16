package cli

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

func stubGateway(t *testing.T, start func() (int, error)) {
	t.Helper()
	oldStart, oldWait, oldPoll := gatewayStarter, gatewayWait, gatewayPoll
	t.Cleanup(func() { gatewayStarter, gatewayWait, gatewayPoll = oldStart, oldWait, oldPoll })
	gatewayStarter, gatewayWait, gatewayPoll = start, 300*time.Millisecond, 5*time.Millisecond
}

// A gateway that answers is used as it is: nothing is started, nothing said.
func TestEnsureGatewayLeavesARunningOneAlone(t *testing.T) {
	stubGateway(t, func() (int, error) { t.Fatal("started a gateway beside a running one"); return 0, nil })
	var out bytes.Buffer
	if err := ensureGateway(func() bool { return true }, &out); err != nil || out.Len() != 0 {
		t.Fatalf("err %v, said %q", err, out.String())
	}
}

// With none running, one is started, waited for, and said so with the way to stop it.
func TestEnsureGatewayStartsOneAndWaits(t *testing.T) {
	started := 0
	stubGateway(t, func() (int, error) { started++; return 4242, nil })
	polls := 0
	up := func() bool {
		if started == 0 {
			return false
		}
		polls++
		return polls > 3 // answers a few looks after it started
	}
	var out bytes.Buffer
	if err := ensureGateway(up, &out); err != nil {
		t.Fatal(err)
	}
	if started != 1 {
		t.Fatalf("started %d gateways", started)
	}
	for _, want := range []string{"started the gateway", "4242", "kill 4242", "ixio daemon install"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("said %q, want %q", out.String(), want)
		}
	}
}

// A gateway that can't be started, or never answers, is an error that says
// what to do or where to look; the start doesn't go on to fail at the first request.
func TestEnsureGatewayFailsPlainly(t *testing.T) {
	stubGateway(t, func() (int, error) { return 0, errors.New("no such file") })
	err := ensureGateway(func() bool { return false }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "no such file") || !strings.Contains(err.Error(), "ixio serve") {
		t.Fatalf("start failed: %v", err)
	}
	stubGateway(t, func() (int, error) { return 7, nil })
	err = ensureGateway(func() bool { return false }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "gateway.log") || !strings.Contains(err.Error(), "7") {
		t.Fatalf("never answered: %v", err)
	}
}
