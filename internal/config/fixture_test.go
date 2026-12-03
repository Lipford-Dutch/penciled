package config

import (
	"path/filepath"
	"testing"

	"github.com/BurntSushi/toml"
)

// TestFixturesAreTOML keeps the fixture data folder parseable until the real
// loader lands in M1.
func TestFixturesAreTOML(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "data", "types", "*.toml"))
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, filepath.Join("..", "..", "testdata", "data", "config.toml"))
	if len(files) < 3 {
		t.Fatalf("found %d fixture files, want at least 3", len(files))
	}
	for _, f := range files {
		var v map[string]any
		if _, err := toml.DecodeFile(f, &v); err != nil {
			t.Errorf("%s: %v", f, err)
		}
		if v["name"] == nil && v["business"] == nil {
			t.Errorf("%s: no name or [business] table", f)
		}
	}
}
