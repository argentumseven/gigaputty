package transport

import "golang.org/x/sys/unix"

const getSerial, setSerial = unix.TIOCGETA, unix.TIOCSETA
