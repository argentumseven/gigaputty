//go:build !linux && !darwin && !windows

package transport

import (
	"errors"

	"go.bug.st/serial"
)

func enableRTSCTS(serial.Port) error { return errors.New("unsupported operating system") }
