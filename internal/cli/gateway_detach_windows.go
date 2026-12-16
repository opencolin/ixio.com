//go:build windows

package cli

import "os/exec"

// detachAway is nothing on Windows, where Ixio isn't built yet.
func detachAway(*exec.Cmd) {}
