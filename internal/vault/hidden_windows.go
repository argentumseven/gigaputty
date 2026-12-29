package vault

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func getPage() ([]byte, func()) {
	n := uintptr(os.Getpagesize())
	addr, err := windows.VirtualAlloc(0, n, windows.MEM_COMMIT|windows.MEM_RESERVE, windows.PAGE_READWRITE)
	if err != nil {
		degradedMemory.Store(true)
		return make([]byte, n), func() {}
	}
	if err := windows.VirtualLock(addr, n); err != nil {
		degradedMemory.Store(true)
	}
	return unsafe.Slice(*(**byte)(unsafe.Pointer(&addr)), n), func() { windows.VirtualFree(addr, 0, windows.MEM_RELEASE) }
}

// Harden keeps the memory of this program out of crash reports, and libraries
// that somebody put next to the program or into the current folder out of the
// program.
func Harden() {
	windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32 | windows.LOAD_LIBRARY_SEARCH_USER_DIRS)
	windows.SetDllDirectory("")
	const noHeap = 1
	k := windows.NewLazySystemDLL("kernel32.dll")
	get, set := k.NewProc("WerGetFlags"), k.NewProc("WerSetFlags")
	if get.Find() != nil || set.Find() != nil {
		return
	}
	var flags uint32
	get.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&flags)))
	set.Call(uintptr(flags | noHeap))
}
