package fido

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
)

func random(b []byte) { rand.Read(b) }

var errAnswer = errors.New("the security key returned an answer that makes no sense")

// parseNew reads the key out of the authenticator data of a new credential: 32
// bytes hash of the application, flags, counter, 16 bytes kind of device, length
// and handle, and the key in COSE. Extensions can follow.
func parseNew(auth []byte, algorithm int) (*Credential, error) {
	if len(auth) < 55 || auth[32]&0x40 == 0 {
		return nil, errAnswer
	}
	n := int(binary.BigEndian.Uint16(auth[53:]))
	if n == 0 || n > 1023 || len(auth) < 55+n {
		return nil, errAnswer
	}
	c := &Credential{Handle: append([]byte(nil), auth[55:55+n]...)}
	key, err := coseKey(auth[55+n:])
	if err != nil {
		return nil, err
	}
	if key.ints[3] != int64(algorithm) {
		return nil, ErrKind
	}
	x, y := key.blobs[-2], key.blobs[-3]
	switch {
	case algorithm == ES256 && key.ints[1] == 2 && key.ints[-1] == 1 && len(x) == 32 && len(y) == 32:
		c.Public = append(append([]byte{4}, x...), y...)
	case algorithm == EdDSA && key.ints[1] == 1 && key.ints[-1] == 6 && len(x) == 32:
		c.Public = append([]byte(nil), x...)
	default:
		return nil, errAnswer
	}
	return c, nil
}

type cose struct {
	ints  map[int64]int64
	blobs map[int64][]byte
}

// coseKey reads a CBOR map with whole numbers as names, and with numbers and
// byte strings as values, which is all that such keys have.
func coseKey(b []byte) (*cose, error) {
	item := func() (kind byte, n uint64, ok bool) {
		if len(b) == 0 {
			return 0, 0, false
		}
		kind, n = b[0]>>5, uint64(b[0]&31)
		b = b[1:]
		if n < 24 {
			return kind, n, true
		}
		size := 1 << (n - 24)
		if n > 26 || len(b) < size {
			return 0, 0, false
		}
		n = 0
		for _, x := range b[:size] {
			n = n<<8 | uint64(x)
		}
		b = b[size:]
		return kind, n, true
	}
	number := func(kind byte, n uint64) (int64, bool) {
		if kind == 1 {
			return -1 - int64(n), true
		}
		return int64(n), kind == 0
	}
	kind, n, ok := item()
	if !ok || kind != 5 || n > 16 {
		return nil, errAnswer
	}
	out := &cose{map[int64]int64{}, map[int64][]byte{}}
	for ; n > 0; n-- {
		kind, v, ok := item()
		name, whole := number(kind, v)
		if !ok || !whole {
			return nil, errAnswer
		}
		if kind, v, ok = item(); !ok {
			return nil, errAnswer
		}
		if value, whole := number(kind, v); whole {
			out.ints[name] = value
		} else if kind == 2 && uint64(len(b)) >= v {
			out.blobs[name] = b[:v]
			b = b[v:]
		} else {
			return nil, errAnswer
		}
	}
	return out, nil
}
