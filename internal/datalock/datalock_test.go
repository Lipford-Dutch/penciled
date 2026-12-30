package datalock

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestMain lets the test run itself as another process that holds the lock.
func TestMain(m *testing.M) {
	if dir := os.Getenv("DATALOCK_HOLD"); dir != "" {
		if _, err := Take(dir, 0); err != nil {
			os.Exit(1)
		}
		os.Stdout.WriteString("held\n")
		time.Sleep(time.Minute)
	}
	os.Exit(m.Run())
}

func TestOnlyOneHasTheFolderUntilItIsReleased(t *testing.T) {
	dir := t.TempDir()
	if held, err := Held(dir); held || err != nil {
		t.Fatalf("new folder: held %v, %v", held, err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatal("asking made a file")
	}
	release, err := Take(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Take(dir, 0); !errors.Is(err, ErrHeld) {
		t.Fatalf("second: %v, want ErrHeld", err)
	}
	if held, err := Held(dir); !held || err != nil {
		t.Fatalf("held %v, %v", held, err)
	}
	// One that is just stopping is waited for.
	time.AfterFunc(200*time.Millisecond, release)
	again, err := Take(dir, 5*time.Second)
	if err != nil {
		t.Fatalf("after the release: %v", err)
	}
	again()
}

func TestAKilledProcessLeavesNoLock(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "DATALOCK_HOLD="+dir)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the other process said %q, %v", line, err)
	}
	if _, err := Take(dir, 0); !errors.Is(err, ErrHeld) {
		t.Fatalf("while it runs: %v, want ErrHeld", err)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if _, err := os.Stat(filepath.Join(dir, FileName)); err != nil {
		t.Fatalf("the file: %v", err)
	}
	release, err := Take(dir, 5*time.Second)
	if err != nil {
		t.Fatalf("after it was killed: %v", err)
	}
	release()
}

func TestAFolderThatCannotBeLockedIsNotHeld(t *testing.T) {
	if _, err := Take(filepath.Join(t.TempDir(), "gone"), 0); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("err %v, want another error than ErrHeld", err)
	}
}
