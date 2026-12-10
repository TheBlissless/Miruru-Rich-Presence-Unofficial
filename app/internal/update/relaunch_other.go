//go:build !windows

package update

import "os/exec"

// Non-Windows builds exist only so the package compiles and tests on other
// systems; the app itself is Windows-only.

func RunDetached(path string, args ...string) error {
	return exec.Command(path, args...).Start()
}

// RestartVia mirrors the Windows restart; unused in practice.
func RestartVia(exePath string) error {
	return RunDetached(exePath)
}
