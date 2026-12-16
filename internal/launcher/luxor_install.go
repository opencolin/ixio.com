package launcher

import (
	"fmt"
	"io"
	"os"

	"github.com/yetone/magpie/internal/proc"
)

// LuxorInstaller is Luxor's own installer. It checks what it downloads, and
// knows which computers Luxor has a command for.
const LuxorInstaller = "https://luxor.ai/install.sh"

// InstallLuxor downloads Luxor's installer, then runs it: from a pipe, a
// download that failed is an empty script, which ends well.
func InstallLuxor(out io.Writer) error {
	f, err := os.CreateTemp("", "ixio-luxor-*.sh")
	if err != nil {
		return err
	}
	f.Close()
	defer os.Remove(f.Name())
	get := proc.Command("curl", "-fsSL", "-o", f.Name(), LuxorInstaller)
	get.Stdout, get.Stderr = out, out
	if err := get.Run(); err != nil {
		return fmt.Errorf("downloading %s: %w", LuxorInstaller, err)
	}
	run := proc.Command("sh", f.Name())
	run.Stdout, run.Stderr = out, out
	return run.Run()
}
