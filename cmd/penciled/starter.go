package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Lipford-Dutch/penciled/internal/config"
)

// ensureStarterConfig gives serve something to start from when the data
// folder has no config.toml yet (a fresh install, an empty container
// volume): it writes a minimal config.toml that the first-run admin setup
// then fills in. Any other state of the folder is left alone.
func ensureStarterConfig(dir string, stderr io.Writer) error {
	path := filepath.Join(dir, "config.toml")
	if _, err := os.Stat(path); err == nil || !errors.Is(err, fs.ErrNotExist) {
		return nil // present, or a problem config.Load will report
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	cfg := &config.Config{Business: config.Business{Name: "My business", TimeZone: "UTC"}}
	if _, err := config.SaveConfig(dir, cfg, ""); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "penciled: no config.toml in %s; wrote a starter one (finish setup at /admin/setup)\n", dir)
	return nil
}
