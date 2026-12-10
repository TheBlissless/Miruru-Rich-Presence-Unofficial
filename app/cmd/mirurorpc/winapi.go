//go:build windows

package main

import (
	"time"

	"golang.org/x/sys/windows"
)

const (
	mbIconInfo  = uint32(windows.MB_ICONINFORMATION)
	mbIconWarn  = uint32(windows.MB_ICONWARNING)
	mbIconError = uint32(windows.MB_ICONERROR)
)

// MessageBox button IDs (winuser.h).
const (
	idYes    = 6 // IDYES
	idNo     = 7 // IDNO
	idCancel = 2 // IDCANCEL
)

// msgBox shows a native message box (the app runs without a console).
func msgBox(title, text string, flags uint32) {
	t, err1 := windows.UTF16PtrFromString(text)
	c, err2 := windows.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return
	}
	_, _ = windows.MessageBox(0, t, c, flags)
}

// msgBoxYesNo shows a Yes/No message box and reports whether Yes was chosen.
func msgBoxYesNo(title, text string) bool {
	t, err1 := windows.UTF16PtrFromString(text)
	c, err2 := windows.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return false
	}
	ret, _ := windows.MessageBox(0, t, c, uint32(windows.MB_YESNO)|uint32(windows.MB_ICONQUESTION))
	return ret == 6 // IDYES
}

// msgBoxYesNoCancel shows a Yes/No/Cancel message box and returns the
// clicked button (idYes, idNo or idCancel).
func msgBoxYesNoCancel(title, text string) int {
	t, err1 := windows.UTF16PtrFromString(text)
	c, err2 := windows.UTF16PtrFromString(title)
	if err1 != nil || err2 != nil {
		return idCancel
	}
	ret, _ := windows.MessageBox(0, t, c, uint32(windows.MB_YESNOCANCEL)|uint32(windows.MB_ICONQUESTION))
	return int(ret)
}

// singletonMutex keeps the named mutex alive for the process lifetime.
var singletonMutex windows.Handle

// alreadyRunning reports whether another instance holds the named mutex.
// When wait is true — a relaunch right after a self-update — it waits for
// the previous instance to exit (it releases the mutex, and with it the
// loopback port, on process exit) instead of giving up immediately.
func alreadyRunning(wait bool) bool {
	name, err := windows.UTF16PtrFromString(`Local\MiruroRPC-SingleInstance`)
	if err != nil {
		return false
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		handle, err := windows.CreateMutex(nil, false, name)
		if handle == 0 {
			// Could not create the mutex; let the HTTP port conflict guard decide.
			return false
		}
		if err != windows.ERROR_ALREADY_EXISTS {
			singletonMutex = handle // first instance: keep it for the process lifetime
			return false
		}
		windows.CloseHandle(handle)
		if !wait || time.Now().After(deadline) {
			return true
		}
		time.Sleep(250 * time.Millisecond)
	}
}
