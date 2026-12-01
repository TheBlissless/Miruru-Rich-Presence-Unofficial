//go:build windows

package main

import (
	"golang.org/x/sys/windows"
)

const (
	mbIconInfo  = uint32(windows.MB_ICONINFORMATION)
	mbIconWarn  = uint32(windows.MB_ICONWARNING)
	mbIconError = uint32(windows.MB_ICONERROR)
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

// singletonMutex keeps the named mutex alive for the process lifetime.
var singletonMutex windows.Handle

// alreadyRunning reports whether another instance holds the named mutex.
func alreadyRunning() bool {
	name, err := windows.UTF16PtrFromString(`Local\MiruroRPC-SingleInstance`)
	if err != nil {
		return false
	}
	handle, err := windows.CreateMutex(nil, false, name)
	if handle == 0 {
		// Could not create the mutex; let the HTTP port conflict guard decide.
		return false
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		windows.CloseHandle(handle)
		return true
	}
	singletonMutex = handle // first instance: keep it for the process lifetime
	return false
}
