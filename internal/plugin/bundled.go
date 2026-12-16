package plugin

import (
	"bytes"
	"embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// Plugins that come with Ixio, on the plugin list from the first start so a
// user never has to add them. The sandbox tools (bundled/tools-sandbox, see
// its README) give every agent sandbox_run and sandbox_status.
//
// Each one is written to <config>/bundled-plugins/<name> (kept equal to the
// copy in this binary, so a newer Ixio brings its newer plugin) and added to
// plugins.json as a folder. After that it is the user's like any plugin:
// turned off, it stays off; removed, it stays removed (bundled-plugins/
// declined holds the names), and `magpie plugin add` of it brings it back.

//go:embed bundled/tools-sandbox/package.json bundled/tools-sandbox/index.js bundled/tools-sandbox/tools.js bundled/tools-sandbox/backends.js bundled/tools-sandbox/README.md
var bundledFS embed.FS

// bundledNames are the plugins that come with this build.
var bundledNames = []string{"tools-sandbox"}

func bundledRoot() string { return filepath.Join(settings.Dir(), "bundled-plugins") }

// BundledDir is where the bundled plugin name is kept on disk.
func BundledDir(name string) string { return filepath.Join(bundledRoot(), name) }

func declinedPath() string { return filepath.Join(bundledRoot(), "declined") }

func declined() []string {
	b, err := os.ReadFile(declinedPath())
	if err != nil {
		return nil
	}
	return strings.Fields(string(b))
}

// declineBundled records that the user removed the bundled plugin whose
// folder is spec, so the next start doesn't add it again.
func declineBundled(spec string) {
	for _, n := range bundledNames {
		if filepath.Clean(spec) != filepath.Clean(BundledDir(n)) {
			continue
		}
		if slices.Contains(declined(), n) {
			return
		}
		if err := os.MkdirAll(bundledRoot(), 0o700); err == nil {
			_ = os.WriteFile(declinedPath(), []byte(strings.Join(append(declined(), n), "\n")+"\n"), 0o600)
		}
	}
}

// writeBundled makes the folder of the bundled plugin name equal to the
// copy in this binary, touching only what differs. It answers whether a file
// was written.
func writeBundled(name string) (bool, error) {
	src := "bundled/" + name
	entries, err := fs.ReadDir(bundledFS, src)
	if err != nil {
		return false, err
	}
	dir := BundledDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	changed := false
	for _, e := range entries {
		want, err := bundledFS.ReadFile(src + "/" + e.Name())
		if err != nil {
			return changed, err
		}
		dst := filepath.Join(dir, e.Name())
		if have, err := os.ReadFile(dst); err == nil && bytes.Equal(have, want) {
			continue
		}
		if err := os.WriteFile(dst, want, 0o600); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// EnsureBundled puts the plugins that come with this build in place: their
// folders up to date, and each on plugins.json unless the user removed it. It
// reads and writes files only (no Bun, no network), so it is cheap at every
// start.
func EnsureBundled() error {
	var errs []error
	var add []string
	for _, n := range bundledNames {
		if _, err := writeBundled(n); err != nil {
			errs = append(errs, err)
			continue
		}
		if !slices.Contains(declined(), n) {
			add = append(add, n)
		}
	}
	if len(add) == 0 {
		return errors.Join(errs...)
	}
	listFileMu.Lock()
	listMu.Lock()
	defer listFileMu.Unlock()
	defer listMu.Unlock()
	l, err := LoadNow()
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	changed := false
	for _, n := range add {
		spec := BundledDir(n)
		if slices.ContainsFunc(l.Plugins, func(x Entry) bool { return filepath.Clean(x.Spec) == filepath.Clean(spec) }) {
			continue
		}
		l.Plugins = append(l.Plugins, Entry{Spec: spec, AddedAt: time.Now().UTC()})
		changed = true
	}
	if changed {
		if err := save(l); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
