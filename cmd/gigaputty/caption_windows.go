package main

import (
	"image/color"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"

	"github.com/argentumseven/gigaputty/internal/desktop"
)

var systemParametersInfo = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")

func highContrast() bool {
	const spiGetHighContrast = 0x42
	var hc struct {
		size, flags uint32
		scheme      *uint16
	}
	hc.size = uint32(unsafe.Sizeof(hc))
	ok, _, _ := systemParametersInfo.Call(spiGetHighContrast, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 0)
	return ok != 0 && hc.flags&1 != 0
}

func colorRef(c color.NRGBA) uint32 {
	return uint32(c.R) | uint32(c.G)<<8 | uint32(c.B)<<16
}

func applyCaption(view app.ViewEvent, theme desktop.Caption) {
	win, ok := view.(app.Win32ViewEvent)
	if !ok || win.HWND == 0 || highContrast() {
		return
	}
	set := func(attr, value uint32) {
		// Older Windows versions ignore attributes they don't implement.
		_ = windows.DwmSetWindowAttribute(windows.HWND(win.HWND), attr, unsafe.Pointer(&value), 4)
	}
	var dark uint32
	if theme.Dark {
		dark = 1
	}
	build := windows.RtlGetVersion().BuildNumber
	if build < 17763 {
		return
	}
	if build < 18985 {
		set(19, dark) // Windows 10 1809 and 1903
	} else {
		set(windows.DWMWA_USE_IMMERSIVE_DARK_MODE, dark)
	}
	if build >= 22000 {
		set(windows.DWMWA_CAPTION_COLOR, colorRef(theme.Background))
		set(windows.DWMWA_TEXT_COLOR, colorRef(theme.Text))
		set(windows.DWMWA_BORDER_COLOR, colorRef(theme.Border))
	}
}
