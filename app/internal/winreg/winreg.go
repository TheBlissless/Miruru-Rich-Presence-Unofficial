//go:build windows

// Package winreg manages the Windows registry entries used by Miruro RPC:
// the per-user autostart entry (HKCU Run) and the Add/Remove-Programs entry
// written by the installer (HKLM Uninstall).
package winreg

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	runValueName = "MiruroRPC"
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	arpKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Uninstall\MiruroRPC`
)

// StartupEnabled reports whether the autostart Run entry exists.
func StartupEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(runValueName)
	return err == nil
}

// SetStartupFor adds or removes the autostart Run entry for the given
// executable. The installer uses it to register the installed copy; the app
// itself registers its own running location.
func SetStartupFor(enable bool, exePath string) error {
	if !enable {
		k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer k.Close()
		return k.DeleteValue(runValueName)
	}

	k, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(runValueName, `"`+filepath.Clean(exePath)+`"`)
}

// SetStartup adds or removes the autostart Run entry for the current
// executable. Rewriting it on every enable also self-heals the path after a
// portable exe was moved.
func SetStartup(enable bool) error {
	if !enable {
		return SetStartupFor(false, "")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return SetStartupFor(true, exe)
}

// WriteARP registers the installed app in Add/Remove Programs. version is
// stamped in at build time (setupVersion in cmd/setup) and shown under
// "Apps & features".
func WriteARP(installDir string, sizeKB uint32, version string) error {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, arpKeyPath, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("open uninstall key: %w", err)
	}
	defer k.Close()

	appExe := filepath.Join(installDir, "MiruroRPC.exe")
	uninstExe := filepath.Join(installDir, "Uninstall.exe")
	sets := []struct {
		name  string
		value string
	}{
		{"DisplayName", "Miruro Discord RPC"},
		{"DisplayVersion", version},
		{"DisplayIcon", `"` + appExe + `"`},
		{"UninstallString", `"` + uninstExe + `"`},
		{"InstallLocation", `"` + installDir + `"`},
	}
	for _, s := range sets {
		if err := k.SetStringValue(s.name, s.value); err != nil {
			return err
		}
	}
	if err := k.SetDWordValue("EstimatedSize", sizeKB); err != nil {
		return err
	}
	if err := k.SetDWordValue("NoModify", 1); err != nil {
		return err
	}
	return k.SetDWordValue("NoRepair", 1)
}

// DeleteARP removes the Add/Remove-Programs entry.
func DeleteARP() error {
	return registry.DeleteKey(registry.LOCAL_MACHINE, arpKeyPath)
}
