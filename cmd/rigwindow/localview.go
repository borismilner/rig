package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"fyne.io/systray"
)

// localViewCommand is the one program the "My digest" row runs: the d2d
// local view (Boris, 2026-12-02: "Should be accessible from the rig
// system-tray"). The path is fixed and built from the home directory, and
// the command is started from an argument list with no shell, so nothing a
// caller supplies reaches it. rig backlog 0019 replaces this row with a
// tray entry a program declares.
func localViewCommand() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	p := filepath.Join(home, ".local", "bin", "d2d-view")
	if st, err := os.Stat(p); err != nil || st.IsDir() {
		return p, false
	}
	return p, true
}

// addLocalViewMenu adds the row and starts its click handler. The click
// re-reads the file each time, so a command installed after the tray
// started still works; a missing one is said on stderr, not hidden.
func addLocalViewMenu() {
	item := systray.AddMenuItem("Open my digest (d2d)", "Render the latest digest and my-space and open it in the browser")
	go func() {
		for range item.ClickedCh {
			p, ok := localViewCommand()
			if !ok {
				fmt.Fprintln(os.Stderr, "rigwindow: d2d-view not found at "+p)
				continue
			}
			cmd := exec.Command(p)
			if err := cmd.Start(); err != nil {
				fmt.Fprintln(os.Stderr, "rigwindow: d2d-view: "+err.Error())
				continue
			}
			go func() { _ = cmd.Wait() }()
		}
	}()
}
