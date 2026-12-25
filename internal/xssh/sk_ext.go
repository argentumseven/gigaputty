package ssh

import (
	"bytes"
	"crypto/sha256"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
)

// Flags of a key on a security key, and of its signatures.
const (
	SKTouch = 0x01 // somebody touched it
	SKPIN   = 0x04 // it checked the PIN or a finger
)

// SecurityKey is what a key file holds when the private key is on a FIDO
// security key: enough for that device to find or rebuild the private key, and
// of no use without it. ParseRawPrivateKey returns it for the types
// sk-ssh-ed25519@openssh.com and sk-ecdsa-sha2-nistp256@openssh.com.
type SecurityKey struct {
	Application string
	Flags       byte   // what a signature needs
	Handle      []byte // names the key to the device
	Reserved    []byte

	pub PublicKey
}

// NewSecurityKey describes a new key. The public part is an uncompressed point
// or an Ed25519 key, as the type says.
func NewSecurityKey(algo string, public []byte, application string, flags byte, handle []byte) (*SecurityKey, error) {
	var w []byte
	switch algo {
	case KeyAlgoSKED25519:
		w = Marshal(struct {
			Type        string
			Key         []byte
			Application string
		}{algo, public, application})
	case KeyAlgoSKECDSA256:
		w = Marshal(struct {
			Type, Curve string
			Key         []byte
			Application string
		}{algo, "nistp256", public, application})
	default:
		return nil, fmt.Errorf("ssh: %q is not a type for security keys", algo)
	}
	pub, err := ParsePublicKey(w)
	if err != nil {
		return nil, err
	}
	if len(handle) == 0 {
		return nil, errors.New("ssh: a key on a security key needs a handle")
	}
	return &SecurityKey{Application: application, Flags: flags, Handle: handle, pub: pub}, nil
}

func (k *SecurityKey) PublicKey() PublicKey { return k.pub }

type openSSHSecurityKey struct {
	Flags    byte
	Handle   []byte
	Reserved []byte
	Comment  string
	Pad      []byte `ssh:"rest"`
}

func parseSecurityKey(algo string, in []byte) (*SecurityKey, error) {
	var pub PublicKey
	var err error
	if algo == KeyAlgoSKED25519 {
		pub, in, err = parseSKEd25519(in)
	} else {
		pub, in, err = parseSKECDSA(in)
	}
	if err != nil {
		return nil, err
	}
	var w openSSHSecurityKey
	if err := Unmarshal(in, &w); err != nil {
		return nil, err
	}
	if err := checkOpenSSHKeyPadding(w.Pad); err != nil {
		return nil, err
	}
	if len(w.Handle) == 0 {
		return nil, errors.New("ssh: a key on a security key needs a handle")
	}
	return &SecurityKey{Application: skApplication(pub), Flags: w.Flags, Handle: bytes.Clone(w.Handle), Reserved: bytes.Clone(w.Reserved), pub: pub}, nil
}

func skApplication(pub PublicKey) string {
	switch k := pub.(type) {
	case *skEd25519PublicKey:
		return k.application
	case *skECDSAPublicKey:
		return k.application
	}
	return ""
}

// marshal returns the public key and the private section of a key file.
func (k *SecurityKey) marshal(comment string) (pub, rest []byte) {
	pub = k.pub.Marshal()
	name := Marshal(struct{ Type string }{k.pub.Type()})
	return pub, append(bytes.Clone(pub[len(name):]), Marshal(openSSHSecurityKey{Flags: k.Flags, Handle: k.Handle, Reserved: k.Reserved, Comment: comment})...)
}

// Signature puts together what a device returned for data: a signature in DER
// for ECDSA or the 64 bytes of Ed25519. It is verified, so that a wrong device
// or a broken answer is noticed here and not by the server.
func (k *SecurityKey) Signature(data []byte, flags byte, counter uint32, raw []byte) (*Signature, error) {
	sig := &Signature{Format: k.pub.Type(), Blob: raw, Rest: Marshal(skFields{Flags: flags, Counter: counter})}
	if want := k.Flags & (SKTouch | SKPIN); flags&want != want {
		return nil, errors.New("ssh: the security key left out the touch or the PIN")
	}
	check := k.pub
	switch p := k.pub.(type) {
	case *skECDSAPublicKey:
		var e struct{ R, S *big.Int }
		if rest, err := asn1.Unmarshal(raw, &e); err != nil || len(rest) > 0 {
			return nil, errors.New("ssh: malformed signature of a security key")
		}
		sig.Blob = Marshal(e)
		c := *p
		c.noTouchRequired = true // see above
		check = &c
	case *skEd25519PublicKey:
		if len(raw) != 64 {
			return nil, errors.New("ssh: malformed signature of a security key")
		}
		c := *p
		c.noTouchRequired = true
		check = &c
	}
	if err := check.Verify(data, sig); err != nil {
		return nil, err
	}
	return sig, nil
}

// SKMessage is the hash of data that the device signs.
func SKMessage(data []byte) [32]byte { return sha256.Sum256(data) }

// SkipKeyError is returned by a Signer that cannot sign, when the keys after it
// shall be tried all the same.
type SkipKeyError struct{ Err error }

func (e *SkipKeyError) Error() string { return e.Err.Error() }
func (e *SkipKeyError) Unwrap() error { return e.Err }
