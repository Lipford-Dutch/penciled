//go:build !linux && !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"time"
)

// penciledProcesses lists the running programs called penciled, but not this
// one. ps is asked by its full path: an app's search path may not have it.
func penciledProcesses() ([]process, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ps := func(columns string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "/bin/ps", "-axww", "-o", columns)
		// UTF-8, or ps spells out every letter outside ASCII in another way.
		cmd.Env = append(os.Environ(), "LC_ALL=en_US.UTF-8")
		return cmd.Output()
	}
	names, err := ps("pid=,comm=")
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	commands, err := ps("pid=,ppid=,stat=,lstart=,command=")
	if err != nil {
		return nil, fmt.Errorf("ps: %w", err)
	}
	return parsePS(string(names), string(commands), os.Getpid())
}

// usersOf tells which of the processes have the file open.
func usersOf(file string, pids []int) (map[int]bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	list := make([]string, len(pids))
	for i, pid := range pids {
		list[i] = strconv.Itoa(pid)
	}
	var out, problem strings.Builder
	cmd := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nPw", "-a", "-p", strings.Join(list, ","), "-F", "p", "--", file)
	cmd.Stdout, cmd.Stderr = &out, &problem
	// It ends with 1 and says nothing when none of them has the file open, and
	// also when one of them is gone.
	var ended *exec.ExitError
	if err := cmd.Run(); err != nil && (!errors.As(err, &ended) || ctx.Err() != nil || problem.Len() > 0) {
		return nil, fmt.Errorf("lsof: %w", err)
	}
	users := map[int]bool{}
	for line := range strings.Lines(out.String()) {
		if pid, err := strconv.Atoi(strings.TrimPrefix(strings.TrimSpace(line), "p")); err == nil {
			users[pid] = true
		}
	}
	return users, nil
}

func parsePS(names, commands string, self int) ([]process, error) {
	name := map[int]string{}
	for line := range strings.Lines(names) {
		pid, program, _ := strings.Cut(strings.TrimSpace(line), " ")
		if n, err := strconv.Atoi(pid); err == nil {
			name[n] = path.Base(strings.TrimSpace(program))
		}
	}
	if len(name) == 0 {
		return nil, fmt.Errorf("ps named no program")
	}
	var out []process
	for line := range strings.Lines(commands) {
		// pid, parent, state, five words of start time; the rest is the command.
		var head [8]string
		rest := strings.TrimRight(line, "\n")
		for i := range head {
			head[i], rest, _ = strings.Cut(strings.TrimLeft(rest, " "), " ")
		}
		pid, err1 := strconv.Atoi(head[0])
		parent, err2 := strconv.Atoi(head[1])
		if err1 != nil || err2 != nil || pid == self || name[pid] != "penciled" || strings.HasPrefix(head[2], "Z") {
			continue
		}
		out = append(out, process{
			pid: pid, parent: parent, started: strings.Join(head[3:], " "),
			command: strings.TrimSpace(rest), parentName: name[parent],
		})
	}
	return out, nil
}
