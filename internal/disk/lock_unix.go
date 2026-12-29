//go:build !windows

package disk

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func tryLock(name string) (func(), error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	switch err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); {
	case errors.Is(err, unix.EWOULDBLOCK), errors.Is(err, unix.EINTR):
		f.Close()
		return nil, errHeld
	case err != nil: // some network folders have no such locks
		f.Close()
		return nil, fmt.Errorf("cannot safely lock this profile on this filesystem: %w", err)
	}
	// Whoever had it before has removed the file, and somebody else may have
	// made a new one meanwhile. Only the file that is there counts.
	mine, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if there, err := os.Stat(name); err != nil || !os.SameFile(mine, there) {
		f.Close()
		return nil, errHeld
	}
	return func() { os.Remove(name); f.Close() }, nil // in this order
}

// syncDir makes a new name last through a power failure. Not every file system
// can do that, and the file itself is safe by then.
func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}
