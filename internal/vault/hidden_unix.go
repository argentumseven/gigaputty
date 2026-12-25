//go:build !windows

package vault

import (
	"os"

	"golang.org/x/sys/unix"
)

func getPage() ([]byte, func()) {
	b, err := unix.Mmap(-1, 0, os.Getpagesize(), unix.PROT_READ|unix.PROT_WRITE, unix.MAP_ANON|unix.MAP_PRIVATE)
	if err != nil {
		return make([]byte, 4096), func() {}
	}
	unix.Mlock(b) // fails only when the user may not lock any memory
	keepOutOfDumps(b)
	return b, func() { unix.Munmap(b) }
}
