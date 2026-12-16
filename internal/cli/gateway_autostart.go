package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/proc"
)

// A start is one command. Magpie's `claude run` only warned when nothing
// answered at the gateway's address ("open magpie, or run `magpie serve`"),
// which is a second terminal and a second thing to know, and Ixio has no
// app to open. So a start that finds no gateway starts `ixio serve` in the
// background, as the app would have kept one, and waits for it. It stays up
// for the next start; `ixio daemon install` brings it back at every login.

// gatewayStarter starts the gateway in the background and answers its
// process id; tests set it.
var gatewayStarter = startGatewayAway

// gatewayWait is how long a start waits for the gateway it started, and
// gatewayPoll how often it looks; tests set them.
var (
	gatewayWait = 30 * time.Second
	gatewayPoll = 200 * time.Millisecond
)

// gatewayLog is where the gateway a start began writes.
func gatewayLog() string { return filepath.Join(appdir.Logs(), "gateway.log") }

// ensureGateway answers nil once a gateway answers, started here when none
// did, and says so on w.
func ensureGateway(up func() bool, w io.Writer) error {
	if up() {
		return nil
	}
	pid, err := gatewayStarter()
	if err != nil {
		return fmt.Errorf("the gateway isn't running and starting it failed (%w): run `ixio serve` in another terminal", err)
	}
	for end := time.Now().Add(gatewayWait); time.Now().Before(end); time.Sleep(gatewayPoll) {
		if up() {
			fmt.Fprintf(w, "ixio: started the gateway in the background (process %d), where it stays for the next start: `kill %d` stops it, `ixio daemon install` starts it at login\n", pid, pid)
			return nil
		}
	}
	return fmt.Errorf("the gateway started (process %d) but didn't answer within %s: see %s", pid, gatewayWait, gatewayLog())
}

// startGatewayAway runs `<this program> serve` out of this one's session,
// its output in gatewayLog, and answers its process id.
func startGatewayAway() (int, error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(appdir.Logs(), 0o700); err != nil {
		return 0, err
	}
	log, err := os.OpenFile(gatewayLog(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return 0, err
	}
	defer log.Close()
	cmd := proc.Command(self, "serve")
	cmd.Stdout, cmd.Stderr = log, log
	detachAway(cmd)
	if err := proc.StartReaped(cmd); err != nil {
		return 0, err
	}
	return cmd.Process.Pid, nil
}
