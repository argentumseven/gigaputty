//go:build windows && (amd64 || arm64)

package main

import (
	"image"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unicode/utf16"
	"unsafe"

	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
	"golang.org/x/sys/windows"
)

// Supply the actual shell format through an IDataObject stub. Windows owns
// and frees each returned STGMEDIUM via ReleaseStgMedium.
type testDataObject struct {
	table *[6]uintptr
	items []string
}

var dataMethods = [6]uintptr{
	5: syscall.NewCallback(func(_ *testDataObject, f *fileFormat) uintptr {
		if *f != shellFiles() {
			return 1
		}
		return 0
	}),
	3: syscall.NewCallback(func(obj *testDataObject, f *fileFormat, st *storageMedium) uintptr {
		// DROPFILES, followed by a double-NUL-terminated UTF-16 path list.
		words := []uint16{20, 0, 0, 0, 0, 0, 0, 0, 1, 0}
		for _, item := range obj.items {
			words = append(words, utf16.Encode([]rune(item))...)
			words = append(words, 0)
		}
		words = append(words, 0)
		size := uintptr(2 * len(words))
		kernel := windows.NewLazySystemDLL("kernel32.dll")
		h, _, _ := kernel.NewProc("GlobalAlloc").Call(2, size)
		ptr, _, _ := kernel.NewProc("GlobalLock").Call(h)
		if ptr == 0 {
			return 0x8007000e
		}
		windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory").Call(ptr, uintptr(unsafe.Pointer(&words[0])), size)
		kernel.NewProc("GlobalUnlock").Call(h)
		*st = storageMedium{medium: 1, handle: h}
		return 0
	}),
}

func TestDropWindowsShell(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	user := windows.NewLazySystemDLL("user32.dll")
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := user.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 60, 80, 640, 400, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	var side int
	var got []string
	var failure error
	target := &filedrop.Target{}
	target.Set(&filedrop.Area{Bounds: image.Rect(30, 10, 530, 280), Side: filedrop.Split, Accept: func(i int, p []string, e error) { side, got, failure = i, p, e }})
	remove := attachDrops(app.Win32ViewEvent{HWND: hwnd}, target)
	if remove == nil {
		t.Fatal("RegisterDragDrop failed")
	}
	remove()
	remove = attachDrops(app.Win32ViewEvent{HWND: hwnd}, target)
	if remove == nil {
		t.Fatal("registration was not revoked")
	}
	defer remove()

	at := func(x int32) uintptr {
		p := struct{ x, y int32 }{x, 90}
		if ok, _, _ := user.NewProc("ClientToScreen").Call(hwnd, uintptr(unsafe.Pointer(&p))); ok == 0 {
			t.Fatal("ClientToScreen")
		}
		return uintptr(uint32(p.x)) | uintptr(uint32(p.y))<<32
	}
	d := &winDrop{table: &dropVTable, window: hwnd, target: target}
	obj := &testDataObject{table: &dataMethods}
	a, b := `C:\configs\café #1.cfg`, `D:\saved\東京.cfg`
	for _, tc := range []struct {
		items   []string
		x       int32
		want    int
		failure error
	}{
		{[]string{a}, 279, 0, nil}, {[]string{b}, 280, 1, nil}, {[]string{b, a}, 316, 1, nil},
		{[]string{a, b, b}, 52, 0, filedrop.ErrCount}, {[]string{a, `\\host\share\file`}, 316, 1, filedrop.ErrLocal},
	} {
		obj.items = tc.items
		var effect uint32 = 3
		call := func(index int, xy uintptr) {
			t.Helper()
			r, _, _ := syscall.SyscallN(d.table[index], uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(obj)), 0, xy, uintptr(unsafe.Pointer(&effect)))
			if r != 0 {
				t.Fatalf("HRESULT %#x", r)
			}
		}
		call(3, at(307))
		if marked, on := target.Hover(); !on || marked != 1 || effect != 1 {
			t.Fatal("DragEnter", marked, on, effect)
		}
		effect = 2
		overDrop(d, 0, at(150), &effect)
		if effect != 0 {
			t.Fatal("accepted move")
		}
		effect = 1
		overDrop(d, 0, at(150), &effect)
		if marked, on := target.Hover(); !on || marked != 0 || effect != 1 {
			t.Fatal("DragOver", marked, on, effect)
		}
		side, got, failure = -1, nil, nil
		call(6, at(tc.x))
		if _, on := target.Hover(); on || side != tc.want || failure != tc.failure {
			t.Fatal("Drop", on, side, failure)
		}
		if failure == nil && (!slices.Equal(got, tc.items) || effect != 1) || failure != nil && (got != nil || effect != 0) {
			t.Fatal("paths or effect", got, effect, failure)
		}
	}
}
