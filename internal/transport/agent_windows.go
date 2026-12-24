package transport

import (
	"errors"
	"io"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/davidmz/go-pageant"
	"golang.org/x/crypto/ssh/agent"
)

// dialAgent prefers the Windows OpenSSH agent and falls back to Pageant.
func dialAgent() (io.ReadWriteCloser, error) {
	timeout := time.Second
	if c, err := winio.DialPipe(`\\.\pipe\openssh-ssh-agent`, &timeout); err == nil {
		return c, nil
	}
	if pageant.Available() {
		// The library only offers an agent object, so speak the protocol to it.
		client, server := net.Pipe()
		go func() {
			agent.ServeAgent(pageant.New(), server)
			server.Close()
		}()
		return client, nil
	}
	return nil, errors.New("neither the OpenSSH agent nor Pageant is running")
}
