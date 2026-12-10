//go:build windows

// Miruro RPC — Setup.
//
// Barebones installer for the Miruro RPC tray app:
//   - copies the embedded MiruroRPC.exe into %ProgramFiles%\Miruro RPC
//   - installs itself there as Uninstall.exe
//   - registers an Add/Remove-Programs entry
//   - creates a Start Menu shortcut (so Windows search finds "Miruro")
//   - offers to start the app right after installing (de-elevated)
//
// The app itself (portable behaviour, autostart prompt, tray toggles) is
// identical to the portable build; only its location differs.
// UAC elevation is requested through the embedded manifest.
package main

import (
	_ "embed"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"

	"mirurorpc/internal/winreg"
)

//go:embed MiruroRPC.exe
var appExe []byte // built by build.sh / build.bat before this package

// setupVersion is stamped in by build.sh / build.bat via
// -ldflags "-X main.setupVersion=…" and lands in the Add/Remove-Programs
// entry (Windows' "Apps & features" list).
var setupVersion = "dev"

const installDirName = "Miruro RPC"

func main() {
	// The installed copy doubles as the uninstaller: when it is launched as
	// "Uninstall.exe" (e.g. from Add/Remove Programs, which passes no
	// arguments), it uninstalls instead of installing.
	selfName := strings.ToLower(filepath.Base(os.Args[0]))
	isUninstaller := selfName == "uninstall.exe"

	switch {
	case len(os.Args) >= 3 && os.Args[1] == "-cleanup":
		cleanup(os.Args[2])
	case len(os.Args) >= 2 && (os.Args[1] == "-uninstall" || os.Args[1] == "/uninstall"):
		uninstall()
	case isUninstaller:
		uninstall()
	default:
		install()
	}
}

func install() {
	progFiles := os.Getenv("ProgramFiles")
	if progFiles == "" {
		progFiles = `C:\Program Files`
	}
	dir := filepath.Join(progFiles, installDirName)

	killRunningApp()

	if err := os.MkdirAll(dir, 0o755); err != nil {
		fatal("Could not create " + dir + ": " + err.Error())
	}

	appPath := filepath.Join(dir, "MiruroRPC.exe")
	if err := os.WriteFile(appPath, appExe, 0o755); err != nil {
		fatal("Could not write " + appPath + ": " + err.Error())
	}

	// This setup exe doubles as the uninstaller.
	self, err := os.Executable()
	if err != nil {
		fatal("Could not locate the setup executable: " + err.Error())
	}
	selfBytes, err := os.ReadFile(self)
	if err != nil {
		fatal("Could not read the setup executable: " + err.Error())
	}
	uninstallPath := filepath.Join(dir, "Uninstall.exe")
	if err := os.WriteFile(uninstallPath, selfBytes, 0o755); err != nil {
		fatal("Could not write " + uninstallPath + ": " + err.Error())
	}

	sizeKB := uint32((len(appExe) + len(selfBytes) + 1023) / 1024)
	if err := winreg.WriteARP(dir, sizeKB, setupVersion); err != nil {
		fatal("Could not register the Add/Remove-Programs entry: " + err.Error())
	}

	// Start Menu shortcut: this is what makes "Miruro" findable through the
	// Windows search and the Start menu.
	if err := createStartMenuShortcut(appPath, dir); err != nil {
		msgBox("Miruro RPC Setup",
			"Warning: could not create the Start Menu shortcut:\n\n"+err.Error(),
			mbIconWarn)
	}

	// Ask the two startup questions here so the app does not ask them again
	// on first launch (config.json marks the question as answered).
	if msgBoxYesNo("Miruro RPC Setup",
		"Start Miruro RPC automatically when you sign in to Windows?") {
		if err := winreg.SetStartupFor(true, appPath); err != nil {
			msgBox("Miruro RPC Setup",
				"Warning: could not add the startup entry:\n\n"+err.Error(), mbIconWarn)
		}
	} else {
		_ = winreg.SetStartupFor(false, "") // "No" means no autostart
	}
	markStartupPrompted()

	// Ask whether to start the app right away (instead of just informing
	// where it was installed).
	if msgBoxYesNo("Miruro RPC Setup",
		"Miruro RPC was installed to:\n\n"+dir+
			"\n\nYou can now find it in the Start menu (search for \"Miruro\"),"+
			" or via Windows search.\n\nStart Miruro RPC now?") {
		launchApp(appPath)
	}
}

// launchApp starts the installed tray app. The setup runs elevated, and a
// directly spawned child would inherit that elevation, so the launch is
// routed through explorer.exe, which runs at the user's normal integrity
// level. The fallback (direct launch) is better than not starting at all.
func launchApp(appPath string) {
	explorer := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe")
	if _, err := os.Stat(explorer); err != nil {
		explorer = `C:\Windows\explorer.exe`
	}
	if err := exec.Command(explorer, appPath).Start(); err != nil {
		runDetached(appPath)
	}
}

func uninstall() {
	if !msgBoxYesNo("Miruro RPC", "Remove Miruro RPC from this computer?") {
		return
	}

	killRunningApp()

	// Remove autostart entry, the Start Menu shortcut and the
	// Add/Remove-Programs registration.
	_ = winreg.SetStartup(false)
	_ = os.Remove(startMenuShortcutPath())
	_ = winreg.DeleteARP()

	// The uninstaller cannot delete the folder it runs from; a copy in %TEMP%
	// finishes the job once this process exits.
	self, err := os.Executable()
	if err != nil {
		fatal("Could not locate the uninstaller: " + err.Error())
	}
	dir := filepath.Dir(self)
	tmpCopy := filepath.Join(os.TempDir(), "MiruroRPC-Uninstall.exe")
	if err := copyFile(self, tmpCopy); err != nil {
		fatal("Could not stage the uninstaller: " + err.Error())
	}
	runDetached(tmpCopy, "-cleanup", dir)
}

// cleanup runs from %TEMP%: waits for the uninstaller to exit, then removes
// the install directory and finally itself.
func cleanup(dir string) {
	time.Sleep(1500 * time.Millisecond)
	_ = os.RemoveAll(dir)
	self, err := os.Executable()
	if err == nil {
		runDetached("cmd.exe", "/c", "ping -n 3 127.0.0.1 >nul & del \""+self+"\"")
	}
}

func killRunningApp() {
	_ = exec.Command("taskkill", "/IM", "MiruroRPC.exe", "/F").Run()
	time.Sleep(800 * time.Millisecond) // let Windows release the exe handles
}

func runDetached(name string, args ...string) {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	_ = cmd.Start()
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		return err
	}
	return out.Close()
}

func fatal(msg string) {
	msgBox("Miruro RPC Setup", msg, mbIconError)
	os.Exit(1)
}

func msgBox(title, text string, flags uint32) {
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, t, c, flags)
}

func msgBoxYesNo(title, text string) bool {
	t, err1 := syscall.UTF16PtrFromString(text)
	c, err2 := syscall.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return false
	}
	ret, _ := windows.MessageBox(0, t, c, uint32(windows.MB_YESNO)|uint32(windows.MB_ICONQUESTION))
	return ret == 6 // IDYES
}

const mbIconInfo = uint32(windows.MB_ICONINFORMATION)
const mbIconWarn = uint32(windows.MB_ICONWARNING)
const mbIconError = uint32(windows.MB_ICONERROR)
