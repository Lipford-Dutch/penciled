package config

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestFixturesAreTOML(t *testing.T) {
	for _, name := range []string{"data", "service"} {
		dir := filepath.Join("..", "..", "testdata", name)
		cfg, types, err := Load(dir)
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if len(types) < 2 {
			t.Fatalf("%s: got %d services, want at least two", dir, len(types))
		}
		// Calendar sync tolerates invalid files. On valid fixtures it should
		// see exactly the same service definitions as the strict loader.
		got, errs := LoadValidTypes(dir, cfg)
		if len(errs) != 0 || !reflect.DeepEqual(got, types) {
			t.Errorf("%s: LoadValidTypes differs from Load (%d vs %d services, errors %v)", dir, len(got), len(types), errs)
		}
	}
}
