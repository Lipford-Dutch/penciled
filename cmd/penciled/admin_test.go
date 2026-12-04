package main

import (
	"bytes"
	"context"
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
