package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// penciledProcesses lists the running programs called penciled, but not this one.
func penciledProcesses() ([]process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var out []process
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		name, parent, started, ok := procStat(pid)
		if !ok || name != "penciled" {
			continue
		}
		// The program as the system knows it, not as it calls itself. Gone, or
		// another person's process: nothing to say about it.
		program, err := os.Readlink(filepath.Join("/proc", e.Name(), "exe"))
		if err != nil {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil {
			continue
		}
		_, args, _ := strings.Cut(strings.TrimRight(string(raw), "\x00"), "\x00")
		parentName, _, _, _ := procStat(parent)
		out = append(out, process{
			pid: pid, parent: parent, started: started, parentName: parentName,
			command: strings.TrimSuffix(program, " (deleted)") + " " + strings.ReplaceAll(args, "\x00", " "),
		})
	}
	return out, nil
}

// procStat reads the name, the parent and the start time from /proc/<pid>/stat.
// The name is in brackets and can hold anything.
func procStat(pid int) (name string, parent int, started string, ok bool) {
	raw, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return "", 0, "", false
	}
	s := string(raw)
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return "", 0, "", false
	}
	f := strings.Fields(s[end+1:]) // from field 3, the state
	if len(f) < 20 || f[0] == "Z" || f[0] == "X" {
		return "", 0, "", false
	}
	parent, err = strconv.Atoi(f[1])
	return s[open+1 : end], parent, f[19], err == nil
}

// usersOf tells which of the processes have the file open.
func usersOf(file string, pids []int) (map[int]bool, error) {
	want, err := os.Stat(file)
	if err != nil {
		return nil, err
	}
	users := map[int]bool{}
	for _, pid := range pids {
		dir := filepath.Join("/proc", strconv.Itoa(pid), "fd")
		fds, err := os.ReadDir(dir)
		if err != nil {
			continue // gone by now
		}
		for _, fd := range fds {
			if got, err := os.Stat(filepath.Join(dir, fd.Name())); err == nil && os.SameFile(got, want) {
				users[pid] = true
			}
		}
	}
	return users, nil
}
