// Package ssh1 is a minimal SSH protocol 1.5 client: password, RSA and TIS
// authentication, a pty and a shell or command.
//
// The protocol is broken by design (CRC-32 integrity, no forward secrecy
// guarantees) and is only here for equipment that offers nothing else.
package ssh1

import (
	"bufio"
	"bytes"
	"crypto/cipher"
	"crypto/des"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/big"
	"net"
	"strings"
	"sync"

	"golang.org/x/crypto/blowfish"
)

const (
	msgDisconnect       = 1
	smsgPublicKey       = 2
	cmsgSessionKey      = 3
	cmsgUser            = 4
	cmsgAuthRSA         = 6
	smsgAuthRSAChal     = 7
	cmsgAuthRSAResponse = 8
	cmsgAuthPassword    = 9
	cmsgRequestPTY      = 10
	cmsgWindowSize      = 11
	cmsgExecShell       = 12
	cmsgExecCmd         = 13
	smsgSuccess         = 14
	smsgFailure         = 15
	cmsgStdinData       = 16
	smsgStdoutData      = 17
	smsgStderrData      = 18
	cmsgEOF             = 19
	smsgExitStatus      = 20
	msgIgnore           = 32
	cmsgExitConfirm     = 33
	msgDebug            = 36
	cmsgAuthTIS         = 39
	smsgAuthTISChal     = 40
	cmsgAuthTISResponse = 41

	authRSA      = 1 << 2
	authPassword = 1 << 3
	authTIS      = 1 << 5

	cipherDES      = 2
	cipher3DES     = 3
	cipherBlowfish = 6

	maxPacket = 262144
)

// ErrAuth is returned when every authentication method failed.
var ErrAuth = errors.New("ssh1: authentication failed")

// Config describes a connection.
type Config struct {
	User string
	// HostKey must accept the server's RSA key.
	HostKey func(key *rsa.PublicKey) error
	// Password returns the password for the given attempt (0, 1, ...).
	Password func(attempt int) (string, error)
	// Challenge answers a TIS challenge. Optional.
	Challenge func(prompt string) (string, error)
	Keys      []*rsa.PrivateKey
	Version   string
	Log       func(string)
}

// Client is an authenticated connection with exactly one session.
type Client struct {
	conn          net.Conn
	r             *bufio.Reader
	wmu           sync.Mutex
	enc, dec      cryptor
	ServerVersion string
	CipherName    string
	HostKey       *rsa.PublicKey
	sessionID     [16]byte
	authMask      uint32
	pending       []byte
	exit          int
	done          bool
}

type cryptor interface{ crypt(b []byte) }

