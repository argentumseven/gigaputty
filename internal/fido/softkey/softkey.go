//go:build linux

// Package softkey is a security key made of software, for tests. It speaks
// CTAP2 as the device at the end of a USB cable does, and keeps its secrets
// nowhere safe.
package softkey

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type secret struct {
	rp      string
	alg     int64
	ec      *ecdsa.PrivateKey
	ed      ed25519.PrivateKey
	protect int64
}

// Key is one device.
type Key struct {
	Path     string
	PIN      string      // empty means that none is set
	Finger   bool        // it reads fingers, and knows this one
	OnlyES   bool        // no Ed25519, like older ones
	NoTouch  atomic.Bool // nobody is there to touch it
	Touches  atomic.Int32
	Canceled atomic.Int32
	Asked    atomic.Int32 // signatures and new keys that were asked for

	mu       sync.Mutex
	counter  uint32
	keys     map[string]*secret
	left     int
	agree    *ecdh.PrivateKey
	token    []byte
	listener net.Listener
}

// Plug connects a new device.
func Plug(t testing.TB, path string) *Key {
	t.Helper()
	l, err := net.Listen("unixpacket", path)
	if err != nil {
		t.Fatal(err)
	}
	k := &Key{Path: path, keys: map[string]*secret{}, left: 8, token: make([]byte, 32), listener: l}
	rand.Read(k.token)
	k.agree, _ = ecdh.P256().GenerateKey(rand.Reader)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go k.serve(c)
		}
	}()
	t.Cleanup(func() { l.Close() })
	return k
}

// Set changes the device while nothing else happens on it.
func (k *Key) Set(f func()) {
	k.mu.Lock()
	defer k.mu.Unlock()
	f()
}

func (k *Key) serve(c net.Conn) {
	defer c.Close()
	var wr sync.Mutex
	send := func(cid []byte, cmd byte, data []byte) {
		wr.Lock()
		defer wr.Unlock()
		f := make([]byte, 64)
		copy(f, cid)
		f[4] = cmd | 0x80
		binary.BigEndian.PutUint16(f[5:], uint16(len(data)))
		n := copy(f[7:], data)
		c.Write(f)
		for seq := byte(0); n < len(data); seq++ {
			f = make([]byte, 64)
			copy(f, cid)
			f[4] = seq
			n += copy(f[5:], data[n:])
			c.Write(f)
		}
	}
	var msg []byte
	var want int
	var cmd byte
	stop := make(chan struct{}, 1)
	buf := make([]byte, 65)
	for {
		n, err := c.Read(buf)
		if err != nil || n != 65 {
			// The socket can lose what was sent just before it was closed, a cancel
			// for example, which a cable does not.
			select {
			case stop <- struct{}{}:
			default:
			}
			return
		}
		cid, f := bytes.Clone(buf[1:5]), buf[5:]
		if f[0]&0x80 != 0 {
			cmd, want, msg = f[0]&0x7f, int(binary.BigEndian.Uint16(f[1:])), append([]byte(nil), f[3:]...)
		} else {
			msg = append(msg, f[1:]...)
		}
		if len(msg) < want {
			continue
		}
		data := bytes.Clone(msg[:want])
		switch cmd {
		case 0x06: // INIT
			send(cid, cmd, append(bytes.Clone(data[:8]), 1, 2, 3, 4, 2, 5, 4, 3, 0x04|0x08))
		case 0x11: // CANCEL
			k.Canceled.Add(1)
			select {
			case stop <- struct{}{}:
			default:
			}
		case 0x10: // CBOR
			go func() {
				status, out := k.command(data, func() bool {
					select {
					case <-stop:
					default:
					}
					for i := 0; ; i++ {
						send(cid, 0x3b, []byte{2})
						if !k.NoTouch.Load() && i > 0 {
							k.Touches.Add(1)
							return true
						}
						select {
						case <-stop:
							return false
						case <-time.After(20 * time.Millisecond):
						}
					}
				})
				r := []byte{status}
				if status == 0 && out != nil {
					r = encode(r, out)
				}
				send(cid, 0x10, r)
			}()
		default:
			send(cid, 0x3f, []byte{1})
		}
	}
}

func (k *Key) command(data []byte, touch func() bool) (byte, any) {
	k.mu.Lock()
	defer k.mu.Unlock()
	var in dict
	if len(data) > 1 {
		v, rest, err := decode(data[1:])
		m, ok := v.(dict)
		if err != nil || len(rest) > 0 || !ok {
			return 0x12, nil
		}
		in = m
	}
	switch data[0] {
	case 0x04: // what it can do
		opts := dict{{"rk", false}, {"up", true}, {"clientPin", k.PIN != ""}}
		if k.Finger { // short names come first
			opts = dict{opts[0], opts[1], {"uv", true}, opts[2]}
		}
		return 0, dict{{1, []any{"FIDO_2_0"}}, {2, []any{"credProtect"}}, {3, make([]byte, 16)}, {4, opts}, {5, 1200}, {6, []any{1}}}
	case 0x06:
		return k.pin(in)
	case 0x01:
		return k.create(in, touch)
	case 0x02:
		return k.sign(in, touch)
	}
	return 0x01, nil
}

