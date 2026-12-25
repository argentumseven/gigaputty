package fido

import (
	"bytes"
	"testing"
)

func FuzzNew(f *testing.F) {
	good := append(make([]byte, 53), 0, 2, 9, 9, 0xa4, 1, 1, 3, 0x27, 0x20, 6, 0x21, 0x58, 32)
	good[32] = 0x41
	good = append(good, bytes.Repeat([]byte{5}, 32)...)
	if c, err := parseNew(good, EdDSA); err != nil || !bytes.Equal(c.Handle, []byte{9, 9}) || len(c.Public) != 32 {
		f.Fatal(c, err)
	}
	for i := range good { // cut off anywhere
		if _, err := parseNew(good[:i], EdDSA); err == nil {
			f.Fatal(i)
		}
	}
	if _, err := parseNew(good, ES256); err != ErrKind {
		f.Fatal(err)
	}
	f.Add(good)
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, a := range []int{ES256, EdDSA} {
			if c, err := parseNew(b, a); err == nil && (len(c.Handle) == 0 || len(c.Public) != 32 && len(c.Public) != 65) {
				t.Errorf("%x", c)
			}
		}
	})
}
