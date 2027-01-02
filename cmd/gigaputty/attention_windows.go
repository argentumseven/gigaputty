package main

import (
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"
)

var flashWindow = windows.NewLazySystemDLL("user32.dll").NewProc("FlashWindowEx")

// attention flashes the button in the taskbar, which stays lit until someone
// comes back to the window.
func attention(view app.ViewEvent) {
	win, ok := view.(app.Win32ViewEvent)
	if !ok || win.HWND == 0 || flashWindow.Find() != nil {
		return
	}
	const tray, untilInFront = 2, 12
	info := struct {
		size         uint32
		window       uintptr
		flags, times uint32
		rate         uint32 // that of the cursor
	}{window: win.HWND, flags: tray | untilInFront, times: 4}
	info.size = uint32(unsafe.Sizeof(info))
	_, _, _ = flashWindow.Call(uintptr(unsafe.Pointer(&info)))
}
