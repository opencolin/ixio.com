//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// detachAway keeps a started gateway out of this one's session, so it
// outlives it and its terminal.
func detachAway(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}
