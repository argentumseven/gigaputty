package main

import (
	"os"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"
)

// The system tells programs like the taskbar which window flashes. So this
// listens as they do, with a window of its own beside the one that calls.
func TestAttention(t *testing.T) {
	runtime.LockOSThread() // windows belong to a thread
	defer runtime.UnlockOSThread()
	user := windows.NewLazySystemDLL("user32.dll")
	call := func(name string, args ...uintptr) uintptr {
		t.Helper()
		p := user.NewProc(name)
		if err := p.Find(); err != nil {
			t.Fatal(err)
		}
		r, _, _ := p.Call(args...)
		return r
	}
	text := func(s string) uintptr {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			t.Fatal(err)
		}
		return uintptr(unsafe.Pointer(p))
	}
	if call("GetShellWindow") == 0 {
		if os.Getenv("CI") != "" {
			t.Fatal("there is no taskbar here")
		}
		t.Skip("there is no taskbar here")
	}
	const overlapped, visible, showNoActivate = 0xcf0000, 0x10000000, 4
	window := func(name string, style uintptr) uintptr {
		t.Helper()
		w := call("CreateWindowExW", 0, text("STATIC"), text(name), style, 20, 20, 300, 200, 0, 0, 0, 0)
		if w == 0 {
			t.Fatal("no window")
		}
		t.Cleanup(func() { call("DestroyWindow", w) })
		return w
	}
	listener, caller := window("listener", overlapped), window("caller", overlapped)
	call("ShowWindow", caller, showNoActivate)
	told := call("RegisterWindowMessageW", text("SHELLHOOK"))
	if call("RegisterShellHookWindow", listener) == 0 {
		t.Fatal("cannot listen")
	}
	defer call("DeregisterShellHookWindow", listener)

	attention(nil)
	attention(app.Win32ViewEvent{})
	attention(app.Win32ViewEvent{HWND: caller})
	var msg struct {
		window         uintptr
		message        uint32
		wparam, lparam uintptr
		time           uint32
		x, y           int32
		private        uint32
	}
	const flashes = 0x8006
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		for call("PeekMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) != 0 {
			if msg.message == uint32(told) && msg.wparam == flashes && msg.lparam == caller {
				return
			}
			call("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
		}
	}
	t.Error("the window does not flash")
}
