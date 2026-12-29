package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		code       int
		wantStdout string
		wantStderr string
	}{
		{"no args", nil, exitUsage, "", "usage: penciled"},
		{"help", []string{"help"}, exitOK, "usage: penciled", ""},
		{"--help", []string{"--help"}, exitOK, "usage: penciled", ""},
		{"-h", []string{"-h"}, exitOK, "usage: penciled", ""},
		{"version", []string{"version"}, exitOK, "penciled dev\n", ""},
		{"version extra arg", []string{"version", "x"}, exitUsage, "", "takes no arguments"},
		{"unknown", []string{"nope"}, exitUsage, "", `unknown command "nope"`},
		{"unknown flag", []string{"--bogus"}, exitUsage, "", "unknown command"},
		{"connect usage", []string{"connect", "outlook"}, exitUsage, "", "usage: penciled connect google"},
		{"sync usage", []string{"sync", "x"}, exitUsage, "", "usage: penciled sync"},
		{"init missing arg", []string{"init"}, exitUsage, "", "usage: penciled init"},
		{"slots missing arg", []string{"slots"}, exitUsage, "", "usage: penciled slots"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errb bytes.Buffer
			code := run(tt.args, &out, &errb)
			if code != tt.code {
				t.Errorf("exit = %d, want %d", code, tt.code)
			}
			checkOutput(t, "stdout", out.String(), tt.wantStdout)
			checkOutput(t, "stderr", errb.String(), tt.wantStderr)
		})
	}
}

func TestCLIInitAndCheck(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "shop")
	var out, errb bytes.Buffer
	if code := run([]string{"init", dir}, &out, &errb); code != exitOK {
		t.Fatalf("init exit = %d, stderr = %s", code, errb.String())
	}

	// Refuses non-empty dir.
	out.Reset()
	errb.Reset()
	if code := run([]string{"init", dir}, &out, &errb); code != exitError {
		t.Fatalf("second init exit = %d, want %d", code, exitError)
	}

	// check succeeds on initialized dir (both leading and trailing --data).
	out.Reset()
	errb.Reset()
	if code := run([]string{"--data", dir, "check"}, &out, &errb); code != exitOK {
		t.Fatalf("check exit = %d, stderr = %s", code, errb.String())
	}

	// Break a type file and verify check names file and key.
	broken := filepath.Join(dir, "types", "intro-call.toml")
	data, err := os.ReadFile(broken)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(data), `length = "30m"`, `length = "0m"`, 1)
	if err := os.WriteFile(broken, []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errb.Reset()
	if code := run([]string{"check", "--data", dir}, &out, &errb); code != exitError {
		t.Fatalf("check broken exit = %d, want %d", code, exitError)
	}
	if !strings.Contains(errb.String(), "types/intro-call.toml: length:") {
		t.Errorf("stderr = %q, want file and key", errb.String())
	}
}