// verified checks the PIN of a request or the finger.
func (k *Key) verified(hash []byte, auth any, options any) (bool, byte) {
	if a, ok := auth.([]byte); ok {
		h := hmac.New(sha256.New, k.token)
		h.Write(hash)
		if k.PIN == "" || !hmac.Equal(a, h.Sum(nil)[:16]) {
			return false, 0x33
		}
		return true, 0
	}
	if o, _ := options.(dict); o.get("uv") == true {
		if !k.Finger {
			return false, 0x2c
		}
		return true, 0
	}
	return false, 0
}

func (k *Key) authData(rp string, touched, verified bool, more []byte) []byte {
	k.counter++
	sum := sha256.Sum256([]byte(rp))
	flags := byte(0)
	if touched {
		flags |= 1
	}
	if verified {
		flags |= 4
	}
	if more != nil {
		flags |= 0x40 | 0x80
	}
	return append(binary.BigEndian.AppendUint32(append(sum[:], flags), k.counter), more...)
}

func (s *secret) sign(data []byte) []byte {
	if s.ed != nil {
		return ed25519.Sign(s.ed, data)
	}
	sum := sha256.Sum256(data)
	sig, _ := ecdsa.SignASN1(rand.Reader, s.ec, sum[:])
	return sig
}

func (k *Key) create(in dict, touch func() bool) (byte, any) {
	hash, _ := in.get(1).([]byte)
	rp, _ := in.get(2).(dict)
	id, _ := rp.get("id").(string)
	s := &secret{rp: id}
	list, _ := in.get(4).([]any)
	for _, x := range list {
		p, _ := x.(dict)
		alg, _ := p.get("alg").(int64)
		if s.alg == 0 && (alg == -7 || alg == -8 && !k.OnlyES) {
			s.alg = alg
		}
	}
	if s.alg == 0 {
		return 0x26, nil
	}
	if a, ok := in.get(8).([]byte); ok && len(a) == 0 { // a question which device is meant
		if !touch() {
			return 0x2d, nil
		}
		if k.PIN == "" {
			return 0x35, nil
		}
		return 0x31, nil
	}
	seen, code := k.verified(hash, in.get(8), in.get(7))
	if code != 0 {
		return code, nil
	}
	if k.PIN != "" && !seen {
		return 0x36, nil
	}
	ext, _ := in.get(6).(dict)
	s.protect, _ = ext.get("credProtect").(int64)
	k.Asked.Add(1)
	if !touch() {
		return 0x2d, nil
	}
	var public dict
	if s.alg == -8 {
		pub, priv, _ := ed25519.GenerateKey(rand.Reader)
		s.ed, public = priv, dict{{1, 1}, {3, -8}, {-1, 6}, {-2, []byte(pub)}}
	} else {
		s.ec, _ = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		point, _ := s.ec.PublicKey.Bytes()
		public = dict{{1, 2}, {3, -7}, {-1, 1}, {-2, point[1:33]}, {-3, point[33:]}}
	}
	handle := make([]byte, 64)
	rand.Read(handle)
	k.keys[string(handle)] = s
	more := append(make([]byte, 16), 0, byte(len(handle)))
	more = encode(append(more, handle...), public)
	out := dict{}
	if s.protect != 0 {
		out = dict{{"credProtect", s.protect}}
	}
	auth := k.authData(id, true, seen, encode(more, out))
	return 0, dict{{1, "packed"}, {2, auth}, {3, dict{{"alg", s.alg}, {"sig", s.sign(append(bytes.Clone(auth), hash...))}}}}
}

func (k *Key) sign(in dict, touch func() bool) (byte, any) {
	id, _ := in.get(1).(string)
	hash, _ := in.get(2).([]byte)
	seen, code := k.verified(hash, in.get(6), in.get(5))
	if code != 0 {
		return code, nil
	}
	list, _ := in.get(3).([]any)
	for _, x := range list {
		d, _ := x.(dict)
		handle, _ := d.get("id").([]byte)
		s := k.keys[string(handle)]
		if s == nil || s.rp != id || s.protect == 3 && !seen {
			continue
		}
		options, _ := in.get(5).(dict)
		need := options.get("up") != false
		if need {
			k.Asked.Add(1)
			if !touch() {
				return 0x2d, nil
			}
		}
		auth := k.authData(id, need, seen, nil)
		return 0, dict{{1, dict{{"id", handle}, {"type", "public-key"}}}, {2, auth}, {3, s.sign(append(bytes.Clone(auth), hash...))}}
	}
	return 0x2e, nil
}

