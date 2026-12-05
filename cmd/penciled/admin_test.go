package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/admin"
	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

func TestCmdAdminPassword(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	now := time.Now().UTC()
	if err := st.CreateAdminSession(context.Background(), "existing-session-hash", now, now.Add(time.Hour)); err != nil {
		t.Fatalf("CreateAdminSession: %v", err)
	}
	st.Close()

	prev := adminPasswordReader
	t.Cleanup(func() { adminPasswordReader = prev })

	// Too short password refused.
	adminPasswordReader = strings.NewReader("short\n")
	var out, errBuf bytes.Buffer
	if code := run([]string{"admin", "password", "--data", dir}, &out, &errBuf); code != exitError {
		t.Fatalf("short password: exit %d, want %d", code, exitError)
	}

	// Valid piped password succeeds and clears sessions.
	adminPasswordReader = strings.NewReader("correct-horse-battery\ncorrect-horse-battery\n")
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"admin", "password", "--data", dir}, &out, &errBuf); code != exitOK {
		t.Fatalf("valid password: exit %d, stderr=%s", code, errBuf.String())
	}

	ok, err := admin.CheckPassword(dir, "correct-horse-battery")
	if err != nil || !ok {
		t.Fatalf("CheckPassword = %v, %v; want true, nil", ok, err)
	}
	st2, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()
	if _, err := st2.AdminSession(context.Background(), "existing-session-hash"); err == nil {
		t.Fatal("existing session should have been cleared by admin password")
	}
}

func TestServeStartupLogWithSetupCodeAndSessionSweep(t *testing.T) {
	dir := t.TempDir()
	if err := config.Init(dir); err != nil {
		t.Fatalf("Init: %v", err)
	}
	// Seed an expired admin session to verify serve sweeps it on startup.
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	now := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	if err := st.CreateAdminSession(context.Background(), "expired-sess", now.Add(-48*time.Hour), now.Add(-time.Hour)); err != nil {
		t.Fatalf("CreateAdminSession: %v", err)
	}
	st.Close()

	t.Setenv("PENCILED_SETUP_CODE", "my-setup-code")
	ctx, cancel := context.WithCancel(context.Background())
	var stderr bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- serve(ctx, "127.0.0.1:0", dir, func() time.Time { return now }, &stderr, func(string) {
			cancel()
		})
	}()
	if err := <-done; err != nil {
		t.Fatalf("serve: %v", err)
	}
	logOut := stderr.String()
	if !strings.Contains(logOut, "requires PENCILED_SETUP_CODE") {
		t.Fatalf("startup log with PENCILED_SETUP_CODE set: %q", logOut)
	}
	if strings.Contains(logOut, "set PENCILED_SETUP_CODE") {
		t.Fatalf("startup log should not tell user to set PENCILED_SETUP_CODE when already set: %q", logOut)
	}

	st2, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer st2.Close()
	if _, err := st2.AdminSession(context.Background(), "expired-sess"); err == nil {
		t.Fatal("expired session was not swept at serve startup")
	}
}

// Where typing cannot be hidden (no stty, as in the Docker image), the
// prompt refuses to read a password and says how to pipe one in.
func TestTTYPasswordRefusesWhenEchoCannotBeHidden(t *testing.T) {
	old := setEcho
	defer func() { setEcho = old }()
	calls := 0
	setEcho = func(bool) error { calls++; return errors.New("exec: \"stty\": executable file not found in $PATH") }
	var prompt bytes.Buffer
	pw, err := readTTYPassword(&prompt)
	if err == nil || pw != "" || !strings.Contains(err.Error(), "standard input") {
		t.Fatalf("readTTYPassword = %q, %v", pw, err)
	}
	if prompt.Len() != 0 || calls != 1 {
		t.Errorf("prompted %q after %d echo calls; want no prompt", prompt.String(), calls)
	}
}