func TestCLICheckBaseURLOriginOnly(t *testing.T) {
	// Reject path-based base_url in config.toml (plain and escaped).
	for _, rawURL := range []string{"https://example.com/book", "https://example.com/%2f"} {
		t.Run("file_"+rawURL, func(t *testing.T) {
			dir := fixtureCopy(t)
			cfgPath := filepath.Join(dir, "config.toml")
			data, err := os.ReadFile(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			updated := string(data) + "\n[server]\nbase_url = \"" + rawURL + "\"\n"
			if err := os.WriteFile(cfgPath, []byte(updated), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errb bytes.Buffer
			if code := run([]string{"check", "--data", dir}, &out, &errb); code != exitError {
				t.Fatalf("check exit = %d, want %d (stdout=%q stderr=%q)", code, exitError, out.String(), errb.String())
			}
			if !strings.Contains(errb.String(), "config.toml: server.base_url: must be an origin without a path") {
				t.Errorf("stderr = %q, want origin-without-path error", errb.String())
			}
		})
	}

	// Reject path-based PENCILED_BASE_URL (plain and escaped).
	for _, rawURL := range []string{"https://example.com/book", "https://example.com/%2f"} {
		t.Run("env_"+rawURL, func(t *testing.T) {
			dir := fixtureCopy(t)
			t.Setenv("PENCILED_BASE_URL", rawURL)
			var out, errb bytes.Buffer
			if code := run([]string{"check", "--data", dir}, &out, &errb); code != exitError {
				t.Fatalf("check exit = %d, want %d (stdout=%q stderr=%q)", code, exitError, out.String(), errb.String())
			}
			if !strings.Contains(errb.String(), "environment: PENCILED_BASE_URL: must be an origin without a path") {
				t.Errorf("stderr = %q, want PENCILED_BASE_URL origin-without-path error", errb.String())
			}
		})
	}

	// Accept origin with optional port via PENCILED_BASE_URL.
	t.Run("env_origin_with_port", func(t *testing.T) {
		dir := fixtureCopy(t)
		t.Setenv("PENCILED_BASE_URL", "https://book.example.com:8443")
		var out, errb bytes.Buffer
		if code := run([]string{"check", "--data", dir}, &out, &errb); code != exitOK {
			t.Fatalf("check exit = %d, want %d (stderr=%q)", code, exitOK, errb.String())
		}
	})
}

func TestCLITypesAndSlots(t *testing.T) {
	t.Setenv("PENCILED_DATA", fixtureCopy(t))

	// types --json
	var out, errb bytes.Buffer
	if code := run([]string{"types", "--json"}, &out, &errb); code != exitOK {
		t.Fatalf("types --json exit = %d, stderr = %s", code, errb.String())
	}
	var types []jsonEventType
	if err := json.Unmarshal(out.Bytes(), &types); err != nil {
		t.Fatalf("unmarshal types: %v\n%s", err, out.String())
	}
	if len(types) != 2 || types[0].Slug != "estimate-visit" || types[1].Slug != "intro-call" {
		t.Fatalf("unexpected types: %+v", types)
	}

	// slots estimate-visit --json across US spring-forward DST (2027-03-14)
	out.Reset()
	errb.Reset()
	args := []string{
		"slots", "estimate-visit",
		"--from", "2027-03-12",
		"--to", "2027-03-16",
		"--now", "2027-03-01T12:00:00Z",
		"--json",
	}
	if code := run(args, &out, &errb); code != exitOK {
		t.Fatalf("slots exit = %d, stderr = %s", code, errb.String())
	}
	var gotSlots []jsonSlot
	if err := json.Unmarshal(out.Bytes(), &gotSlots); err != nil {
		t.Fatalf("unmarshal slots: %v\n%s", err, out.String())
	}
	// Fri 3/12 (3 windows), Mon 3/15 (3 windows), Tue 3/16 (3 windows) = 9 windows.
	if len(gotSlots) != 9 {
		t.Fatalf("got %d slots, want 9", len(gotSlots))
	}
	// Fri 08:00 EST = 13:00Z; Mon 08:00 EDT = 12:00Z.
	if gotSlots[0].Start != "2027-03-12T13:00:00Z" || gotSlots[3].Start != "2027-03-15T12:00:00Z" {
		t.Errorf("DST shift mismatch: fri=%s mon=%s", gotSlots[0].Start, gotSlots[3].Start)
	}

	// Unknown event type exits 3.
	out.Reset()
	errb.Reset()
	if code := run([]string{"slots", "nope"}, &out, &errb); code != exitNotFound {
		t.Fatalf("slots nope exit = %d, want %d", code, exitNotFound)
	}

	// Empty slots JSON is [] never null.
	out.Reset()
	errb.Reset()
	if code := run([]string{"slots", "estimate-visit", "--from", "2027-03-13", "--to", "2027-03-14", "--now", "2027-03-01T12:00:00Z", "--json"}, &out, &errb); code != exitOK {
		t.Fatalf("empty slots exit = %d, stderr = %s", code, errb.String())
	}
	if strings.TrimSpace(out.String()) != "[]" {
		t.Errorf("empty slots JSON = %q, want []", out.String())
	}
}

// checkOutput requires got to contain want, or to be empty when want is empty.
func checkOutput(t *testing.T, stream, got, want string) {
	t.Helper()
	if want == "" && got != "" {
		t.Errorf("%s = %q, want empty", stream, got)
	}
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", stream, got, want)
	}
}

// fixtureCopy copies testdata/data into a temp folder, so commands that open
// the database never write into the repository.
func fixtureCopy(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "data"))); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestUsageListsEveryCommand(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := run([]string{"help"}, &out, &stderr); code != exitOK {
		t.Fatalf("help: exit %d: %s", code, stderr.String())
	}
	for _, cmd := range []string{
		"serve", "init", "types", "slots", "book", "bookings", "cancel", "reschedule",
		"connect google", "caldav test", "sync", "mail test", "day", "admin password",
		"tokens create", "tokens list", "tokens revoke", "mcp", "outbound status",
		"outbound pause", "outbound resume", "check", "healthcheck", "version", "help",
	} {
		if !strings.Contains(out.String(), "\n  "+cmd+" ") {
			t.Errorf("usage does not list %q", cmd)
		}
	}
}
