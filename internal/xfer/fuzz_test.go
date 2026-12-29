package xfer

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

type fuzzSink struct{ t *testing.T }

func (s fuzzSink) Create(name string, _ int64, _ time.Time) (io.WriteCloser, error) {
	if name == "" || strings.ContainsAny(name, "\x00") {
		s.t.Errorf("a file named %q", name)
	}
	return closer{io.Discard}, nil
}

// Whoever is at the other end decides what a transfer consists of.
func FuzzReceive(f *testing.F) {
	defer func(d time.Duration) { underWay = d }(underWay)
	underWay = 0
	z := func(fn func(ctx context.Context, p *Port)) []byte {
		var b bytes.Buffer
		p := NewPort(&b)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		fn(ctx, p)
		return b.Bytes()
	}
	f.Add(z(func(ctx context.Context, p *Port) {
		s := newZ(ctx, p)
		s.sendHex(zRQINIT, [4]byte{})
		s.sendHex(zFILE, [4]byte{})
		s.sendHex(zDATA, [4]byte{})
		s.sendHex(zEOF, [4]byte{})
		s.sendHex(zFIN, [4]byte{})
	}))
	f.Add([]byte("**\x18B00000000000000\r\n\x11"))
	f.Add(append([]byte("\x01\x00\xffname\x005 0 0\x00"), make([]byte, 130)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel() // what has come is still read
		for _, receive := range []func(p *Port) error{
			func(p *Port) error { return ReceiveZ(ctx, p, fuzzSink{t}) },
			func(p *Port) error { return ReceiveY(ctx, p, fuzzSink{t}) },
			func(p *Port) error { return ReceiveX(ctx, p, io.Discard, "x") },
		} {
			p := NewPort(io.Discard)
			p.buf = bytes.Clone(b)
			receive(p)
		}
	})
}
