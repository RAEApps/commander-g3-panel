package main

import (
	"os"
	"syscall"
	"unsafe"
)

var (
	user32                       = syscall.NewLazyDLL("user32.dll")
	procFindWindow               = user32.NewProc("FindWindowW")
	procFlashWindowEx            = user32.NewProc("FlashWindowEx")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
)

// flashInfo is Windows' FLASHWINFO.
type flashInfo struct {
	size    uint32
	hwnd    uintptr
	flags   uint32
	count   uint32
	timeout uint32
}

const (
	flashAll         = 3  // FLASHW_ALL: the caption and taskbar button
	flashUntilActive = 12 // FLASHW_TIMERNOFG
)

// Attention flashes the window's taskbar button until the window is brought to
// the front, unless it's already there.
func (a *App) Attention() {
	title, _ := syscall.UTF16PtrFromString(appTitle)
	hwnd, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if int(pid) != os.Getpid() {
		return // another program's window of the same name
	}
	if fg, _, _ := procGetForegroundWindow.Call(); fg == hwnd {
		return
	}
	fi := flashInfo{hwnd: hwnd, flags: flashAll | flashUntilActive}
	fi.size = uint32(unsafe.Sizeof(fi))
	procFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
}
