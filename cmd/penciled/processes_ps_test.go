//go:build !linux && !windows

package main

import "testing"

func TestReadsPS(t *testing.T) {
	names := `    1 /sbin/launchd
  501 /Applications/Penciled.app/Contents/MacOS/penciled-desktop
  502 /Applications/Penciled.app/Contents/Resources/resources/bin/penciled
  503 /Applications/Penciled.app/Contents/Resources/resources/bin/penciled
  504 /usr/bin/vim
`
	commands := `    1     0 Ss   Wed Dec 30 08:00:00 2026     /sbin/launchd
  502   501 S    Wed Dec 30 09:01:02 2026     /Applications/Penciled.app/x/penciled serve --data /Users/ann/Application Support/p
  503     1 Z    Wed Dec 30 09:01:02 2026     (penciled)
  504     1 S    Wed Dec 30 09:01:02 2026     vim penciled serve
`
	got, err := parsePS(names, commands, 999)
	want := process{pid: 502, parent: 501, started: "Wed Dec 30 09:01:02 2026", parentName: "penciled-desktop",
		command: "/Applications/Penciled.app/x/penciled serve --data /Users/ann/Application Support/p"}
	if err != nil || len(got) != 1 || got[0] != want {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := parsePS("", "", 999); err == nil {
		t.Error("no answer must be an error")
	}
	if _, err := penciledProcesses(); err != nil {
		t.Errorf("this computer: %v", err)
	}
}