// NewClient performs the handshake and authentication on conn.
func NewClient(conn net.Conn, cfg *Config) (*Client, error) {
	c := &Client{conn: conn, r: bufio.NewReaderSize(conn, 32<<10), exit: -1}
	if cfg.Log == nil {
		cfg.Log = func(string) {}
	}
	if err := c.handshake(cfg); err != nil {
		return nil, err
	}
	if err := c.authenticate(cfg); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *Client) handshake(cfg *Config) error {
	for i := 0; ; i++ {
		b, err := c.r.ReadSlice('\n') // no longer than the buffer
		if err != nil {
			return fmt.Errorf("ssh1: reading version: %w", err)
		}
		line := string(b)
		if strings.HasPrefix(line, "SSH-") {
			c.ServerVersion = strings.TrimRight(line, "\r\n")
			break
		}
		if i > 50 {
			return errors.New("ssh1: no version string received")
		}
	}
	if !strings.HasPrefix(c.ServerVersion, "SSH-1.") {
		return fmt.Errorf("ssh1: server does not support protocol 1 (%q)", c.ServerVersion)
	}
	v := cfg.Version
	if v == "" {
		v = "GigaPuTTY"
	}
	if _, err := fmt.Fprintf(c.conn, "SSH-1.5-%s\n", v); err != nil {
		return err
	}

	typ, p, err := c.readPacket()
	if err != nil {
		return err
	}
	if typ != smsgPublicKey {
		return unexpected(typ)
	}
	rd := reader{b: p}
	cookie := rd.bytes(8)
	rd.u32()
	server := &rsa.PublicKey{}
	server.E, server.N = rd.exponent(), rd.mpint()
	rd.u32()
	host := &rsa.PublicKey{}
	host.E, host.N = rd.exponent(), rd.mpint()
	rd.u32() // protocol flags
	ciphers := rd.u32()
	c.authMask = rd.u32()
	if rd.err != nil || server.N.Sign() == 0 || host.N.Sign() == 0 {
		return errors.New("ssh1: malformed public key packet")
	}
	if host.N.BitLen() > 16384 || server.N.BitLen() > 16384 {
		return errors.New("ssh1: server key too large")
	}
	c.HostKey = host
	if err := cfg.HostKey(host); err != nil {
		return err
	}

	h := md5.New()
	h.Write(host.N.Bytes())
	h.Write(server.N.Bytes())
	h.Write(cookie)
	h.Sum(c.sessionID[:0])

	var kind byte
	switch {
	case ciphers&(1<<cipher3DES) != 0:
		kind, c.CipherName = cipher3DES, "3des (SSH-1)"
	case ciphers&(1<<cipherBlowfish) != 0:
		kind, c.CipherName = cipherBlowfish, "blowfish (SSH-1)"
	case ciphers&(1<<cipherDES) != 0:
		kind, c.CipherName = cipherDES, "des (SSH-1)"
	default:
		return errors.New("ssh1: no common cipher")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	masked := bytes.Clone(key)
	for i := range c.sessionID {
		masked[i] ^= c.sessionID[i]
	}
	inner, outer := server, host
	if server.N.BitLen() > host.N.BitLen() {
		inner, outer = host, server
	}
	enc, err := rsaEncrypt(inner, masked)
	if err == nil {
		enc, err = rsaEncrypt(outer, enc)
	}
	if err != nil {
		return err
	}
	var w writer
	w.WriteByte(kind)
	w.Write(cookie)
	w.mpint(new(big.Int).SetBytes(enc))
	w.u32(0)
	if err := c.writePacket(cmsgSessionKey, w.Bytes()); err != nil {
		return err
	}
	if c.enc, err = newCryptor(kind, key, true); err != nil {
		return err
	}
	if c.dec, err = newCryptor(kind, key, false); err != nil {
		return err
	}
	return c.expectSuccess()
}

func (c *Client) authenticate(cfg *Config) error {
	ok, err := c.request(cmsgUser, str(cfg.User))
	if ok || err != nil {
		return err
	}
	if c.authMask&authRSA != 0 {
		for _, k := range cfg.Keys {
			if ok, err := c.tryRSA(k); ok || err != nil {
				return err
			}
		}
	}
	if c.authMask&authTIS != 0 && cfg.Challenge != nil {
		if err := c.writePacket(cmsgAuthTIS, nil); err != nil {
			return err
		}
		typ, p, err := c.readPacket()
		if err != nil {
			return err
		}
		if typ == smsgAuthTISChal {
			rd := reader{b: p}
			answer, err := cfg.Challenge(string(rd.str()))
			if err != nil {
				return err
			}
			if ok, err := c.request(cmsgAuthTISResponse, str(answer)); ok || err != nil {
				return err
			}
		} else if typ != smsgFailure {
			return unexpected(typ)
		}
	}
	if c.authMask&authPassword != 0 && cfg.Password != nil {
		for i := 0; i < 3; i++ {
			pw, err := cfg.Password(i)
			if err != nil {
				return err
			}
			if ok, err := c.request(cmsgAuthPassword, str(pw)); ok || err != nil {
				return err
			}
			cfg.Log("password rejected")
		}
	}
	return ErrAuth
}

func (c *Client) tryRSA(k *rsa.PrivateKey) (bool, error) {
	var w writer
	w.mpint(k.N)
	if err := c.writePacket(cmsgAuthRSA, w.Bytes()); err != nil {
		return false, err
	}
	typ, p, err := c.readPacket()
	if err != nil || typ == smsgFailure {
		return false, err
	}
	if typ != smsgAuthRSAChal {
		return false, unexpected(typ)
	}
	rd := reader{b: p}
	size := (k.N.BitLen() + 7) / 8
	ct := rd.mpint()
	if rd.err != nil || ct.Cmp(k.N) >= 0 {
		return false, errors.New("ssh1: malformed RSA challenge")
	}
	resp := make([]byte, 16)
	if plain, err := rsa.DecryptPKCS1v15(rand.Reader, k, ct.FillBytes(make([]byte, size))); err == nil && len(plain) <= 32 {
		h := md5.New()
		h.Write(new(big.Int).SetBytes(plain).FillBytes(make([]byte, 32)))
		h.Write(c.sessionID[:])
		h.Sum(resp[:0])
	}
	return c.request(cmsgAuthRSAResponse, resp)
}

// RequestPTY allocates a terminal.
func (c *Client) RequestPTY(term string, cols, rows int) error {
	var w writer
	w.Write(str(term))
	for _, v := range []int{rows, cols, 0, 0} {
		w.u32(uint32(v))
	}
	w.WriteByte(0)
	ok, err := c.request(cmsgRequestPTY, w.Bytes())
	if err == nil && !ok {
		err = errors.New("ssh1: server refused to allocate a terminal")
	}
	return err
}

// Start runs command, or a login shell when command is empty.
func (c *Client) Start(command string) error {
	if command != "" {
		return c.writePacket(cmsgExecCmd, str(command))
	}
	return c.writePacket(cmsgExecShell, nil)
}

// Resize reports a new window size.
func (c *Client) Resize(cols, rows int) error {
	var w writer
	for _, v := range []int{rows, cols, 0, 0} {
		w.u32(uint32(v))
	}
	return c.writePacket(cmsgWindowSize, w.Bytes())
}

// Ignore sends a no-op packet, used as a keepalive.
func (c *Client) Ignore() error { return c.writePacket(msgIgnore, str("")) }

func (c *Client) Read(b []byte) (int, error) {
	for len(c.pending) == 0 {
		if c.done {
			return 0, io.EOF
		}
		typ, p, err := c.readPacket()
		if err != nil {
			return 0, err
		}
		rd := reader{b: p}
		switch typ {
		case smsgStdoutData, smsgStderrData:
			c.pending = rd.str()
		case smsgExitStatus:
			c.exit = int(rd.u32())
			c.done = true
			c.writePacket(cmsgExitConfirm, nil)
		}
	}
	n := copy(b, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

func (c *Client) Write(b []byte) (int, error) {
	total := 0
	for len(b) > 0 {
		n := min(len(b), 4096)
		var w writer
		w.u32(uint32(n))
		w.Write(b[:n])
		if err := c.writePacket(cmsgStdinData, w.Bytes()); err != nil {
			return total, err
		}
		total += n
		b = b[n:]
	}
	return total, nil
}

// CloseWrite sends EOF to the remote process.
func (c *Client) CloseWrite() error { return c.writePacket(cmsgEOF, nil) }

// ExitStatus is the remote exit code, or -1 when unknown.
func (c *Client) ExitStatus() int { return c.exit }

func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) request(typ byte, p []byte) (bool, error) {
	if err := c.writePacket(typ, p); err != nil {
		return false, err
	}
	t, _, err := c.readPacket()
	switch {
	case err != nil:
		return false, err
	case t == smsgSuccess:
		return true, nil
	case t == smsgFailure:
		return false, nil
	}
	return false, unexpected(t)
}

func (c *Client) expectSuccess() error {
	typ, _, err := c.readPacket()
	if err != nil {
		return err
	}
	if typ != smsgSuccess {
		return unexpected(typ)
	}
	return nil
}

func unexpected(typ byte) error { return fmt.Errorf("ssh1: unexpected message type %d", typ) }

// checksum is CRC-32 with a zero initial value and no final inversion.
func checksum(b []byte) uint32 { return ^crc32.Update(0xffffffff, crc32.IEEETable, b) }

func (c *Client) writePacket(typ byte, data []byte) error {
	n := 1 + len(data) + 4
	pad := 8 - n%8
	buf := make([]byte, 4+pad+n)
	binary.BigEndian.PutUint32(buf, uint32(n))
	body := buf[4:]
	if _, err := rand.Read(body[:pad]); err != nil {
		return err
	}
	body[pad] = typ
	copy(body[pad+1:], data)
	binary.BigEndian.PutUint32(body[len(body)-4:], checksum(body[:len(body)-4]))
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.enc != nil {
		c.enc.crypt(body)
	}
	_, err := c.conn.Write(buf)
	return err
}

func (c *Client) readPacket() (byte, []byte, error) {
	for {
		var lb [4]byte
		if _, err := io.ReadFull(c.r, lb[:]); err != nil {
			return 0, nil, err
		}
		n := binary.BigEndian.Uint32(lb[:])
		if n < 5 || n > maxPacket {
			return 0, nil, errors.New("ssh1: invalid packet length")
		}
		pad := 8 - n%8
		body := make([]byte, pad+n)
		if _, err := io.ReadFull(c.r, body); err != nil {
			return 0, nil, err
		}
		if c.dec != nil {
			c.dec.crypt(body)
		}
		var sum [4]byte
		binary.BigEndian.PutUint32(sum[:], checksum(body[:len(body)-4]))
		if subtle.ConstantTimeCompare(sum[:], body[len(body)-4:]) != 1 {
			return 0, nil, errors.New("ssh1: packet checksum mismatch")
		}
		typ, data := body[pad], body[pad+1:len(body)-4]
		switch typ {
		case msgIgnore, msgDebug:
			continue
		case msgDisconnect:
			rd := reader{b: data}
			return 0, nil, fmt.Errorf("ssh1: disconnected by server: %s", rd.str())
		}
		return typ, data, nil
	}
}

// rsaEncrypt is PKCS #1 v1.5 encryption without the key size floor of
// crypto/rsa: SSH-1 server keys are typically 768 bits.
func rsaEncrypt(k *rsa.PublicKey, msg []byte) ([]byte, error) {
	size := (k.N.BitLen() + 7) / 8
	if len(msg) > size-11 {
		return nil, errors.New("ssh1: server key too short")
	}
	em := make([]byte, size)
	em[1] = 2
	ps := em[2 : size-len(msg)-1]
	if _, err := rand.Read(ps); err != nil {
		return nil, err
	}
	for i := range ps {
		for ps[i] == 0 {
			if _, err := rand.Read(ps[i : i+1]); err != nil {
				return nil, err
			}
		}
	}
	copy(em[size-len(msg):], msg)
	m := new(big.Int).SetBytes(em)
	return m.Exp(m, big.NewInt(int64(k.E)), k.N).FillBytes(make([]byte, size)), nil
}

type cbcChain []cipher.BlockMode

func (c cbcChain) crypt(b []byte) {
	for _, m := range c {
		m.CryptBlocks(b, b)
	}
}

// swapped wraps SSH-1 Blowfish, which reads each 32-bit word little endian.
type swapped struct{ m cipher.BlockMode }

func (s swapped) crypt(b []byte) {
	swapWords(b)
	s.m.CryptBlocks(b, b)
	swapWords(b)
}

func swapWords(b []byte) {
	for i := 0; i+4 <= len(b); i += 4 {
		b[i], b[i+1], b[i+2], b[i+3] = b[i+3], b[i+2], b[i+1], b[i]
	}
}

func newCryptor(kind byte, key []byte, encrypt bool) (cryptor, error) {
	iv := make([]byte, 8)
	mode := func(b cipher.Block, enc bool) cipher.BlockMode {
		if enc {
			return cipher.NewCBCEncrypter(b, iv)
		}
		return cipher.NewCBCDecrypter(b, iv)
	}
	switch kind {
	case cipherBlowfish:
		b, err := blowfish.NewCipher(key)
		if err != nil {
			return nil, err
		}
		return swapped{mode(b, encrypt)}, nil
	case cipherDES:
		b, err := des.NewCipher(key[:8])
		if err != nil {
			return nil, err
		}
		return cbcChain{mode(b, encrypt)}, nil
	case cipher3DES:
		// Three separate CBC layers, not one CBC around EDE.
		var k [3]cipher.Block
		for i := range k {
			var err error
			if k[i], err = des.NewCipher(key[i*8 : i*8+8]); err != nil {
				return nil, err
			}
		}
		if encrypt {
			return cbcChain{mode(k[0], true), mode(k[1], false), mode(k[2], true)}, nil
		}
		return cbcChain{mode(k[2], false), mode(k[1], true), mode(k[0], false)}, nil
	}
	return nil, errors.New("ssh1: unsupported cipher")
}

type writer struct{ bytes.Buffer }

func (w *writer) u32(v uint32) { w.Write(binary.BigEndian.AppendUint32(nil, v)) }
func (w *writer) mpint(v *big.Int) {
	w.Write(binary.BigEndian.AppendUint16(nil, uint16(v.BitLen())))
	w.Write(v.Bytes())
}

func str(s string) []byte {
	return append(binary.BigEndian.AppendUint32(nil, uint32(len(s))), s...)
}

type reader struct {
	b   []byte
	err error
}

func (r *reader) bytes(n int) []byte {
	if n < 0 || n > len(r.b) {
		r.err = errors.New("ssh1: short packet")
		return make([]byte, min(max(n, 0), 8))
	}
	v := r.b[:n]
	r.b = r.b[n:]
	return v
}

func (r *reader) u32() uint32 { return binary.BigEndian.Uint32(r.bytes(4)) }
func (r *reader) str() []byte {
	n := r.u32()
	if n > maxPacket {
		r.err = errors.New("ssh1: string too long")
		return nil
	}
	return r.bytes(int(n))
}

// exponent reads one with the limits of crypto/rsa.
func (r *reader) exponent() int {
	e := r.mpint()
	if e.BitLen() > 31 || e.Int64() < 2 {
		r.err = errors.New("ssh1: malformed exponent")
		return 0
	}
	return int(e.Int64())
}

func (r *reader) mpint() *big.Int {
	bits := int(binary.BigEndian.Uint16(r.bytes(2)))
	n := (bits + 7) / 8
	if n > len(r.b) {
		r.err = errors.New("ssh1: short packet")
		return new(big.Int)
	}
	return new(big.Int).SetBytes(r.bytes(n))
}
