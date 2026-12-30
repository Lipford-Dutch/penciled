package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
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

// A server started by hand is seen however it was given the folder, and is
// left alone.
func TestDesktopCheckSeesAServerStartedByHand(t *testing.T) {
	name := "penciled"
	if filepath.Separator == '\\' {
		name += ".exe"
	}
	server := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", server, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, tc := range []struct {
		name, cwd, env string
		args           []string
	}{
		{name: "before serve", args: []string{"--data", "DIR", "serve"}},
		{name: "relative", cwd: "DIR", args: []string{"serve", "--data", "."}},
		{name: "environment", env: "DIR", args: []string{"serve"}},
		{name: "default", cwd: "PARENT", args: []string{"serve"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			dir := filepath.Join(parent, "data")
			if err := os.CopyFS(dir, os.DirFS("../../testdata/data")); err != nil {
				t.Fatal(err)
			}
			real := strings.NewReplacer("DIR", dir, "PARENT", parent)
			var args []string
			for _, a := range tc.args {
				args = append(args, real.Replace(a))
			}
			cmd := exec.Command(server, append(args, "--addr", "127.0.0.1:0")...)
			cmd.Dir, cmd.Env = real.Replace(tc.cwd), append(os.Environ(), "PENCILED_DATA="+real.Replace(tc.env))
			log, err := cmd.StderrPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
			for lines := bufio.NewScanner(log); ; {
				if !lines.Scan() {
					t.Fatal("the server did not start")
				}
				if strings.Contains(lines.Text(), "listening on") {
					break
				}
			}
			go func() { _, _ = io.Copy(io.Discard, log) }()

			// v0.3.4 holds no lock, so what it has open must be enough.
			all, err := dataProcesses(dir)
			if err != nil {
				t.Fatal(err)
			}
			kind := notOnThisFolder
			for _, p := range all {
				if p.pid == cmd.Process.Pid {
					kind = (&desktopCheck{dir: dir}).kind(p)
				}
			}
			if kind != otherServer {
				t.Errorf("kind %d, want %d", kind, otherServer)
			}
			if all, err = dataProcesses(t.TempDir()); err != nil {
				t.Fatal(err)
			}
			for _, p := range all {
				if p.pid == cmd.Process.Pid && p.hasData {
					t.Error("it has another folder open")
				}
			}
			out, _ := exec.Command(server, "desktop-check", "--data", dir).CombinedOutput()
			if !strings.Contains(string(out), sayOther) {
				t.Errorf("says %s", out)
			}
			if err := cmd.Process.Signal(syscall.Signal(0)); err != nil && filepath.Separator == '/' {
				t.Errorf("the server was stopped: %v", err)
			}
		})
	}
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
