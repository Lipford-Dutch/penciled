package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/datalock"
)

const (
	macDir = "/Users/ann/Library/Application Support/com.lipforddutch.penciled"
	macApp = "/Applications/Penciled.app/Contents/Resources/resources/bin/penciled"
	secret = "--token=pen_v1_secret"
)

func TestDesktopCheckKnowsWhoseServerItIs(t *testing.T) {
	ours := " serve --data " + macDir + " --addr 127.0.0.1:40533"
	winDir := `C:\Users\Ann Lee\AppData\Roaming\com.lipforddutch.penciled`
	winApp := `C:\Users\Ann Lee\AppData\Local\Penciled\resources\bin\penciled.exe`
	for _, tc := range []struct {
		name string
		dir  string
		p    process
		want serverKind
	}{
		{"left by v0.3.4", macDir, process{parent: 1, parentName: "launchd", command: macApp + ours}, leftoverServer},
		{"left by this version", macDir, process{parent: 1, command: macApp + ours + " --stop-with-app"}, leftoverServer},
		{"left on Linux", macDir, process{parent: 1197, parentName: "systemd", command: "/usr/lib/Penciled/resources/bin/penciled" + ours}, leftoverServer},
		{"left on Windows", winDir, process{parent: 77, command: `"` + winApp + `" serve --data "` + winDir + `" --addr 127.0.0.1:40533`}, leftoverServer},
		{"left on Windows, long path", winDir, process{parent: 77, command: `"\\?\` + winApp + `" serve --data "` + winDir + `" --addr 127.0.0.1:40533`}, leftoverServer},

		{"of an open app", macDir, process{parent: 50, parentName: "penciled-desktop", command: macApp + ours}, openAppsServer},
		{"of an open app, as Linux cuts the name", macDir, process{parent: 50, parentName: "penciled-deskto", command: macApp + ours}, openAppsServer},
		{"of an app that is process 1", macDir, process{parent: 1, parentName: "penciled-desktop", command: macApp + ours}, openAppsServer},
		{"of an open app on Windows", winDir, process{parent: 77, parentName: "penciled-desktop.exe", command: `"` + winApp + `" serve --data "` + winDir + `" --addr 127.0.0.1:1`}, openAppsServer},

		{"started from a shell the same way", macDir, process{parent: 50, parentName: "bash", command: macApp + ours}, unclearServer},
		{"another program file", macDir, process{parent: 1, command: "/usr/local/bin/penciled" + ours}, otherServer},
		{"other arguments", macDir, process{parent: 1, command: macApp + ours + " --restore"}, otherServer},
		{"by hand on this folder", macDir, process{parent: 1, command: "./penciled serve --data=" + macDir}, otherServer},

		{"another folder", macDir, process{parent: 1, command: macApp + " serve --data /srv/data --addr 127.0.0.1:1"}, notOnThisFolder},
		{"a folder with a longer name", macDir, process{parent: 1, command: macApp + " serve --data " + macDir + "-old --addr 127.0.0.1:1"}, notOnThisFolder},
		{"by hand, no folder named", macDir, process{parent: 1, command: "./penciled serve"}, notOnThisFolder},
		{"an assistant", macDir, process{parent: 60, command: macApp + " mcp --data " + macDir}, notOnThisFolder},
		{"another program, never stopped", macDir, process{parent: 1, command: "/x/resources/bin/other" + ours}, otherServer},
		{"by hand, folder before serve", macDir, process{parent: 50, command: "./penciled --data " + macDir + " serve"}, otherServer},
		{"by hand, folder before serve and more after", macDir, process{parent: 50, command: "./penciled --data " + macDir + " serve --restore"}, otherServer},
		{"by hand, no folder named, but it has the data", macDir, process{parent: 50, command: "./penciled serve", hasData: true}, otherServer},
		{"by hand, relative folder", macDir, process{parent: 50, command: "./penciled serve --data .", hasData: true}, otherServer},
		{"by hand, the system does not say", macDir, process{parent: 50, command: "./penciled serve", dataUnknown: true}, unclearServer},
		{"an assistant that has the data", macDir, process{parent: 60, command: macApp + " mcp", hasData: true}, notOnThisFolder},
	} {
		if got := (&desktopCheck{dir: tc.dir}).kind(tc.p); got != tc.want {
			t.Errorf("%s: kind %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestDesktopCheckStopsOnlyALeftoverServer(t *testing.T) {
	left := process{pid: 10, parent: 1, started: "a", command: macApp + " serve --data " + macDir + " --addr 127.0.0.1:1"}
	finishing := left
	finishing.command += " --stop-with-app"
	open := process{pid: 11, parent: 50, started: "a", parentName: "penciled-desktop", command: left.command}
	unclear := process{pid: 12, parent: 50, started: "a", parentName: "bash", command: left.command}
	byHand := process{pid: 13, parent: 50, started: "a", command: "penciled serve --data " + macDir + " " + secret}
	for _, tc := range []struct {
		name    string
		running []process
		listErr error
		ignores string // what the leftover server does not react to
		locked  bool
		say     string
		stops   string
	}{
		{name: "nothing runs"},
		{name: "one left", running: []process{left}, stops: "ask 10"},
		{name: "one left that must be ended", running: []process{left}, ignores: "ask", stops: "ask 10, end 10"},
		{name: "one of this version that must be ended", running: []process{finishing}, stops: "end 10"},
		{name: "one left that stays", running: []process{left}, ignores: "ask end", say: sayStuck, stops: "ask 10, end 10"},
		{name: "an open app", running: []process{open}, say: sayInUse},
		{name: "one left and an open app", running: []process{left, open}, say: sayInUse, stops: "ask 10"},
		{name: "started in an unknown way", running: []process{unclear}, say: sayUnsure},
		{name: "one by hand", running: []process{byHand}, say: sayOther},
		{name: "one by hand and one left", running: []process{byHand, left}, say: sayOther, stops: "ask 10"},
		{name: "locked by something not seen", locked: true, say: sayUnsure},
		{name: "the system does not say", listErr: errors.New("no answer"), say: sayUnsure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The folder of the check is a real one, for the lock.
			dir := t.TempDir()
			if tc.locked {
				release, err := datalock.Take(dir, 0)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			var running []process
			for _, p := range tc.running {
				p.command = strings.ReplaceAll(p.command, macDir, dir)
				running = append(running, p)
			}
			var out bytes.Buffer
			var stops []string
			var note bytes.Buffer
			c := newDesktopCheck(dir, &out, &note)
			c.notice = 30 * time.Millisecond
			c.gentle, c.forced, c.inUse, c.between = 60*time.Millisecond, 60*time.Millisecond, 60*time.Millisecond, 5*time.Millisecond
			c.list = func() ([]process, error) { return running, tc.listErr }
			c.stop = func(p process, force bool) {
				how := "ask"
				if force {
					how = "end"
				}
				if s := fmt.Sprintf("%s %d", how, p.pid); len(stops) == 0 || stops[len(stops)-1] != s {
					stops = append(stops, s)
				}
				if !strings.Contains(tc.ignores, how) {
					var rest []process
					for _, q := range running {
						if q.pid != p.pid {
							rest = append(rest, q)
						}
					}
					running = rest
				}
			}
			if say := c.run(); say != tc.say {
				t.Errorf("says %q, want %q", say, tc.say)
			}
			slow := strings.Contains(tc.stops, "end") // the leftover took its whole time
			if got := note.String(); (slow && got != stillFinishing+"\n") || (!slow && got != "") {
				t.Errorf("told the app %q, slow: %v", got, slow)
			}
			if got := strings.Join(stops, ", "); got != tc.stops {
				t.Errorf("stopped %q, want %q", got, tc.stops)
			}
			if tc.say != "" && out.Len() == 0 {
				t.Error("the log has no reason")
			}
			for _, private := range []string{secret, "serve --data", "resources/bin"} {
				if strings.Contains(out.String(), private) {
					t.Errorf("the log has a command line: %s", out.String())
				}
			}
		})
	}
}

func TestSecondServeOnAFolderIsRefused(t *testing.T) {
	dir := fixtureCopy(t)
	release, err := datalock.Take(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	was := lockWait
	lockWait = 0
	defer func() { lockWait = was }()
	err = serveWithRestore(context.Background(), "127.0.0.1:0", dir, false, nil, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "already using the data folder "+dir) {
		t.Fatalf("err %v", err)
	}
	// Every other command goes on beside a server.
	for _, args := range [][]string{{"check"}, {"types"}, {"bookings"}, {"day"}, {"outbound", "status"}, {"tokens", "list"}} {
		if code := run(append(args, "--data", dir), io.Discard, io.Discard); code != exitOK {
			t.Errorf("%v beside a server: exit %d", args, code)
		}
	}
}

func TestServeStopsWhenTheAppIsGone(t *testing.T) {
	dir := fixtureCopy(t)
	in, app := io.Pipe()
	var log bytes.Buffer
	ctx := untilClosed(context.Background(), in, &log)
	ready, done := make(chan string, 1), make(chan error, 1)
	go func() {
		done <- serveWithRestore(ctx, "127.0.0.1:0", dir, false, nil, io.Discard, func(addr string) { ready <- addr })
	}()
	var addr string
	select {
	case addr = <-ready:
	case err := <-done:
		t.Fatal(err)
	}
	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	app.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("still running after the app was gone")
	}
	if held, err := datalock.Held(dir); held || err != nil {
		t.Errorf("the folder is held: %v, %v", held, err)
	}
	if !strings.Contains(log.String(), "the desktop app is gone") {
		t.Errorf("log %q", log.String())
	}
}
