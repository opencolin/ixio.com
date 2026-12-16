package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Nothing is installed without a yes to the command shown; with one, Luxor's
// command is installed and signed in to, and what is there already is left.
func TestSetUpLuxor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Luxor's installer is a shell script")
	}
	type ran struct{ installs, signIns int }
	set := func(t *testing.T, there bool, installErr error) (*ran, string) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("PATH", t.TempDir())
		for _, k := range []string{"LUXOR_AUTH_TOKEN", "LUXOR_API_KEY", "TENKI_AUTH_TOKEN", "TENKI_API_KEY", "LUXOR_INSTALL_DIR", "TENKI_INSTALL_DIR"} {
			t.Setenv(k, "")
		}
		bin := filepath.Join(home, ".local", "bin", "luxor")
		put := func(path, body string) {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if there {
			put(bin, "#!/bin/sh\n")
		}
		r := &ran{}
		wasInstall, wasSignIn := luxorInstall, luxorSignIn
		t.Cleanup(func() { luxorInstall, luxorSignIn = wasInstall, wasSignIn })
		luxorInstall = func(io.Writer) error {
			r.installs++
			if installErr == nil {
				put(bin, "#!/bin/sh\n")
			}
			return installErr
		}
		luxorSignIn = func(got string) error {
			r.signIns++
			if got != bin {
				t.Errorf("signs in with %s, not %s", got, bin)
			}
			put(filepath.Join(home, ".config", "luxor", "config.yaml"), "auth_token: t\n")
			return nil
		}
		return r, bin
	}

	t.Run("no", func(t *testing.T) {
		r, _ := set(t, false, nil)
		var out bytes.Buffer
		if err := setUpLuxor(strings.NewReader("\n"), &out); err == nil {
			t.Error("a set-up turned down went well")
		}
		if *r != (ran{}) {
			t.Errorf("ran %+v without a yes", *r)
		}
		if !strings.Contains(out.String(), "curl -fsSL https://luxor.ai/install.sh | sh") {
			t.Errorf("what would run isn't shown:\n%s", out.String())
		}
	})
	t.Run("yes", func(t *testing.T) {
		r, _ := set(t, false, nil)
		if err := setUpLuxor(strings.NewReader("y\n"), io.Discard); err != nil || *r != (ran{1, 1}) {
			t.Errorf("ran %+v, %v", *r, err)
		}
	})
	t.Run("installed, not signed in", func(t *testing.T) {
		r, _ := set(t, true, nil)
		if err := setUpLuxor(strings.NewReader(""), io.Discard); err != nil || *r != (ran{0, 1}) {
			t.Errorf("ran %+v, %v", *r, err)
		}
	})
	t.Run("the installer fails", func(t *testing.T) {
		r, _ := set(t, false, errors.New("Intel macOS is not currently supported"))
		err := setUpLuxor(strings.NewReader("y\n"), io.Discard)
		if err == nil || !strings.Contains(err.Error(), "Intel macOS") || r.signIns != 0 {
			t.Errorf("ran %+v, %v", *r, err)
		}
	})
}
