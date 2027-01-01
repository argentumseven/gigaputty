package transport

import (
	"errors"
	"time"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// sharedConn is a terminal on an SSH connection that others use too. It is no
// SSHConn: what belongs to the server, such as its files, is not offered here.
type sharedConn struct{ *shell }

type shell = SSHConn

// OpenShared runs the command of a session on a connection that is there
// already. Closing it leaves the connection open.
func OpenShared(client *SSHClient, o *Options) (Conn, error) {
	c, err := openShell(client, o)
	if err != nil {
		return nil, err
	}
	return &sharedConn{c}, nil
}

// Close ends the command only. Without an answer the connection is dead, and
// reading from it would wait for a long time.
func (c *sharedConn) Close() (err error) {
	c.once.Do(func() {
		err = c.ch.Close()
		go func() {
			select {
			case <-c.over:
			case <-time.After(5 * time.Second):
				if !c.Client.Alive() {
					c.Client.Close()
				}
			}
		}()
	})
	return err
}

// Alive asks the server for a sign of life.
func (c *SSHClient) Alive() bool {
	done := make(chan error, 1)
	go func() {
		_, _, err := c.SendRequest("keepalive@openssh.com", true, nil)
		done <- err
	}()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(10 * time.Second):
		return false
	}
}

// Full tells whether the server is there but opens no more sessions on a
// connection. Many allow ten.
func Full(err error) bool {
	var e *ssh.OpenChannelError
	return errors.As(err, &e)
}
