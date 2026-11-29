package web

import (
	"os/exec"

	"github.com/NONERUN/zapman/internal/tools/command"
)

// OpenNotepad starts Notepad with the file at path and does not wait for
// it. The app runs elevated, thus Notepad can save the system hosts file.
func OpenNotepad(path string) error {
	cmd := exec.Command(command.System32("notepad.exe"), path) //nolint:gosec // G204: path is the hosts path of HostsPath or a user list of the app.
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
