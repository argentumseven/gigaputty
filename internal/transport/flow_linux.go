package transport

import "golang.org/x/sys/unix"

const getSerial, setSerial = unix.TCGETS, unix.TCSETS
