package testutil_test

import (
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// Keep the analyzer download out of local and offline unit tests. Analyze the
// shipped binary without -test so a test alone cannot keep a wrapper alive.
func TestProductionReachability(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("CI only")
	}
	cmd := exec.Command("go", "run", "golang.org/x/tools/cmd/deadcode@v0.54.0",
		"-f", "{{range .Funcs}}{{println $.Path .Name}}{{end}}", "./cmd/penciled")
	cmd.Dir = "../.."
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("deadcode: %v\n%s", err, out)
	}
	// Limit this check to the wrappers removed from these packages. Other
	// packages can have intentional test-only entry points, such as ops.All.
	for line := range strings.Lines(string(out)) {
		name := strings.TrimPrefix(strings.TrimSpace(line), "github.com/Lipford-Dutch/penciled/")
		switch name {
		case "cmd/penciled serve", "internal/calendar Syncer.Run",
			"internal/config ValidSlug", "internal/config IsReservedSlug",
			"internal/config ParseTimeOfDay", "internal/config ParseDurationMinutes",
			"internal/web ZoneOptions", "internal/tz All",
			"internal/api HasScope", "internal/api HashToken", "internal/api wellFormed":
			t.Errorf("unreachable from penciled: %s", name)
		}
	}
}

// New tests belong with the behavior they exercise. Grandfather the existing
// review files so the check does not require unrelated renames.
func TestBehaviorBasedFileNames(t *testing.T) {
	batch := regexp.MustCompile("^(review|round|p0|polish)[0-9]*_test[.]go$")
	root := os.DirFS("../..")
	for _, dir := range []string{"cmd", "internal"} {
		err := fs.WalkDir(root, dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && d.Name() == "testdata" {
				return fs.SkipDir
			}
			if d.IsDir() || !batch.MatchString(d.Name()) {
				return nil
			}
			switch path {
			case "cmd/penciled/review38_test.go", "internal/admin/review38_test.go",
				"internal/admin/review_test.go", "internal/admin/round1_test.go",
				"internal/calendar/review38_test.go", "internal/store/review38_test.go",
				"internal/web/polish_test.go", "internal/web/review38_test.go":
			default:
				t.Errorf("%s: name tests after the behavior they cover", path)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
