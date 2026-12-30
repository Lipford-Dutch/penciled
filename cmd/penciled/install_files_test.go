package main

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// A document read here must also be listed under paths in
// .github/workflows/ci.yml, or a change to it alone skips this test.
func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every variable the install guide's Docker table offers has to reach the
// container: compose.yaml passes it on, or the image sets it.
func TestComposePassesDocumentedVariables(t *testing.T) {
	names := regexp.MustCompile("(?m)^\\| `(PENCILED_[A-Z_]+)` \\|").FindAllStringSubmatch(repoFile(t, "docs/install.md"), -1)
	if !slices.ContainsFunc(names, func(m []string) bool { return m[1] == envRestore }) {
		t.Fatalf("install.md does not list %s: %v", envRestore, names)
	}
	compose, dockerfile := repoFile(t, "compose.yaml"), repoFile(t, "Dockerfile")
	for _, m := range names {
		inCompose := regexp.MustCompile(`(?m)^[^#\n]*\$\{` + m[1] + `:-`).MatchString(compose)
		if !inCompose && !strings.Contains(dockerfile, m[1]+"=") {
			t.Errorf("%s is documented for Docker but neither compose.yaml nor the Dockerfile sets it", m[1])
		}
	}
}

// The backup command in the install guide copies what the owner has now, and
// only that: a second backup the same day must not keep what was deleted
// since the first. sqlite3 is stubbed; the rest runs as written.
func TestDocumentedBackupCommandCopiesWhatIsThere(t *testing.T) {
	m := regexp.MustCompile(`(?m)^\$ (b=backups/.*)\n\$ (.*)$`).FindStringSubmatch(repoFile(t, "docs/install.md"))
	if m == nil {
		t.Fatal("no backup command in install.md")
	}
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/sqlite3", "#!/bin/sh\nexit 0\n", 0o755)
	kept := []string{"config.toml", "secrets/admin-password", "types/call.toml"}
	deleted := []string{"brand/logo.png", "secrets/smtp_password", "types/visit.toml"}
	for _, f := range slices.Concat(kept, deleted) {
		write("data/"+f, "x", 0o600)
	}

	seen := map[string]bool{}
	backup := func(want []string) {
		t.Helper()
		cmd := exec.Command("sh", "-c", m[1]+"\n"+m[2])
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("backup command: %v\n%s", err, out)
		}
		folders, err := filepath.Glob(filepath.Join(dir, "backups", "*"))
		if err != nil {
			t.Fatal(err)
		}
		folders = slices.DeleteFunc(folders, func(f string) bool { return seen[f] })
		if len(folders) != 1 {
			t.Fatalf("new backup folders = %v, want one", folders)
		}
		seen[folders[0]] = true
		var got []string
		if err := fs.WalkDir(os.DirFS(folders[0]), ".", func(path string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				got = append(got, path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		slices.Sort(got)
		if want = slices.Sorted(slices.Values(want)); !slices.Equal(got, want) {
			t.Errorf("backup holds %v, want %v", got, want)
		}
	}
	backup(slices.Concat(kept, deleted))
	for _, f := range deleted {
		if err := os.Remove(filepath.Join(dir, "data", f)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, "data", "brand")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond) // folder names go down to the second
	backup(kept)
}
