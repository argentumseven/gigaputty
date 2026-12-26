//go:build linux || darwin

package transport

import (
	"errors"
	"reflect"

	"go.bug.st/serial"
	"golang.org/x/sys/unix"
)

func enableRTSCTS(p serial.Port) error {
	h, err := portHandle(p, "unixPort", reflect.Int)
	if err != nil {
		return err
	}
	fd := int(h)
	t, err := unix.IoctlGetTermios(fd, getSerial)
	if err != nil {
		return err
	}
	t.Cflag |= unix.CRTSCTS
	if err := unix.IoctlSetTermios(fd, setSerial, t); err != nil {
		return err
	}
	t, err = unix.IoctlGetTermios(fd, getSerial)
	if err != nil {
		return err
	}
	if t.Cflag&unix.CRTSCTS != unix.CRTSCTS {
		return errors.New("the driver declined the handshake")
	}
	return nil
}
