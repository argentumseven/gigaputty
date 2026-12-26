package transport

import (
	"errors"
	"reflect"

	"go.bug.st/serial"
	"golang.org/x/sys/windows"
)

func enableRTSCTS(p serial.Port) error {
	raw, err := portHandle(p, "windowsPort", reflect.Uintptr)
	if err != nil {
		return err
	}
	h := windows.Handle(raw)
	var d windows.DCB
	if err := windows.GetCommState(h, &d); err != nil {
		return err
	}
	const rtsMask = 3 << 12
	const handshake = 2 << 12
	const outCTS = 1 << 2
	d.Flags = d.Flags&^rtsMask | handshake | outCTS
	if err := windows.SetCommState(h, &d); err != nil {
		return err
	}
	if err := windows.GetCommState(h, &d); err != nil {
		return err
	}
	if d.Flags&(rtsMask|outCTS) != handshake|outCTS {
		return errors.New("the driver declined the handshake")
	}
	return nil
}
