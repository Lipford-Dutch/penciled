package main

import (
	"bytes"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestStartServerAndExit is not a test: it is the app that is force quit in
// the test below. It starts a server and ends without stopping it.
func TestStartServerAndExit(t *testing.T) {
	server := os.Getenv("LEFTOVER_SERVER")
	if server == "" {
		t.Skip("only for TestDesktopCheckStopsARealLeftoverServer")
	}
	cmd := exec.Command(server, "serve", "--data", os.Getenv("LEFTOVER_DATA"), "--addr", os.Getenv("LEFTOVER_ADDR"))
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

// The whole of it with real processes, as this system lists them. The server
// is started without --stop-with-app, as v0.3.4 and older start it.
func TestDesktopCheckStopsARealLeftoverServer(t *testing.T) {
	server := filepath.Join(t.TempDir(), "Penciled Ü", "resources", "bin", "penciled")
	if filepath.Separator == '\\' {
		server += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", server, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	dir := filepath.Join(t.TempDir(), "Müller data")
	if err := os.CopyFS(dir, os.DirFS("../../testdata/data")); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	answers := func() bool {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}

	app := exec.Command(os.Args[0], "-test.run=^TestStartServerAndExit$")
	app.Env = append(os.Environ(), "LEFTOVER_SERVER="+server, "LEFTOVER_DATA="+dir, "LEFTOVER_ADDR="+addr)
	if err := app.Run(); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); !answers(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the leftover server did not start")
		}
	}

	check := func(dir string) (string, string) {
		var out, say bytes.Buffer
		cmd := exec.Command(server, "desktop-check", "--data", dir)
		cmd.Stdout, cmd.Stderr = &out, &say
		_ = cmd.Run()
		return strings.TrimSpace(say.String()), out.String()
	}
	defer func() { // whatever went wrong, leave nothing running
		if all, _ := penciledProcesses(); answers() {
			for _, p := range all {
				if strings.Contains(p.command, dir) {
					signalStop(p.pid, true)
				}
			}
		}
	}()
	if say, log := check(t.TempDir()); say != "" || !answers() {
		t.Fatalf("for another folder: %q, still running: %v, log:\n%s", say, answers(), log)
	}
	say, log := check(dir)
	if say != "" || answers() {
		t.Fatalf("says %q, still running: %v, log:\n%s", say, answers(), log)
	}
	if !strings.Contains(log, "left its server running") || strings.Contains(log, addr) {
		t.Errorf("log:\n%s", log)
	}
}
