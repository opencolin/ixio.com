package plugin

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func bundledHome(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
}

func bundledSpecs(t *testing.T) []string {
	t.Helper()
	l, err := LoadNow()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range l.Plugins {
		out = append(out, e.Spec)
	}
	return out
}

// The sandbox plugin comes with Ixio: the first start writes it and puts it on
// the list, a later start changes nothing, and a newer copy in the binary
// replaces an older one on disk.
func TestBundledSandboxComesWithIxio(t *testing.T) {
	bundledHome(t)
	if err := EnsureBundled(); err != nil {
		t.Fatal(err)
	}
	dir := BundledDir("tools-sandbox")
	for _, f := range []string{"package.json", "index.js", "tools.js", "backends.js"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if got := bundledSpecs(t); !slices.Equal(got, []string{dir}) {
		t.Fatalf("list = %q", got)
	}
	before, _ := os.ReadFile(ListPath())
	if err := EnsureBundled(); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(ListPath()); string(before) != string(after) {
		t.Fatal("a second start rewrote plugins.json")
	}
	if err := os.WriteFile(filepath.Join(dir, "tools.js"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := EnsureBundled(); err != nil {
		t.Fatal(err)
	}
	want, _ := bundledFS.ReadFile("bundled/tools-sandbox/tools.js")
	if got, _ := os.ReadFile(filepath.Join(dir, "tools.js")); string(got) != string(want) {
		t.Fatal("an older copy on disk was left as it was")
	}
}

// A user's choices hold: one turned off stays off, one removed stays removed
// across starts, and adding it by hand brings it back.
func TestBundledSandboxKeepsTheUsersChoice(t *testing.T) {
	bundledHome(t)
	if err := EnsureBundled(); err != nil {
		t.Fatal(err)
	}
	dir := BundledDir("tools-sandbox")

	l, _ := LoadNow()
	l.Plugins[0].Off = true
	if err := save(l); err != nil {
		t.Fatal(err)
	}
	if err := EnsureBundled(); err != nil {
		t.Fatal(err)
	}
	if l, _ := LoadNow(); len(l.Plugins) != 1 || !l.Plugins[0].Off {
		t.Fatalf("turned off, then: %+v", l.Plugins)
	}

	if err := Remove(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := EnsureBundled(); err != nil {
			t.Fatal(err)
		}
		if got := bundledSpecs(t); len(got) != 0 {
			t.Fatalf("start %d put a removed plugin back: %q", i, got)
		}
	}
}
