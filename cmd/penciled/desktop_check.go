package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/datalock"
)

// exitNotClear is desktop-check's own: start nothing, and show the sentence on
// standard error.
const exitNotClear = 75

const (
	sayInUse = "Penciled is already open on this computer. Use that window, or quit it and then press Retry."
	sayStuck = "Penciled's server from an earlier run is still using the Local workspace, and could not be stopped. " +
		"Restart the computer, then open Penciled again."
	sayOther = "Another Penciled server, which this app did not start, is using the Local workspace. " +
		"Stop it, then press Retry."
	sayUnsure = "Penciled could not find out what is using the Local workspace. If Penciled is open in another window, " +
		"quit it there, then press Retry. If that does not help, restart the computer."
)

// stillFinishing goes to standard error, on a line of its own, when a server of an
// earlier run takes long to finish. The app then says so to the owner.
const stillFinishing = "finishing"

// process is one running program, as far as the system tells.
type process struct {
	pid, parent int
	started     string // only ever compared, so that a reused number is noticed
	command     string // the program and its arguments; never print or log it
	parentName  string // the file name of the parent's program, "" when it is gone
	hasData     bool   // it has the database of the folder open
	dataUnknown bool   // the system did not say whether it has
}

// desktopCheck is what the desktop app asks before it starts its server: is
// the data folder free? A server that an earlier run of the app left behind,
// after a force quit or a crash, is stopped. One from v0.3.4 or older holds no
// lock, so the running programs are looked at too, and what they have open.
//
// A process is stopped only when all of this holds: its program is the server
// inside an installed Penciled app, it was started the way the app starts it,
// on this data folder, its app is gone, and its number and start time are still
// the ones that were looked at. Nothing else is ever touched.
type desktopCheck struct {
	dir     string
	list    func() ([]process, error)
	stop    func(p process, force bool)
	logf    func(format string, args ...any)
	waiting func() // called once, when a leftover server takes longer than notice
	notice  time.Duration
	gentle  time.Duration // to finish and stop: serve needs up to 45s, if the mail server does not answer
	forced  time.Duration // for one that was ended
	inUse   time.Duration // for another copy of the app that is just quitting
	between time.Duration
}

func newDesktopCheck(dir string, out, stderr io.Writer) *desktopCheck {
	return &desktopCheck{
		dir: dir, list: func() ([]process, error) { return dataProcesses(dir) }, stop: stopProcess,
		logf:    func(format string, args ...any) { fmt.Fprintf(out, "penciled: "+format+"\n", args...) },
		waiting: func() { fmt.Fprintln(stderr, stillFinishing) }, notice: 3 * time.Second,
		gentle: 50 * time.Second, forced: 5 * time.Second, inUse: 3 * time.Second, between: 200 * time.Millisecond,
	}
}