func (k *Key) pin(in dict) (byte, any) {
	switch in.get(2) {
	case int64(1):
		return 0, dict{{3, k.left}}
	case int64(2):
		p := k.agree.PublicKey().Bytes()
		return 0, dict{{1, dict{{1, 2}, {3, -25}, {-1, 1}, {-2, p[1:33]}, {-3, p[33:]}}}}
	case int64(5):
		if k.PIN == "" {
			return 0x35, nil
		}
		if k.left == 0 {
			return 0x32, nil
		}
		other, _ := in.get(3).(dict)
		x, _ := other.get(-2).([]byte)
		y, _ := other.get(-3).([]byte)
		pub, err := ecdh.P256().NewPublicKey(append(append([]byte{4}, x...), y...))
		if err != nil {
			return 0x02, nil
		}
		z, _ := k.agree.ECDH(pub)
		shared := sha256.Sum256(z)
		block, _ := aes.NewCipher(shared[:])
		sent, _ := in.get(6).([]byte)
		if len(sent) != 16 {
			return 0x02, nil
		}
		got := make([]byte, 16)
		cipher.NewCBCDecrypter(block, make([]byte, 16)).CryptBlocks(got, sent)
		want := sha256.Sum256([]byte(k.PIN))
		if !bytes.Equal(got, want[:16]) {
			k.left--
			k.agree, _ = ecdh.P256().GenerateKey(rand.Reader)
			if k.left == 0 {
				return 0x32, nil
			}
			return 0x31, nil
		}
		k.left = 8
		out := make([]byte, 32)
		cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, k.token)
		return 0, dict{{2, out}}
	}
	return 0x3e, nil
}

// The part of CBOR that is needed.
type pair struct {
	k any
	v any
}
type dict []pair

func (d dict) get(key any) any {
	if n, ok := key.(int); ok {
		key = int64(n)
	}
	for _, p := range d {
		if p.k == key {
			return p.v
		}
	}
	return nil
}

func head(b []byte, kind byte, n uint64) []byte {
	switch {
	case n < 24:
		return append(b, kind<<5|byte(n))
	case n < 1<<8:
		return append(b, kind<<5|24, byte(n))
	case n < 1<<16:
		return binary.BigEndian.AppendUint16(append(b, kind<<5|25), uint16(n))
	}
	return binary.BigEndian.AppendUint32(append(b, kind<<5|26), uint32(n))
}

func encode(b []byte, v any) []byte {
	switch v := v.(type) {
	case int:
		return encode(b, int64(v))
	case int64:
		if v < 0 {
			return head(b, 1, uint64(-1-v))
		}
		return head(b, 0, uint64(v))
	case []byte:
		return append(head(b, 2, uint64(len(v))), v...)
	case string:
		return append(head(b, 3, uint64(len(v))), v...)
	case []any:
		b = head(b, 4, uint64(len(v)))
		for _, x := range v {
			b = encode(b, x)
		}
		return b
	case dict:
		b = head(b, 5, uint64(len(v)))
		for _, p := range v {
			b = encode(encode(b, p.k), p.v)
		}
		return b
	case bool:
		if v {
			return append(b, 0xf5)
		}
		return append(b, 0xf4)
	}
	panic("softkey: no such type")
}

var errCBOR = errors.New("softkey: malformed CBOR")

func decode(b []byte) (any, []byte, error) {
	if len(b) == 0 {
		return nil, nil, errCBOR
	}
	kind, n, size := b[0]>>5, uint64(b[0]&31), 0
	b = b[1:]
	if n >= 24 && n <= 27 && kind != 7 {
		size = 1 << (n - 24)
		if len(b) < size {
			return nil, nil, errCBOR
		}
		n = 0
		for _, x := range b[:size] {
			n = n<<8 | uint64(x)
		}
		b = b[size:]
	}
	switch kind {
	case 0:
		return int64(n), b, nil
	case 1:
		return -1 - int64(n), b, nil
	case 2, 3:
		if uint64(len(b)) < n {
			return nil, nil, errCBOR
		}
		if kind == 3 {
			return string(b[:n]), b[n:], nil
		}
		return bytes.Clone(b[:n]), b[n:], nil
	case 4:
		out := []any{}
		for ; n > 0; n-- {
			v, rest, err := decode(b)
			if err != nil {
				return nil, nil, err
			}
			out, b = append(out, v), rest
		}
		return out, b, nil
	case 5:
		out := dict{}
		for ; n > 0; n-- {
			k, rest, err := decode(b)
			if err != nil {
				return nil, nil, err
			}
			v, rest, err := decode(rest)
			if err != nil {
				return nil, nil, err
			}
			out, b = append(out, pair{k, v}), rest
		}
		return out, b, nil
	case 7:
		switch n {
		case 20:
			return false, b, nil
		case 21:
			return true, b, nil
		}
	}
	return nil, nil, errCBOR
}
