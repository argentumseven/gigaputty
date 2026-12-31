//go:build windows

package main

import (
	"image"
	"runtime"
	"sync/atomic"
	"syscall"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"

	"github.com/argentumseven/gigaputty/internal/filedrop"
)

// IDropTarget for Explorer. Request CF_HDROP only, never a virtual file,
// executable shell item or arbitrary clipboard format. Only COPY is offered.
var (
	ole           = windows.NewLazySystemDLL("ole32.dll")
	oleInit       = ole.NewProc("OleInitialize")
	oleDone       = ole.NewProc("OleUninitialize")
	registerDrop  = ole.NewProc("RegisterDragDrop")
	revokeDrop    = ole.NewProc("RevokeDragDrop")
	releaseMedium = ole.NewProc("ReleaseStgMedium")
	queryPath     = windows.NewLazySystemDLL("shell32.dll").NewProc("DragQueryFileW")
	toClient      = windows.NewLazySystemDLL("user32.dll").NewProc("ScreenToClient")
	dropVTable    = [7]uintptr{
		syscall.NewCallback(queryDrop), syscall.NewCallback(retainDrop), syscall.NewCallback(releaseDrop),
		syscall.NewCallback(enterDrop), syscall.NewCallback(overDrop), syscall.NewCallback(leaveDrop), syscall.NewCallback(receiveDrop),
	}
)

// The POINTL argument below is passed by value as a single word on both
// supported Windows architectures (AMD64 and ARM64).
type winDrop struct {
	table  *[7]uintptr
	refs   atomic.Int32
	pin    runtime.Pinner
	window uintptr
	target *filedrop.Target
	files  bool
}

func attachDrops(view app.ViewEvent, target *filedrop.Target) func() {
	v, ok := view.(app.Win32ViewEvent)
	if !ok || v.HWND == 0 || unsafe.Sizeof(uintptr(0)) != 8 {
		return nil
	}
	if hr, _, _ := oleInit.Call(0); int32(hr) < 0 {
		return nil
	}
	d := &winDrop{table: &dropVTable, window: v.HWND, target: target}
	d.pin.Pin(d)
	retainDrop(d)
	if hr, _, _ := registerDrop.Call(v.HWND, uintptr(unsafe.Pointer(d))); int32(hr) < 0 {
		releaseDrop(d)
		oleDone.Call()
		return nil
	}
	return func() {
		revokeDrop.Call(v.HWND)
		releaseDrop(d)
		oleDone.Call()
	}
}

func queryDrop(d *winDrop, id *windows.GUID, out **winDrop) uintptr {
	if out == nil || id == nil {
		return 0x80004003
	}
	*out = nil
	// IID_IUnknown and IID_IDropTarget.
	if (id.Data1 != 0 && id.Data1 != 0x122) || id.Data2 != 0 || id.Data3 != 0 || id.Data4 != [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46} {
		return 0x80004002
	}
	*out = d
	retainDrop(d)
	return 0
}
func retainDrop(d *winDrop) uintptr { return uintptr(d.refs.Add(1)) }
func releaseDrop(d *winDrop) uintptr {
	n := d.refs.Add(-1)
	if n == 0 {
		d.pin.Unpin()
	}
	return uintptr(n)
}

type fileFormat struct {
	format uint16
	device uintptr
	aspect uint32
	index  int32
	medium uint32
}
type storageMedium struct {
	medium          uint32
	handle, release uintptr
}
type dropData struct{ table *[6]uintptr }

func shellFiles() fileFormat {
	return fileFormat{format: 15, aspect: 1, index: -1, medium: 1} // CF_HDROP, DVASPECT_CONTENT, TYMED_HGLOBAL
}
func (d *winDrop) point(xy uintptr) image.Point {
	pt := struct{ x, y int32 }{int32(xy), int32(uint64(xy) >> 32)}
	if ok, _, _ := toClient.Call(d.window, uintptr(unsafe.Pointer(&pt))); ok == 0 {
		return image.Pt(-1, -1)
	}
	return image.Pt(int(pt.x), int(pt.y))
}
func enterDrop(d *winDrop, obj *dropData, keys uint32, xy uintptr, effect *uint32) uintptr {
	d.files = false
	if obj != nil {
		f := shellFiles()
		hr, _, _ := syscall.SyscallN(obj.table[5], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(&f))) // QueryGetData
		d.files = int32(hr) == 0
	}
	return overDrop(d, keys, xy, effect)
}
func overDrop(d *winDrop, _ uint32, xy uintptr, effect *uint32) uintptr {
	if d.files && *effect&1 != 0 && d.target.Move(d.point(xy)) {
		*effect = 1
	} else {
		*effect = 0
		d.target.Leave()
	}
	return 0
}
func leaveDrop(d *winDrop) uintptr {
	d.files = false
	d.target.Leave()
	return 0
}
func receiveDrop(d *winDrop, obj *dropData, _ uint32, xy uintptr, effect *uint32) uintptr {
	defer leaveDrop(d)
	allowed := *effect&1 != 0
	*effect = 0
	if !allowed || !d.files || obj == nil {
		return 0
	}
	send := d.target.Take(d.point(xy))
	if send == nil {
		return 0
	}
	f := shellFiles()
	var st storageMedium
	hr, _, _ := syscall.SyscallN(obj.table[3], uintptr(unsafe.Pointer(obj)), uintptr(unsafe.Pointer(&f)), uintptr(unsafe.Pointer(&st))) // GetData
	if int32(hr) != 0 {
		send(nil, filedrop.ErrLocal)
		return 0
	}
	defer releaseMedium.Call(uintptr(unsafe.Pointer(&st)))
	if st.medium != 1 || st.handle == 0 {
		send(nil, filedrop.ErrLocal)
		return 0
	}
	paths, err := dropPaths(st.handle)
	send(paths, err)
	if err == nil {
		*effect = 1
	}
	return 0
}

func dropPaths(handle uintptr) ([]string, error) {
	n, _, _ := queryPath.Call(handle, 0xffffffff, 0, 0)
	if n < 1 || n > 2 {
		return nil, filedrop.ErrCount
	}
	var paths []string
	for i := uintptr(0); i < n; i++ {
		size, _, _ := queryPath.Call(handle, i, 0, 0)
		if size == 0 || size >= 32768 {
			return nil, filedrop.ErrLocal
		}
		buf := make([]uint16, size+1)
		got, _, _ := queryPath.Call(handle, i, uintptr(unsafe.Pointer(&buf[0])), size+1)
		if got != size {
			return nil, filedrop.ErrLocal
		}
		paths = append(paths, windows.UTF16ToString(buf))
	}
	return paths, filedrop.Validate(paths)
}
