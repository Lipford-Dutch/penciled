package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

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

// The backup command in the install guide copies everything the owner made,
// with and without a logo. sqlite3 is stubbed; the rest runs as written.
func TestDocumentedBackupCommandCopiesEverything(t *testing.T) {
	m := regexp.MustCompile(`(?m)^\$ (b=backups/.*)$`).FindStringSubmatch(repoFile(t, "docs/install.md"))
	if m == nil {
		t.Fatal("no backup command in install.md")
	}
	for _, logo := range []bool{true, false} {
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
		want := []string{"config.toml", "types/call.toml", "secrets/admin-password"}
		if logo {
			want = append(want, "brand/logo.png")
		}
		for _, f := range want {
			write("data/"+f, "x", 0o600)
		}
		cmd := exec.Command("sh", "-c", m[1])
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("logo=%v: backup command: %v\n%s", logo, err, out)
		}
		for _, f := range want {
			if got, _ := filepath.Glob(filepath.Join(dir, "backups", "*", f)); len(got) != 1 {
				t.Errorf("logo=%v: backup lacks %s", logo, f)
			}
		}
	}
}
