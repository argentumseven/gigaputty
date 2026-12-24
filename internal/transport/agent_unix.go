//go:build !windows

package transport

import (
	"errors"
	"io"
	"net"
	"os"
)

func dialAgent() (io.ReadWriteCloser, error) {
	p := os.Getenv("SSH_AUTH_SOCK")
	if p == "" {
		return nil, errors.New("no SSH agent is running")
	}
	return net.Dial("unix", p)
}
