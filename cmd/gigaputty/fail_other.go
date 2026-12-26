//go:build !windows

package main

import (
	"log"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func fail(err error) { log.Print(err) }

func lockProfile(dir string) (func(), error) {
	f, err := os.OpenFile(filepath.Join(dir, ".window.lock"), os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { _ = f.Close() }, nil
}
