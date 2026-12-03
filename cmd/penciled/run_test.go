package main

import (
	"bytes"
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
		{"slots planned", []string{"slots", "intro-call"}, exitError, "", "slots: not implemented yet"},
		{"serve planned", []string{"serve"}, exitError, "", "serve: not implemented yet"},
		{"connect planned", []string{"connect", "google"}, exitError, "", "connect: not implemented yet"},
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

func TestUsageListsEveryCommand(t *testing.T) {
	for cmd := range planned {
		if !strings.Contains(usage, "\n  "+cmd) {
			t.Errorf("usage does not list %q", cmd)
		}
	}
}
