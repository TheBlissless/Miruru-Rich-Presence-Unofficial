//go:build windows

package update

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// RunDetached starts a program without waiting for it and without showing a
// console window (the tray app runs without one).
func RunDetached(path string, args ...string) error {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	return cmd.Start()
}

// RestartVia starts the NEW exe (already moved in place by Apply) and asks
// it to wait for the current process to exit: the -updaterestart flag makes
// the new instance wait for the single-instance mutex instead of giving up,
// so the restart cannot race the old process shutting down. The old
// process must exit right after calling this.
func RestartVia(exePath string) error {
	return RunDetached(exePath, "-updaterestart")
}
