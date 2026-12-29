package ssh1

import (
	"bytes"
	"crypto/rsa"
	"io"
	"math/big"
	"net"
	"strings"
	"testing"
)

// deaf is a connection to a server that says the same whatever it hears.
type deaf struct {
	net.Conn
	r io.Reader
	w io.Writer
}

func (d deaf) Read(b []byte) (int, error)  { return d.r.Read(b) }
func (d deaf) Write(b []byte) (int, error) { return d.w.Write(b) }

func meet(r io.Reader) error {
	_, err := NewClient(deaf{r: r, w: io.Discard}, &Config{User: "u", HostKey: func(*rsa.PublicKey) error { return nil }})
	return err
}

// hello is how a server begins, with these exponents in its keys.
func hello(e1, e2 *big.Int) []byte {
	var out bytes.Buffer
	out.WriteString("SSH-1.5-test\n")
	n := func(bits uint) *big.Int { v := new(big.Int).Lsh(big.NewInt(1), bits); return v.Sub(v, big.NewInt(105)) }
	var w writer
	w.Write(make([]byte, 8))
	w.u32(768)
	w.mpint(e1)
	w.mpint(n(768))
	w.u32(1024)
	w.mpint(e2)
	w.mpint(n(1024))
	w.u32(0)
	w.u32(1 << cipher3DES)
	w.u32(authRSA | authPassword)
	(&Client{conn: deaf{w: &out}}).writePacket(smsgPublicKey, w.Bytes())
	return out.Bytes()
}

func FuzzServer(f *testing.F) {
	f.Add(hello(big.NewInt(35), big.NewInt(65537)))
	f.Add([]byte("SSH-1.5-x\n\x00\x00\x00\x05"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if meet(bytes.NewReader(b)) == nil {
			t.Error("signed in without a key")
		}
		// The checksum keeps chance away from what is in the packet.
		var out bytes.Buffer
		out.WriteString("SSH-1.5-test\n")
		(&Client{conn: deaf{w: &out}}).writePacket(smsgPublicKey, b)
		meet(&out)
	})
}

// The exponent comes from the server. As a signed number it could be negative.
func TestExponent(t *testing.T) {
	if err := meet(bytes.NewReader(hello(big.NewInt(35), big.NewInt(65537)))); err == nil || strings.Contains(err.Error(), "malformed") {
		t.Error(err)
	}
	huge := new(big.Int).Lsh(big.NewInt(1), 63)
	for _, e := range []*big.Int{huge.Add(huge, big.NewInt(1)), big.NewInt(1 << 40), big.NewInt(1), big.NewInt(0)} {
		for _, b := range [][]byte{hello(e, big.NewInt(35)), hello(big.NewInt(35), e)} {
			if err := meet(bytes.NewReader(b)); err == nil || !strings.Contains(err.Error(), "malformed") {
				t.Errorf("%v: %v", e, err)
			}
		}
	}
}

type endless struct{ n int }

func (e *endless) Read(b []byte) (int, error) {
	for i := range b {
		b[i] = 'x'
	}
	if e.n += len(b); e.n > 10<<20 {
		return 0, io.EOF
	}
	return len(b), nil
}

// A line before the version has a limit.
func TestVersionLine(t *testing.T) {
	r := &endless{}
	if err := meet(r); err == nil || r.n > 1<<20 {
		t.Error("read", r.n, err)
	}
}
