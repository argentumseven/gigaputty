package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Use a real loopback connection. The peer accepts a request and then
// deliberately withholds its reply until the test releases it.
func unresponsivePeer(t *testing.T, phase string) (*Options, <-chan struct{}) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ready, done := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(done); ln.Close() })
	pause := func() { close(ready); <-done }
	cfg := ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
		if phase == "authentication" {
			pause()
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		defer raw.Close()
		_, channels, requests, err := ssh.NewServerConn(raw, &cfg)
		if err != nil {
			return
		}
		if phase == "forward" || phase == "stop" {
			for r := range requests {
				if phase == "forward" && r.Type == "tcpip-forward" || phase == "stop" && r.Type == "cancel-tcpip-forward" {
					pause()
					return
				}
				r.Reply(true, nil)
			}
			return
		}
		go ssh.DiscardRequests(requests)
		for channel := range channels {
			if phase == "channel" {
				pause()
				return
			}
			_, reqs, err := channel.Accept()
			if err != nil {
				return
			}
			for r := range reqs {
				if phase == r.Type {
					pause()
					return
				}
				r.Reply(true, nil)
			}
		}
	}()
	o, p := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Username: "test", SSH: model.SSHOptions{NoPublicKey: true}})
	p.secret = "test"
	o.Settings.ConnectSec = 1
	return o, ready
}

func TestSSHEstablishmentDeadline(t *testing.T) {
	for _, phase := range []string{"authentication", "channel", "pty-req", "shell"} {
		t.Run(phase, func(t *testing.T) {
			t.Parallel()
			o, ready := unresponsivePeer(t, phase)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() { _, err := Open(ctx, o); done <- err }()
			select {
			case <-ready:
			case err := <-done:
				t.Fatalf("failed before reaching %s: %v", phase, err)
			case <-time.After(5 * time.Second):
				t.Fatal("did not reach peer")
			}
			wait := 4 * time.Second
			if phase == "shell" {
				cancel()
				wait = time.Second
			}
			select {
			case err := <-done:
				if err == nil || phase == "shell" && !errors.Is(err, ErrCanceled) {
					t.Fatalf("wrong failure %v", err)
				}
			case <-time.After(wait):
				t.Fatal("connection hung")
			}
		})
	}
}

type delayedSecret struct{ Prompter }

func (p delayedSecret) Secret(ctx context.Context, q SecretQuestion) (string, bool, error) {
	time.Sleep(1250 * time.Millisecond)
	return p.Prompter.Secret(ctx, q)
}
func TestSSHOperatorTime(t *testing.T) {
	d := startDevice(t, ssh.ServerConfig{}, "pw")
	o, p := quick(t, d, "test")
	o.Settings.ConnectSec, p.secret = 1, "pw"
	o.Prompter = delayedSecret{p}
	c, err := Open(t.Context(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}

func TestSSHTunnelInterruption(t *testing.T) {
	for _, phase := range []string{"forward", "stop"} {
		t.Run(phase, func(t *testing.T) {
			o, ready := unresponsivePeer(t, phase)
			c, err := DialSSH(t.Context(), o)
			if err != nil {
				t.Fatal(err)
			}
			out := make(chan error, 1)
			go func() {
				err := c.Forwards.Start(model.PortForward{ID: "a", Kind: "remote", BindPort: 1991, DestHost: "127.0.0.1", DestPort: 1992})
				if err == nil && phase == "stop" {
					err = c.Forwards.Stop("a")
				}
				out <- err
			}()
			select {
			case <-ready:
			case err := <-out:
				t.Fatal("unexpected response", err)
			case <-time.After(4 * time.Second):
				t.Fatal("listener setup")
			}
			done := make(chan struct{})
			go func() { c.Forwards.List(); c.Close(); close(done) }()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Fatal("manager blocked disconnect")
			}
			select {
			case <-out:
			case <-time.After(2 * time.Second):
				t.Fatal("forward did not return")
			}
		})
	}
}
