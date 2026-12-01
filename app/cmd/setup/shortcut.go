//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Creating a Start Menu shortcut needs IShellLinkW, which the Go standard
// library does not wrap, so the small piece of COM is done by hand through
// the vtable. Vtable slots (IUnknown occupies 0-2), see shobjidl_core.h:
//
//	IShellLinkW:  7 SetDescription, 9 SetWorkingDirectory,
//	              17 SetIconLocation, 20 SetPath
//	IPersistFile: 6 Save
const (
	vtQueryInterface  = 0
	vtRelease         = 2
	vtSetDescription  = 7
	vtSetWorkingDir   = 9
	vtSetIconLocation = 17
	vtSetPath         = 20
	vtPersistFileSave = 6
)

var (
	ole32             = windows.NewLazySystemDLL("ole32.dll")
	pCoInitializeEx   = ole32.NewProc("CoInitializeEx")
	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
	pCoUninitialize   = ole32.NewProc("CoUninitialize")

	clsidShellLink = windows.GUID{
		Data1: 0x00021401, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIShellLinkW = windows.GUID{
		Data1: 0x000214F9, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIPersistFile = windows.GUID{
		Data1: 0x0000010B, Data2: 0x0000, Data3: 0x0000,
		Data4: [8]byte{0xC0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
)

// comCall invokes slot `slot` of the COM object at `obj`.
func comCall(obj unsafe.Pointer, slot uintptr, args ...uintptr) uintptr {
	vt := *(*unsafe.Pointer)(obj)
	fn := uintptr(0)
	fn = *(*uintptr)(unsafe.Add(vt, slot*unsafe.Sizeof(fn)))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// startMenuShortcutPath is the all-users Start Menu shortcut; Windows search
// and the Start menu pick it up from there.
func startMenuShortcutPath() string {
	base := os.Getenv("ProgramData")
	if base == "" {
		base = `C:\ProgramData`
	}
	return filepath.Join(base, "Microsoft", "Windows", "Start Menu", "Programs", "Miruro RPC.lnk")
}

// createStartMenuShortcut writes the Start Menu shortcut pointing at target.
func createStartMenuShortcut(target, workDir string) error {
	return writeShortcut(startMenuShortcutPath(), target, workDir, "Miruro Discord Rich Presence")
}

// writeShortcut creates a .lnk file at lnkPath pointing at target.
func writeShortcut(lnkPath, target, workDir, description string) error {
	hr, _, _ := pCoInitializeEx.Call(0, 2 /* COINIT_APARTMENTTHREADED */)
	initialized := hr == 0 // S_OK; S_FALSE means it was already initialized
	defer func() {
		if initialized {
			pCoUninitialize.Call()
		}
	}()

	var link unsafe.Pointer
	hr, _, _ = pCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidShellLink)),
		0,
		1, // CLSCTX_INPROC_SERVER
		uintptr(unsafe.Pointer(&iidIShellLinkW)),
		uintptr(unsafe.Pointer(&link)),
	)
	if hr != 0 {
		return fmt.Errorf("CoCreateInstance(ShellLink) failed: 0x%08x", hr)
	}
	defer comCall(link, vtRelease)

	tp, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	dp, _ := windows.UTF16PtrFromString(description)
	wp, _ := windows.UTF16PtrFromString(workDir)

	comCall(link, vtSetPath, uintptr(unsafe.Pointer(tp)))
	comCall(link, vtSetDescription, uintptr(unsafe.Pointer(dp)))
	comCall(link, vtSetWorkingDir, uintptr(unsafe.Pointer(wp)))
	comCall(link, vtSetIconLocation, uintptr(unsafe.Pointer(tp)), 0) // icon inside the exe

	var persist unsafe.Pointer
	if hr := comCall(link, vtQueryInterface,
		uintptr(unsafe.Pointer(&iidIPersistFile)),
		uintptr(unsafe.Pointer(&persist))); hr != 0 {
		return fmt.Errorf("QueryInterface(IPersistFile) failed: 0x%08x", hr)
	}
	defer comCall(persist, vtRelease)

	if err := os.MkdirAll(filepath.Dir(lnkPath), 0o755); err != nil {
		return err
	}
	lp, err := windows.UTF16PtrFromString(lnkPath)
	if err != nil {
		return err
	}
	if hr := comCall(persist, vtPersistFileSave, uintptr(unsafe.Pointer(lp)), 1); hr != 0 {
		return fmt.Errorf("IPersistFile::Save failed: 0x%08x", hr)
	}
	return nil
}
