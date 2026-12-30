package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The bash of macOS (3.2) ends with 0 when a script stops on a variable that
// is not set and has a trap on EXIT, so a check could stop part way and pass.
// Each script runs here as it stands up to its trap, with /bin/bash, and then
// one line more.
func TestScriptsPassOnlyAtTheirLastLine(t *testing.T) {
	if _, err := os.Stat("/bin/bash"); err != nil {
		t.Skip("no /bin/bash")
	}
	upToTrap := regexp.MustCompile(`(?ms)\A.*?^trap [^\n]*EXIT\n`)
	for name, args := range map[string][]string{
		"accept.sh":         nil,
		"accept-package.sh": nil,
		"build-release.sh":  {"v1", "out"},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join("..", "..", "scripts", name))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasSuffix(string(b), "\nfinished=yes\n") {
				t.Error("its last line is not finished=yes")
			}
			head := upToTrap.FindString(string(b))
			if head == "" {
				t.Fatal("no trap on EXIT")
			}
			if name == "accept-package.sh" {
				// The archives it builds first are not needed: start at the image.
				_, image, found := strings.Cut(head, "\nimage=")
				if !found {
					t.Fatal("no image= line")
				}
				head = "set -eu\nimage=" + image
			}
			run := func(line string) (int, string) {
				t.Helper()
				dir := t.TempDir()
				script := filepath.Join(dir, "scripts", name)
				for path, text := range map[string]string{
					script: head + line + "\n",
					// Its trap removes a container and an image.
					filepath.Join(dir, "bin", "docker"): "#!/bin/sh\n",
				} {
					if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
						t.Fatal(err)
					}
				}
				cmd := exec.Command("/bin/bash", append([]string{script}, args...)...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "TMPDIR="+dir, "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
				out, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil {
					t.Fatal(err)
				}
				return cmd.ProcessState.ExitCode(), string(out)
			}
			if code, out := run(`: "$never_set"`); code == 0 || !strings.Contains(out, "never_set: unbound variable") {
				t.Errorf("stopped on a variable that is not set: exit %d, %s", code, out)
			}
			if code, out := run("exit 3"); code != 3 {
				t.Errorf("stopped with exit 3: exit %d, %s", code, out)
			}
			if code, out := run("finished=yes"); code != 0 {
				t.Errorf("got to its last line: exit %d, %s", code, out)
			}
		})
	}
}
