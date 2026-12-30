package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// createNoWindow is CREATE_NO_WINDOW: the app has no console, so without it a
// black window would open for a moment.
const createNoWindow = 0x08000000

// commandLines asks for what a program was started with. It takes a second or
// more, so it is only asked when another penciled.exe runs.
const commandLines = `$ErrorActionPreference = "Stop"; [Console]::OutputEncoding = [Text.Encoding]::UTF8; ` +
	`Get-CimInstance Win32_Process -Filter "Name='penciled.exe'" | ` +
	`ForEach-Object { "{0}|{1}|{2}" -f $_.ProcessId, $_.CreationDate.ToUniversalTime().Ticks, $_.CommandLine }`

// penciledProcesses lists the running programs called penciled.exe, but not
// this one.
func penciledProcesses() ([]process, error) {
	names, parents, err := programNames()
	if err != nil {
		return nil, err
	}
	other := false
	for pid, name := range names {
		other = other || (pid != os.Getpid() && strings.EqualFold(name, "penciled.exe"))
	}
	if !other {
		return nil, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	powershell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive", "-Command", commandLines)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	raw, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("powershell: %w", err)
	}
	var out []process
	for line := range strings.Lines(string(raw)) {
		f := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(f) != 3 {
			continue
		}
		pid, err := strconv.Atoi(strings.TrimPrefix(f[0], "\ufeff"))
		if err != nil || pid == os.Getpid() {
			continue
		}
		p := process{pid: pid, parent: parents[pid], started: f[1], command: f[2]}
		// The number of a parent that is gone stays, and can be another
		// program's by now. So only the app itself counts as still there.
		if name := strings.ToLower(names[p.parent]); isDesktopApp(name) {
			p.parentName = name
		}
		out = append(out, p)
	}
	return out, nil
}

// programNames gives the file name and the parent of every process.
func programNames() (names map[int]string, parents map[int]int, err error) {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("list of processes: %w", err)
	}
	defer syscall.CloseHandle(snap)
	names, parents = map[int]string{}, map[int]int{}
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		pid := int(e.ProcessID)
		names[pid], parents[pid] = syscall.UTF16ToString(e.ExeFile[:]), int(e.ParentProcessID)
	}
	if len(names) == 0 {
		return nil, nil, fmt.Errorf("list of processes: %w", err)
	}
	return names, parents, nil
}

// signalStop ends the process: Windows has no way to ask one without a window.
func signalStop(pid int, _ bool) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}

// rmProcessInfo is RM_PROCESS_INFO of the Restart Manager.
type rmProcessInfo struct {
	pid         uint32
	started     syscall.Filetime
	appName     [256]uint16
	serviceName [64]uint16
	appType     uint32
	status      uint32
	session     uint32
	restartable int32
}

// usersOf tells which processes have the file open. It asks the Restart
// Manager, which installers use to find who holds a file. Nothing is restarted.
func usersOf(file string, _ []int) (map[int]bool, error) {
	name, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return nil, err
	}
	dll := syscall.NewLazyDLL(filepath.Join(os.Getenv("SystemRoot"), "System32", "rstrtmgr.dll"))
	call := func(what string, args ...uintptr) error {
		proc := dll.NewProc(what)
		if err := proc.Find(); err != nil {
			return err
		}
		if code, _, _ := proc.Call(args...); code != 0 {
			return fmt.Errorf("%s: %w", what, syscall.Errno(code))
		}
		return nil
	}
	var session uint32
	var key [33]uint16
	if err := call("RmStartSession", uintptr(unsafe.Pointer(&session)), 0, uintptr(unsafe.Pointer(&key[0]))); err != nil {
		return nil, err
	}
	defer func() { _ = call("RmEndSession", uintptr(session)) }()
	if err := call("RmRegisterResources", uintptr(session), 1, uintptr(unsafe.Pointer(&name)), 0, 0, 0, 0); err != nil {
		return nil, err
	}
	infos := make([]rmProcessInfo, 64) // more than ever have the file open
	needed, n, reasons := uint32(0), uint32(len(infos)), uint32(0)
	if err := call("RmGetList", uintptr(session), uintptr(unsafe.Pointer(&needed)), uintptr(unsafe.Pointer(&n)),
		uintptr(unsafe.Pointer(&infos[0])), uintptr(unsafe.Pointer(&reasons))); err != nil {
		return nil, err
	}
	users := map[int]bool{}
	for _, p := range infos[:n] {
		users[int(p.pid)] = true
	}
	return users, nil
}
