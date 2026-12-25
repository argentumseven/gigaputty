// Package fido uses security keys such as a YubiKey through what the system
// has for them: webauthn.dll on Windows, which asks for the PIN and the touch in
// windows of its own, and the library libfido2 on Linux and macOS.
package fido

import (
	"context"
	"errors"
	"time"
)

// Algorithms by their COSE numbers.
const (
	ES256 = -7
	EdDSA = -8
)

// Key names a private key to the device that made it.
type Key struct {
	Application string
	Handle      []byte
	Algorithm   int
	Touch       bool // the key wants a touch
	PIN         bool // the key wants the PIN, or a finger where the device reads it
}

// Signature is made over SHA-256 of the application, Flags, Counter and SHA-256
// of the message.
type Signature struct {
	Flags   byte
	Counter uint32
	Raw     []byte // DER for ES256, 64 bytes for EdDSA
}

// Credential is a new key.
type Credential struct {
	Public []byte // an uncompressed point for ES256, 32 bytes for EdDSA
	Handle []byte
}

// Hands do what a program cannot.
type Hands interface {
	// Hint says what to do next: plug in, touch, wait.
	Hint(text string)
	// PIN asks for the PIN. After a wrong one, left tells how often it can still
	// be wrong before the device locks itself, or is -1.
	PIN(ctx context.Context, wrong bool, left int) (string, error)
}

var (
	ErrMissing  = errors.New("no security key is plugged in")
	ErrOther    = errors.New("the security key that is plugged in does not hold this key")
	ErrTouch    = errors.New("nobody touched the security key")
	ErrDeclined = errors.New("the security key was not used")
	ErrNoPIN    = errors.New("this security key has no PIN yet, set one with the program of its maker")
	ErrLocked   = errors.New("the security key accepts no PIN for now, take it out and put it back in")
	ErrBlocked  = errors.New("the PIN of this security key is blocked, only a reset helps, which deletes all keys on it")
	ErrKind     = errors.New("this security key cannot make keys of this type, ECDSA works with older ones")
	ErrOld      = errors.New("this security key is too old to insist on a PIN")
)

// One device can only do one thing at a time, and nobody can touch it for two
// sessions at once.
var turn = make(chan struct{}, 1)

const wait = "Another session is using the security key"

func take(ctx context.Context, h Hands) error {
	select {
	case turn <- struct{}{}:
		return nil
	default:
	}
	h.Hint(wait)
	select {
	case turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// work runs f, which holds the device, and comes back at once when ctx ends. The
// next one waits until f is through.
func work[T any](ctx context.Context, h Hands, f func(ctx context.Context) (T, error)) (T, error) {
	var none T
	if err := take(ctx, h); err != nil {
		return none, err
	}
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := f(ctx)
		<-turn // first, or the next one finds it taken
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		if ctx.Err() != nil {
			return none, ctx.Err()
		}
		return r.v, r.err
	case <-ctx.Done():
		return none, ctx.Err()
	}
}

// Sign lets the device sign a message. When none is plugged in, it waits for one
// that long.
func Sign(ctx context.Context, h Hands, k Key, message []byte, patience time.Duration) (*Signature, error) {
	return work(ctx, h, func(ctx context.Context) (*Signature, error) { return sign(ctx, h, k, message, patience) })
}

// Create makes a new key on the device that the user chooses. Nothing about it
// is stored there.
func Create(ctx context.Context, h Hands, application string, algorithm int, pin bool) (*Credential, error) {
	return work(ctx, h, func(ctx context.Context) (*Credential, error) { return create(ctx, h, application, algorithm, pin) })
}
