//go:build !windows

package vault

import (
	"os"

	"golang.org/x/sys/unix"
)

func getPage() ([]byte, func()) {
	b, err := unix.Mmap(-1, 0, os.Getpagesize(), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		degradedMemory.Store(true)
		return make([]byte, os.Getpagesize()), func() {}
	}
	if err := unix.Mlock(b); err != nil {
		degradedMemory.Store(true)
	}
	keepOutOfDumps(b)
	return b, func() { unix.Munmap(b) }
}
