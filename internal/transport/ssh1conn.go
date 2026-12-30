package transport

import (
	"context"
	"crypto/rsa"
	"errors"
	"time"

	"github.com/argentumseven/gigaputty/internal/ssh1"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

type ssh1Conn struct {
	*ssh1.Client
	info Info
}

func openSSH1(ctx context.Context, o *Options) (Conn, error) {
	if o.StrongOnly {
		return nil, errors.New("SSH-1 is disabled by the encryption policy")
	}
	if o.SSH1Policy != nil {
		if err := o.SSH1Policy(); err != nil {
			return nil, err
		}
	}
	// SSH-1 has to be allowed for a session, and sends the name at once.
	auth := &authenticator{o: o, ctx: ctx}
	if _, err := auth.user(); err != nil {
		return nil, err
	}
	nc, err := dialTCP(ctx, o)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()
	timer := time.AfterFunc(o.timeout(), func() { nc.Close() })
	defer timer.Stop()
	addr := sessionAddr(o.Session)
	var identity SSHIdentity
	cfg := &ssh1.Config{
		User: o.Session.Username,
		HostKey: func(k *rsa.PublicKey) error {
			timer.Stop()
			key, err := ssh.NewPublicKey(k)
			if err != nil {
				return err
			}
			// A separate name keeps SSH-1 and SSH-2 keys of one host apart.
			return o.Hosts.checkIdentity(ctx, o, "ssh1."+addr, key, &identity)
		},
		Password: func(int) (string, error) { return auth.nextPassword() },
		Challenge: func(p string) (string, error) {
			a, err := o.Prompter.Challenge(ctx, ChallengeQuestion{Title: "Sign in to " + o.Session.Host, Prompts: []ChallengePrompt{{Text: p}}})
			if err != nil || len(a) == 0 {
				return "", errors.Join(ErrCanceled, err)
			}
			return a[0], nil
		},
		Log: o.Prompter.Status,
	}
	for _, f := range o.Session.SSH.IdentityFiles {
		if k, err := loadRaw(f, auth.passphrase(f)); err == nil {
			if rk, ok := k.(*rsa.PrivateKey); ok {
				cfg.Keys = append(cfg.Keys, rk)
			}
		}
	}
	c, err := ssh1.NewClient(nc, cfg)
	if err != nil {
		nc.Close()
		return nil, err
	}
	auth.succeeded()
	if !o.Session.SSH.NoPTY {
		if err := c.RequestPTY(o.termType(), o.Cols, o.Rows); err != nil {
			o.Prompter.Status(err.Error())
		}
	}
	if err := c.Start(o.Session.SSH.Command); err != nil {
		nc.Close()
		return nil, err
	}
	return &ssh1Conn{Client: c, info: Info{
		Protocol: "ssh1", Remote: addr, Peer: nc.RemoteAddr().String(), Local: nc.LocalAddr().String(), ServerVersion: c.ServerVersion,
		KeyExchange: "rsa (SSH-1)", HostKeyAlgo: "rsa1", HostKeySHA256: identity.SHA256, SSHHost: identity,
		CipherIn: c.CipherName, CipherOut: c.CipherName, MACIn: "crc32", MACOut: "crc32",
		Weak: []string{"SSH protocol 1", c.CipherName, "crc32"}, Encrypted: true,
	}}, nil
}

func (c *ssh1Conn) Info() Info  { return c.info }
func (c *ssh1Conn) NoOp() error { return c.Ignore() }