func cmdDesktopCheck(gf globalFlags, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("desktop-check", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.StringVar(&gf.dataDir, "data", gf.dataDir, "data folder")
	if pos, err := parseInterspersed(fs, args); err != nil || len(pos) != 0 {
		return exitUsage
	}
	if say := newDesktopCheck(config.DataDir(gf.dataDir), stdout, stderr).run(); say != "" {
		fmt.Fprintln(stderr, say)
		return exitNotClear
	}
	return exitOK
}

// run returns "" when a server may start, or the sentence that says why not.
func (c *desktopCheck) run() string {
	began := time.Now()
	asked := map[int]process{}
	forced, noticed := false, false
	for ; ; time.Sleep(c.between) {
		waited := time.Since(began)
		all, err := c.list()
		if err != nil {
			c.logf("the desktop app does not start its server: the running programs could not be read: %v", err)
			return sayUnsure
		}
		held, err := datalock.Held(c.dir)
		if err != nil {
			// serve says so in the log, and starts without a lock.
			held = false
		}

		var ours, open, other, unclear bool
		for _, p := range all {
			switch c.kind(p) {
			case leftoverServer:
				ours = true
				if was, ok := asked[p.pid]; !ok || was.started != p.started {
					if strings.HasSuffix(p.command, " --stop-with-app") {
						// It knows that its app is gone. Windows could only end it.
						c.logf("the server of an earlier run of the desktop app is still finishing (process %d); waiting for it", p.pid)
						asked[p.pid] = p
						break
					}
					c.logf("an earlier run of the desktop app left its server running (process %d); stopping it", p.pid)
					asked[p.pid] = p
					c.stop(p, false)
				} else if waited > c.gentle && !forced {
					c.logf("that server (process %d) did not stop when asked; ending it", p.pid)
					c.stop(p, true)
				}
			case openAppsServer:
				open = true
			case otherServer:
				other = true
			case unclearServer:
				unclear = true
			}
		}
		if ours && waited > c.notice && !noticed {
			noticed = true
			c.waiting()
		}
		if ours && waited > c.gentle {
			forced = true
		}
		switch {
		case other:
			c.logf("the desktop app does not start its server: one it did not start uses this data folder")
			return sayOther
		case !ours && !open && !unclear && !held:
			return ""
		case ours && waited > c.gentle+c.forced:
			c.logf("the desktop app does not start its server: one from an earlier run did not stop")
			return sayStuck
		case open && !ours && !unclear && waited > c.inUse:
			c.logf("the desktop app does not start its server: another copy of the app runs one")
			return sayInUse
		case !ours && waited > c.inUse:
			c.logf("the desktop app does not start its server: something uses this data folder, and it is not known what")
			return sayUnsure
		}
	}
}

type serverKind int

const (
	notOnThisFolder serverKind = iota
	leftoverServer             // the app started it, and that app is gone
	openAppsServer             // the app started it, and is still there
	unclearServer              // like the app's, but something else started it
	otherServer                // started in another way; never stopped, whatever it is
)

// appsArguments is how every released app starts its server, after the folder.
var appsArguments = regexp.MustCompile(`^ --addr 127\.0\.0\.1:\d+( --stop-with-app)?$`)

func (c *desktopCheck) kind(p process) serverKind {
	command := strings.ReplaceAll(p.command, `"`, "")
	if !strings.Contains(command+" ", " serve ") {
		return notOnThisFolder // another command; they all work beside a server
	}
	program, args, _ := strings.Cut(command, " serve ")
	program = strings.ReplaceAll(program, `\`, "/")
	name := strings.TrimSuffix(path.Base(program), ".exe")
	rest, ours := strings.CutPrefix(args, "--data "+c.dir)
	if !ours || name != "penciled" || !appsArguments.MatchString(rest) || !strings.HasSuffix(path.Dir(program), "/resources/bin") {
		switch {
		case p.hasData || c.namesFolder(command):
			return otherServer
		case p.dataUnknown:
			return unclearServer
		}
		return notOnThisFolder
	}
	switch {
	case isDesktopApp(p.parentName):
		return openAppsServer
	case p.parent == 1, p.parentName == "", p.parentName == "systemd":
		return leftoverServer // the system took it over
	}
	return unclearServer
}

// namesFolder reports whether a server started by hand was given this folder,
// before or after the word serve.
func (c *desktopCheck) namesFolder(command string) bool {
	for _, flag := range []string{"--data ", "--data=", "-data ", "-data="} {
		if _, after, ok := strings.Cut(command, " "+flag+c.dir); ok && (after == "" || after[0] == ' ') {
			return true
		}
	}
	return false
}

// isDesktopApp knows the app by its program's name, which Linux cuts to 15
// characters.
func isDesktopApp(name string) bool {
	name = strings.TrimSuffix(name, ".exe")
	return name == "penciled-desktop" || name == "penciled-desktop"[:15]
}

// dataProcesses lists the programs called penciled, and which of them have the
// database of dir open. That finds a server however it was given the folder:
// by a relative name, by PENCILED_DATA, or by where it was started.
func dataProcesses(dir string) ([]process, error) {
	all, err := penciledProcesses()
	db := filepath.Join(dir, "penciled.db")
	if _, statErr := os.Stat(db); err != nil || len(all) == 0 || errors.Is(statErr, os.ErrNotExist) {
		return all, err
	}
	pids := make([]int, len(all))
	for i, p := range all {
		pids[i] = p.pid
	}
	users, err := usersOf(db, pids)
	for i := range all {
		all[i].hasData = users[all[i].pid]
		all[i].dataUnknown = err != nil
	}
	return all, nil
}

// stopProcess asks a server to stop, or ends it, if it is still the one that
// was looked at.
func stopProcess(p process, force bool) {
	now, err := penciledProcesses()
	if err != nil {
		return
	}
	for _, q := range now {
		if q.pid == p.pid && q.started == p.started && q.command == p.command {
			signalStop(p.pid, force)
		}
	}
}
