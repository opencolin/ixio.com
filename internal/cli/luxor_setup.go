package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/launcher"
	"github.com/yetone/magpie/internal/proc"
)

// Luxor is the one sandbox ixio can set up itself: picked in the launcher, or
// with `ixio launch --sandbox luxor`, on a computer without Luxor's command or
// a sign-in, it was an error that named two things to go and do.

// What a set-up runs; tests set them.
var (
	luxorInstall = launcher.InstallLuxor
	luxorSignIn  = func(bin string) error { return claudeRunExec(bin, []string{"login"}, os.Environ()) }
)

// setUpLuxor gets Luxor ready for a start: its command installed, after the
// user said yes to what is run, and signed in to, in Luxor's own way.
func setUpLuxor(in io.Reader, out io.Writer) error {
	tool, signIn := launcher.LuxorMissing()
	if tool {
		fmt.Fprint(out, "\nIn Luxor an agent runs on a cloud machine, which ixio reaches with Luxor's command-line tool.\n"+
			"This computer doesn't have it yet. ixio can run Luxor's installer:\n\n"+
			"  curl -fsSL "+launcher.LuxorInstaller+" | sh\n\n"+
			"Install it? [y/N] ")
		var answer string
		fmt.Fscanln(in, &answer)
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			return errors.New("Luxor isn't set up: nothing was installed")
		}
		if err := luxorInstall(out); err != nil {
			return fmt.Errorf("installing Luxor's command-line tool failed: %w", err)
		}
		// it wasn't there a moment ago, and that answer is kept
		proc.Forget()
	}
	bin := launcher.LuxorCLI()
	if bin == "" {
		return errors.New("Luxor's installer ended, but its luxor command is neither on your PATH nor in ~/.local/bin")
	}
	if signIn {
		fmt.Fprint(out, "\nNow sign in to Luxor, in your browser.\n\n")
		if err := luxorSignIn(bin); err != nil {
			return fmt.Errorf("signing in to Luxor failed: %w", err)
		}
	}
	if sb, _ := launcher.SandboxOf("luxor"); !sb.Ready {
		return fmt.Errorf("Luxor still isn't ready: %s", sb.Needs)
	}
	fmt.Fprintln(out, "\nLuxor is set up.")
	return nil
}
