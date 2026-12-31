package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeGH stands in for gh: it answers the two questions from files, with the
// script's own jq, and writes down everything else it is told to do.
const fakeGH = `#!/usr/bin/env bash
set -eu
case "$*" in
  "api repos/o/r/commits/refs/tags/v1.2.3 --jq "*) from=tag.json ;;
  "api --paginate repos/o/r/releases?per_page=100 --jq "*) from=releases.json ;;
  *) echo "$*" >> "$FAKE/done"; exit 0 ;;
esac
[ -f "$FAKE/$from" ] || { echo "gh: Bad Gateway (HTTP 502)" >&2; exit 1; }
while [ "$1" != --jq ]; do shift; done
jq -r "$2" "$FAKE/$from"
`

type fakeAsset struct {
	ID     int     `json:"id"`
	Name   string  `json:"name"`
	State  string  `json:"state"`
	Size   int     `json:"size"`
	Digest *string `json:"digest"`
}

// A file on a release is never replaced: scripts/publish-release.sh uploads what
// is missing, skips what is the same, and stops before any change otherwise.
func TestPublishReleaseNeverReplaces(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("runs in a Linux job only")
	}
	for _, tool := range []string{"bash", "jq", "sha256sum"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	script, err := filepath.Abs(filepath.Join("..", "..", "scripts", "publish-release.sh"))
	if err != nil {
		t.Fatal(err)
	}
	// Read here so that a cached result of this test does not outlive a change.
	if _, err := os.ReadFile(script); err != nil {
		t.Fatal(err)
	}
	const built = "1111111111111111111111111111111111111111"
	names := []string{
		"penciled_v1.2.3_darwin_amd64.tar.gz", "penciled_v1.2.3_darwin_arm64.tar.gz",
		"penciled_v1.2.3_linux_amd64.tar.gz", "penciled_v1.2.3_linux_arm64.tar.gz", "checksums.txt",
	}
	const create = "release create v1.2.3 --verify-tag --latest=false --generate-notes --title penciled v1.2.3"

	// change gets the assets of a release that has all five files.
	type setup struct {
		noRelease, noAnswer, twoReleases, draft bool
		tagNames                                string
		change                                  func([]fakeAsset) []fakeAsset
		spoil                                   func(dist string) error
	}
	upload := func(which ...string) string { return "release upload v1.2.3 " + strings.Join(which, " ") }
	for name, c := range map[string]struct {
		setup
		wantDone []string
		wantOut  string
		refused  bool
	}{
		"no release yet": {setup: setup{noRelease: true}, wantDone: []string{create, upload(names...)}},
		"a release without files": {
			setup:    setup{change: func([]fakeAsset) []fakeAsset { return []fakeAsset{} }},
			wantDone: []string{upload(names...)},
		},
		"all there and the same": {wantOut: "Uploaded 0 of 5 files"},
		"some missing, the rest the same": {
			setup:    setup{change: func(a []fakeAsset) []fakeAsset { return a[2:] }},
			wantDone: []string{upload(names[:2]...)},
		},
		"another file beside them": {
			setup: setup{change: func(a []fakeAsset) []fakeAsset {
				return append(a, fakeAsset{ID: 9, Name: "Penciled-v1.2.3-Linux-amd64.deb", State: "uploaded"})
			}},
			wantOut: "Uploaded 0 of 5 files",
		},
		"one differs, others missing": {
			setup: setup{change: func(a []fakeAsset) []fakeAsset {
				a[3].Digest = new("sha256:" + strings.Repeat("0", 64))
				return a[3:4]
			}},
			refused: true, wantOut: "A published file is never replaced",
		},
		"the checksums differ": {
			setup: setup{change: func(a []fakeAsset) []fakeAsset {
				a[4].Digest = new("sha256:" + strings.Repeat("0", 64))
				return a
			}},
			refused: true, wantOut: "checksums.txt: already there, and NOT the same",
		},
		"an upload that broke off": {
			setup: setup{change: func(a []fakeAsset) []fakeAsset {
				a[1].State, a[1].Digest, a[1].Size = "starter", nil, 0
				return a[:2]
			}},
			refused: true, wantOut: "gh api --method DELETE repos/o/r/releases/assets/2\n",
		},
		// Good files, only smaller than ours: no command to delete one.
		"the tag was pushed again on another commit": {
			setup: setup{change: func(a []fakeAsset) []fakeAsset {
				for i := range a {
					a[i].Digest = new("sha256:" + strings.Repeat("0", 64))
					a[i].Size--
				}
				return a
			}},
			refused: true, wantOut: "A published file is never replaced",
		},
		"the release is a draft": {
			setup:    setup{draft: true, change: func(a []fakeAsset) []fakeAsset { return a[1:] }},
			wantDone: []string{upload(names[0])}, wantOut: "::warning::The release v1.2.3 is a draft",
		},
		"not finished, with the right digest": {
			setup:   setup{change: func(a []fakeAsset) []fakeAsset { a[1].State = "starter"; return a }},
			refused: true, wantOut: "releases/assets/2\n",
		},
		"no digest to compare with": {
			setup:   setup{change: func(a []fakeAsset) []fakeAsset { a[0].Digest = nil; return a }},
			refused: true, wantOut: "NOT the same",
		},
		"the tag was moved": {
			setup:   setup{noRelease: true, tagNames: strings.Repeat("2", 40)},
			refused: true, wantOut: "but " + built + " was built",
		},
		"GitHub does not answer":  {setup: setup{noAnswer: true}, refused: true, wantOut: "HTTP 502"},
		"two releases of the tag": {setup: setup{twoReleases: true}, refused: true, wantOut: "there are 2 releases"},
		"an archive that is not the one in the checksums": {
			setup: setup{noRelease: true, spoil: func(dist string) error {
				return os.WriteFile(filepath.Join(dist, names[0]), []byte("cut"), 0o644)
			}},
			refused: true, wantOut: "checksums.txt is not of these archives",
		},
		"an archive that is missing here": {
			setup:   setup{noRelease: true, spoil: func(dist string) error { return os.Remove(filepath.Join(dist, names[0])) }},
			refused: true, wantOut: "does not hold the files of v1.2.3",
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dist, fake := filepath.Join(dir, "dist"), filepath.Join(dir, "fake")
			write := func(path, text string) {
				t.Helper()
				if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(text), 0o755)); err != nil {
					t.Fatal(err)
				}
			}
			var assets []fakeAsset
			var sums strings.Builder
			for i, n := range names {
				text := "the archive " + n
				if n == "checksums.txt" {
					text = sums.String()
				}
				write(filepath.Join(dist, n), text)
				sum := sha256.Sum256([]byte(text))
				fmt.Fprintf(&sums, "%s  %s\n", hex.EncodeToString(sum[:]), n)
				assets = append(assets, fakeAsset{i + 1, n, "uploaded", len(text), new("sha256:" + hex.EncodeToString(sum[:]))})
			}
			if c.change != nil {
				assets = c.change(assets)
			}
			if c.spoil != nil {
				if err := c.spoil(dist); err != nil {
					t.Fatal(err)
				}
			}
			release := func(tag string) map[string]any {
				return map[string]any{"id": 7, "tag_name": tag, "draft": c.draft, "assets": assets}
			}
			releases := []any{release("v1.2.2")}
			if !c.noRelease {
				releases = append(releases, release("v1.2.3"))
			}
			if c.twoReleases {
				releases = append(releases, release("v1.2.3"))
			}
			list, err := json.Marshal(releases)
			if err != nil {
				t.Fatal(err)
			}
			if !c.noAnswer {
				write(filepath.Join(fake, "releases.json"), string(list))
			}
			tag := c.tagNames
			if tag == "" {
				tag = built
			}
			write(filepath.Join(fake, "tag.json"), `{"sha":"`+tag+`"}`)
			write(filepath.Join(dir, "bin", "gh"), fakeGH)

			run := func(args ...string) (string, []string, bool) {
				t.Helper()
				cmd := exec.Command("bash", append(append([]string{script}, args...), "dist")...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "FAKE="+fake, "TAG=v1.2.3", "SHA="+built, "GITHUB_REPOSITORY=o/r",
					"PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
				out, err := cmd.CombinedOutput()
				if cmd.ProcessState == nil {
					t.Fatal(err)
				}
				b, _ := os.ReadFile(filepath.Join(fake, "done"))
				done := strings.FieldsFunc(strings.ReplaceAll(string(b), "dist/", ""), func(r rune) bool { return r == '\n' })
				return string(out), done, err == nil
			}
			// A dry run comes to the same answer and does nothing.
			if out, done, ok := run("--dry-run"); ok == c.refused || len(done) != 0 || strings.Contains(out, "DELETE") {
				t.Errorf("dry run: passed %v, did %q\n%s", ok, done, out)
			}
			out, done, ok := run()
			if ok == c.refused || !strings.Contains(out, c.wantOut) {
				t.Errorf("passed %v, want %v and %q in\n%s", ok, !c.refused, c.wantOut, out)
			}
			// The command to delete a file is for one that broke off, not a whole one.
			if strings.Contains(out, "DELETE") != strings.Contains(c.wantOut, "assets/2") {
				t.Errorf("tells how to delete:\n%s", out)
			}
			if strings.Contains(out, "::warning::") != c.draft {
				t.Errorf("warning of a draft:\n%s", out)
			}
			if strings.Join(done, "\n") != strings.Join(c.wantDone, "\n") {
				t.Errorf("did\n%q, want\n%q\n%s", done, c.wantDone, out)
			}
		})
	}
}
