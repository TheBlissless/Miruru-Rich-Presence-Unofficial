//go:build windows

package main

import (
	"time"
	"unsafe"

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

// x/sys/windows has no clipboard wrappers; these are called directly.
var (
	user32DLL   = windows.NewLazySystemDLL("user32.dll")
	kernel32DLL = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard    = user32DLL.NewProc("OpenClipboard")
	procCloseClipboard   = user32DLL.NewProc("CloseClipboard")
	procEmptyClipboard   = user32DLL.NewProc("EmptyClipboard")
	procSetClipboardData = user32DLL.NewProc("SetClipboardData")
	procGlobalAlloc      = kernel32DLL.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32DLL.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32DLL.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32DLL.NewProc("GlobalFree")
)

const (
	gmemMoveable  = 0x0002 // GMEM_MOVEABLE
	cfUnicodeText = 13     // CF_UNICODETEXT
)

// setClipboardText puts s on the clipboard. Best effort — the caller also
// shows the text in a message box, so failures are silently ignored.
func setClipboardText(s string) {
	u16, err := windows.UTF16FromString(s) // includes the terminating NUL
	if err != nil || len(u16) == 0 {
		return
	}
	// A missing proc would make Call panic; on Windows these always resolve.
	for _, p := range []*windows.LazyProc{
		procOpenClipboard, procCloseClipboard, procEmptyClipboard,
		procSetClipboardData, procGlobalAlloc, procGlobalLock,
		procGlobalUnlock, procGlobalFree,
	} {
		if p.Find() != nil {
			return
		}
	}
	if ret, _, _ := procOpenClipboard.Call(0); ret == 0 {
		return
	}
	defer procCloseClipboard.Call()
	if ret, _, _ := procEmptyClipboard.Call(); ret == 0 {
		return
	}
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(u16)*2))
	if h == 0 {
		return
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		procGlobalFree.Call(h)
		return
	}
	copy(unsafe.Slice((*uint16)(unsafe.Pointer(p)), len(u16)), u16)
	procGlobalUnlock.Call(h)
	// After a successful SetClipboardData the system owns the memory.
	if ret, _, _ := procSetClipboardData.Call(cfUnicodeText, h); ret == 0 {
		procGlobalFree.Call(h)
	}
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
