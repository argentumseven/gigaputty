package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/argentumseven/gigaputty/internal/fido"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Asker is the part of a Prompter that security keys need.
type Asker interface {
	Secret(ctx context.Context, q SecretQuestion) (value string, save bool, err error)
	Status(msg string)
}

// Hinter is an Asker that can show what the user has to do better than what
// goes on.
type Hinter interface{ Hint(msg string) }

type fingers struct{ Asker }

func (f fingers) Hint(text string) {
	if h, ok := f.Asker.(Hinter); ok {
		h.Hint(text)
		return
	}
	f.Status(text)
}

// PIN is never kept, not even while the program runs.
func (f fingers) PIN(ctx context.Context, wrong bool, left int) (string, error) {
	q := SecretQuestion{Title: "Security key", Prompt: "PIN of the security key"}
	more := ""
	switch {
	case left == 1:
		more = "It can be wrong once more, then only a reset helps, which deletes all keys on the device."
	case left > 1:
		more = fmt.Sprintf("It can be wrong %d more times, then only a reset helps, which deletes all keys on the device.", left)
	}
	if wrong {
		q.Retry, q.Wrong = true, "That was not the PIN. "+more
	} else if left > 0 && left < 4 {
		q.Notes = []string{more}
	}
	pin, _, err := f.Secret(ctx, q)
	return pin, err
}

var fidoAlgorithms = map[string]int{ssh.KeyAlgoSKED25519: fido.EdDSA, ssh.KeyAlgoSKECDSA256: fido.ES256}

// deviceSigner signs with a security key. A key whose device is not at hand is
// left out, so that others can be tried.
type deviceSigner struct {
	ctx      context.Context
	key      *ssh.SecurityKey
	ask      Asker
	patience time.Duration // for a device that is not plugged in
	done     func()
	failed   func(error)
	err      error
}

func (d *deviceSigner) PublicKey() ssh.PublicKey { return d.key.PublicKey() }

func (d *deviceSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	if d.err != nil {
		return nil, d.err // the certificate of the key comes first, then the key
	}
	k := fido.Key{
		Application: d.key.Application, Handle: d.key.Handle, Algorithm: fidoAlgorithms[d.key.PublicKey().Type()],
		Touch: d.key.Flags&ssh.SKTouch != 0, PIN: d.key.Flags&ssh.SKPIN != 0,
	}
	s, err := fido.Sign(d.ctx, fingers{d.ask}, k, data, d.patience)
	var sig *ssh.Signature
	if err == nil {
		sig, err = d.key.Signature(data, s.Flags, s.Counter, s.Raw)
	}
	if err != nil {
		if errors.Is(err, ErrCanceled) {
			err = fido.ErrDeclined
		}
		d.failed(err)
		d.err = &ssh.SkipKeyError{Err: err}
		return nil, d.err
	}
	d.done()
	return sig, nil
}

func (d *deviceSigner) SignWithAlgorithm(r io.Reader, data []byte, _ string) (*ssh.Signature, error) {
	return d.Sign(r, data)
}

// noDevice stands for a key of which only the public part is wanted.
type noDevice struct{ key *ssh.SecurityKey }

func (n noDevice) PublicKey() ssh.PublicKey { return n.key.PublicKey() }
func (n noDevice) Sign(io.Reader, []byte) (*ssh.Signature, error) {
	return nil, errors.New("this key needs its security key")
}

// device makes a signer for a key file that needs a security key.
func (a *authenticator) device(file string, chosen bool) func(*ssh.SecurityKey) ssh.Signer {
	return func(k *ssh.SecurityKey) ssh.Signer {
		d := &deviceSigner{ctx: a.ctx, key: k, ask: a.o.Prompter, done: func() { a.o.Prompter.Status("Signing in to " + sessionAddr(a.o.Session)) }, failed: func(err error) {
			a.offered = slices.DeleteFunc(a.offered, func(x string) bool { return x == "Key "+file }) // the server does accept it
			a.note("Key %s: %v", file, err)
		}}
		if chosen {
			d.patience = 20 * time.Second
		}
		return d
	}
}

// GenerateSecurityKey makes a key on a security key and writes its files. With
// pin, every use needs the PIN as well as the touch.
func GenerateSecurityKey(ctx context.Context, ask Asker, path, kind, comment, passphrase string, pin bool) (*GeneratedKey, error) {
	algo := map[string]string{"ed25519-sk": ssh.KeyAlgoSKED25519, "ecdsa-sk": ssh.KeyAlgoSKECDSA256}[kind]
	if algo == "" {
		return nil, fmt.Errorf("unknown key type %q", kind)
	}
	path, err := newKeyPath(path)
	if err != nil {
		return nil, err
	}
	const application = "ssh:"
	c, err := fido.Create(ctx, fingers{ask}, application, fidoAlgorithms[algo], pin)
	if err != nil {
		return nil, err
	}
	flags := byte(ssh.SKTouch)
	if pin {
		flags |= ssh.SKPIN
	}
	key, err := ssh.NewSecurityKey(algo, c.Public, application, flags, c.Handle)
	if err != nil {
		return nil, err
	}
	return writeKey(path, key, comment, passphrase)
}
