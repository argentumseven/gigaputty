package xfer

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"
	"time"
)

// Frame types.
const (
	zRQINIT = iota
	zRINIT
	zSINIT
	zACK
	zFILE
	zSKIP
	zNAK
	zABORT
	zFIN
	zRPOS
	zDATA
	zEOF
	zFERR
	zCRC
	zCHALLENGE
	zCOMPL
	zCAN
	zFREECNT
	zCOMMAND
)

const (
	zPAD  = '*'
	zDLE  = 0x18
	zBIN  = 'A'
	zHEX  = 'B'
	zBI32 = 'C'

	// Subpacket ends: last, more without reply, more with reply, wait.
	zCRCE = 'h'
	zCRCG = 'i'
	zCRCQ = 'j'
	zCRCW = 'k'

	canFDX  = 0x01
	canOVIO = 0x02
	canFC32 = 0x20
	escCTL  = 0x40
)

// Detector finds the start of a ZMODEM transfer in terminal output.
type Detector struct{ n int }

var zIntro = []byte("**\x18B0")

// Find returns the direction ("receive" when the remote side sends, "send"
// when it waits for files) and the offset of the first byte after the intro.
// The intro itself must be fed to the port with Intro.
func (d *Detector) Find(b []byte) (mode string, end int) {
	for i, c := range b {
		if d.n == len(zIntro) {
			d.n = 0
			switch c {
			case '0':
				return "receive", i + 1
			case '1':
				return "send", i + 1
			}
		}
		switch {
		case c == zIntro[d.n]:
			d.n++
		case c == '*':
			if d.n != 2 {
				d.n = 1
			}
		default:
			d.n = 0
		}
	}
	return "", 0
}

// Intro is the detected header start.
func Intro(mode string) []byte {
	if mode == "send" {
		return append(append([]byte(nil), zIntro...), '1')
	}
	return append(append([]byte(nil), zIntro...), '0')
}

type header struct {
	kind  byte
	data  [4]byte
	crc32 bool // data subpackets that follow use CRC-32
}

func (h header) pos() int64 { return int64(binary.LittleEndian.Uint32(h.data[:])) }

func posData(n int64) (d [4]byte) {
	binary.LittleEndian.PutUint32(d[:], uint32(n))
	return d
}

type zmodem struct {
	*Port
	ctx    context.Context
	fc32   bool
	escAll bool
	bufLen int64
	out    *bufio.Writer
	prev   byte
}

func newZ(ctx context.Context, p *Port) *zmodem {
	return &zmodem{Port: p, ctx: ctx, out: bufio.NewWriterSize(p.w, 16<<10)}
}

func (z *zmodem) sendHex(kind byte, data [4]byte) error {
	b := append([]byte{kind}, data[:]...)
	c := crc16(0, b...)
	b = append(b, byte(c>>8), byte(c))
	s := "**\x18B" + hex.EncodeToString(b) + "\r\x8a"
	if kind != zFIN && kind != zACK {
		s += "\x11"
	}
	z.out.WriteString(s)
	return z.out.Flush()
}

func (z *zmodem) esc(c byte) {
	e := false
	switch c {
	case zDLE, 0x10, 0x11, 0x13, 0x90, 0x91, 0x93:
		e = true
	case 0x0d, 0x8d:
		e = z.escAll || z.prev&0x7f == '@'
	default:
		e = z.escAll && c&0x60 == 0
	}
	if e {
		z.out.WriteByte(zDLE)
		c ^= 0x40
	}
	z.out.WriteByte(c)
	z.prev = c
}

func (z *zmodem) sum(b []byte) []byte {
	if z.fc32 {
		return binary.LittleEndian.AppendUint32(nil, crc32.ChecksumIEEE(b))
	}
	c := crc16(0, b...)
	return []byte{byte(c >> 8), byte(c)}
}

func (z *zmodem) sendBin(kind byte, data [4]byte) {
	enc := byte(zBIN)
	if z.fc32 {
		enc = zBI32
	}
	z.out.Write([]byte{zPAD, zDLE, enc})
	b := append([]byte{kind}, data[:]...)
	for _, c := range append(b, z.sum(b)...) {
		z.esc(c)
	}
}

func (z *zmodem) sendData(b []byte, end byte) {
	for _, c := range b {
		z.esc(c)
	}
	z.out.Write([]byte{zDLE, end})
	for _, c := range z.sum(append(append([]byte(nil), b...), end)) {
		z.esc(c)
	}
	if end == zCRCW {
		z.out.WriteByte(0x11)
	}
}

const frameEnd = 0x100

var errGarbled = errors.New("garbled data")

// read returns a decoded byte or a frame end marker.
func (z *zmodem) read(timeout time.Duration) (int, error) {
	for {
		c, err := z.readByte(z.ctx, timeout)
		if err != nil {
			return 0, err
		}
		switch c {
		case 0x11, 0x13, 0x91, 0x93:
			continue
		case zDLE:
		default:
			return int(c), nil
		}
		for cans := 1; ; {
			if c, err = z.readByte(z.ctx, timeout); err != nil {
				return 0, err
			}
			if c == zDLE {
				if cans++; cans >= 5 {
					return 0, ErrCanceled
				}
				continue
			}
			break
		}
		switch {
		case c == zCRCE || c == zCRCG || c == zCRCQ || c == zCRCW:
			return frameEnd | int(c), nil
		case c == 'l':
			return 0x7f, nil
		case c == 'm':
			return 0xff, nil
		case c&0x60 == 0x40:
			return int(c ^ 0x40), nil
		}
		return 0, errGarbled
	}
}

// header waits for the next frame header.
func (z *zmodem) header(timeout time.Duration) (header, error) {
	deadline := time.Now().Add(timeout)
	for cans := 0; ; {
		left := time.Until(deadline)
		if left <= 0 {
			return header{}, errTimeout
		}
		c, err := z.readByte(z.ctx, left)
		if err != nil {
			return header{}, err
		}
		if c == zDLE {
			if cans++; cans >= 5 {
				return header{}, ErrCanceled
			}
			continue
		}
		cans = 0
		if c != zPAD {
			continue
		}
		for c == zPAD {
			if c, err = z.readByte(z.ctx, left); err != nil {
				return header{}, err
			}
		}
		if c != zDLE {
			continue
		}
		if c, err = z.readByte(z.ctx, left); err != nil {
			return header{}, err
		}
		var raw []byte
		h := header{}
		switch c {
		case zHEX:
			var x [14]byte
			for i := range x {
				b, err := z.readByte(z.ctx, left)
				if err != nil {
					return h, err
				}
				x[i] = b & 0x7f
			}
			raw = make([]byte, 7)
			if _, err := hex.Decode(raw, x[:]); err != nil {
				continue
			}
			if crc16(0, raw...) != 0 {
				continue
			}
			// A line end belongs to the header; data may follow it.
			for _, want := range [2]byte{'\r', '\n'} {
				b, err := z.readByte(z.ctx, 100*time.Millisecond)
				if err != nil {
					break
				}
				if b&0x7f != want {
					z.buf = append([]byte{b}, z.buf...)
					break
				}
			}
		case zBIN, zBI32:
			n := 7
			if c == zBI32 {
				n, h.crc32 = 9, true
			}
			for len(raw) < n {
				v, err := z.read(left)
				if err != nil && !errors.Is(err, errGarbled) {
					return h, err
				}
				if err != nil || v >= frameEnd {
					break
				}
				raw = append(raw, byte(v))
			}
			if len(raw) < n {
				continue
			}
			if h.crc32 {
				if crc32.ChecksumIEEE(raw[:5]) != binary.LittleEndian.Uint32(raw[5:]) {
					continue
				}
			} else if crc16(0, raw...) != 0 {
				continue
			}
		default:
			continue
		}
		h.kind = raw[0]
		copy(h.data[:], raw[1:5])
		return h, nil
	}
}

// subpacket reads data up to a frame end.
func (z *zmodem) subpacket(fc32 bool) (data []byte, end byte, err error) {
	for {
		v, err := z.read(20 * time.Second)
		if err != nil {
			return nil, 0, err
		}
		if v < frameEnd {
			if len(data) > 32<<10 {
				return nil, 0, errGarbled
			}
			data = append(data, byte(v))
			continue
		}
		end = byte(v)
		n := 2
		if fc32 {
			n = 4
		}
		sum := make([]byte, n)
		for i := range sum {
			v, err := z.read(20 * time.Second)
			if err != nil {
				return nil, 0, err
			}
			if v >= frameEnd {
				return nil, 0, errGarbled
			}
			sum[i] = byte(v)
		}
		check := append(append([]byte(nil), data...), end)
		if fc32 && crc32.ChecksumIEEE(check) != binary.LittleEndian.Uint32(sum) ||
			!fc32 && crc16(crc16(0, check...), sum...) != 0 {
			return nil, 0, errGarbled
		}
		return data, end, nil
	}
}

var errGaveUp = errors.New("the other side did not finish sending")

// ReceiveZ receives files with ZMODEM.
func ReceiveZ(ctx context.Context, p *Port, sink Sink) (err error) {
	z := newZ(ctx, p)
	defer func() {
		// After a batch that ended the other side reads commands again.
		if err != nil && !errors.Is(err, ErrCanceled) && !errors.Is(err, errGaveUp) {
			p.Cancel()
		}
	}()
	ready := [4]byte{3: canFDX | canOVIO | canFC32}
	if err := z.sendHex(zRINIT, ready); err != nil {
		return err
	}
	var left []string // files that the other side gave up
	for tries := 0; ; {
		h, err := z.header(10 * time.Second)
		if errors.Is(err, errTimeout) {
			if tries++; tries > 5 {
				return err
			}
			if err := z.sendHex(zRINIT, ready); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		tries = 0
		switch h.kind {
		case zRQINIT, zEOF, zDATA:
			err = z.sendHex(zRINIT, ready)
		case zSINIT:
			if _, _, err := z.subpacket(h.crc32); err != nil {
				z.sendHex(zNAK, [4]byte{})
				continue
			}
			err = z.sendHex(zACK, [4]byte{})
		case zCHALLENGE:
			err = z.sendHex(zACK, h.data)
		case zFREECNT:
			err = z.sendHex(zACK, [4]byte{0xff, 0xff, 0xff, 0x7f})
		case zFIN:
			if err := z.sendHex(zFIN, [4]byte{}); err != nil {
				return err
			}
			for range 2 { // "OO"
				c, err := z.readByte(ctx, 500*time.Millisecond)
				if err != nil {
					break
				}
				if c != 'O' {
					p.buf = append([]byte{c}, p.buf...)
					break
				}
			}
			if len(left) > 0 {
				return fmt.Errorf("%w: %s", errGaveUp, strings.Join(left, ", "))
			}
			return nil
		case zABORT, zCAN, zFERR:
			return ErrCanceled
		case zFILE:
			info, _, err := z.subpacket(h.crc32)
			if errors.Is(err, errGarbled) || errors.Is(err, errTimeout) {
				z.sendHex(zNAK, [4]byte{})
				continue
			}
			if err != nil {
				return err
			}
			name, size, mod := parseInfo(info)
			w, err := sink.Create(name, size, mod)
			if errors.Is(err, ErrSkip) {
				if err := z.sendHex(zSKIP, [4]byte{}); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			if err := closeFile(w, z.receive(w, name, size)); errors.Is(err, errGaveUp) {
				left = append(left, name)
			} else if err != nil {
				return err
			}
			err = z.sendHex(zRINIT, ready)
			if err != nil {
				return err
			}
		case zCOMMAND: // never run anything for the remote side
			z.subpacket(h.crc32)
			err = z.sendHex(zCOMPL, [4]byte{1})
		}
		if err != nil {
			return err
		}
	}
}

func (z *zmodem) receive(w io.Writer, name string, size int64) error {
	var pos int64
	errs := 0
	resume := func() error {
		if errs++; errs > 30 {
			return errors.New("too many transmission errors")
		}
		return z.sendHex(zRPOS, posData(pos))
	}
	if err := z.sendHex(zRPOS, posData(0)); err != nil {
		return err
	}
	for {
		h, err := z.header(15 * time.Second)
		if errors.Is(err, errTimeout) {
			if err := resume(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		switch h.kind {
		case zEOF:
			if h.pos() != pos&0xffffffff {
				continue // refers to data that is sent again
			}
			z.report(name, size, pos, true)
			return nil
		case zFILE: // our position reply was lost
			z.subpacket(h.crc32)
			if err := resume(); err != nil {
				return err
			}
		case zSKIP:
			return errGaveUp
		case zFIN, zABORT, zCAN, zFERR:
			return ErrCanceled
		case zDATA:
			if h.pos() != pos&0xffffffff {
				if err := resume(); err != nil {
					return err
				}
				continue
			}
			for more := true; more; {
				data, end, err := z.subpacket(h.crc32)
				if errors.Is(err, errGarbled) || errors.Is(err, errTimeout) {
					if err := resume(); err != nil {
						return err
					}
					break
				}
				if err != nil {
					return err
				}
				if _, err := w.Write(data); err != nil {
					return err
				}
				pos += int64(len(data))
				errs = 0
				z.report(name, size, pos, false)
				if end == zCRCQ || end == zCRCW {
					if err := z.sendHex(zACK, posData(pos)); err != nil {
						return err
					}
				}
				more = end == zCRCG || end == zCRCQ
			}
		}
	}
}

// SendZ sends files with ZMODEM. The receiver must have been started, or
// start on seeing the request.
func SendZ(ctx context.Context, p *Port, files []File) (err error) {
	z := newZ(ctx, p)
	defer func() {
		if err != nil && !errors.Is(err, ErrCanceled) {
			p.Cancel()
		}
	}()
	if err := z.start(); err != nil {
		return err
	}
	for _, f := range files {
		if err := z.send(f); err != nil {
			return err
		}
	}
	for range 4 {
		if err := z.sendHex(zFIN, [4]byte{}); err != nil {
			return err
		}
		h, err := z.header(10 * time.Second)
		if err != nil && !errors.Is(err, errTimeout) {
			return err
		}
		if err == nil && h.kind == zFIN {
			break
		}
	}
	return z.write('O', 'O')
}

func (z *zmodem) start() error {
	for range 6 {
		h, err := z.header(10 * time.Second)
		if errors.Is(err, errTimeout) {
			if err := z.sendHex(zRQINIT, [4]byte{}); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		switch h.kind {
		case zRINIT:
			z.fc32 = h.data[3]&canFC32 != 0
			z.escAll = h.data[3]&escCTL != 0
			z.bufLen = int64(binary.LittleEndian.Uint16(h.data[:2]))
			if z.bufLen == 0 && h.data[3]&canOVIO == 0 {
				z.bufLen = 1024
			}
			return nil
		case zCHALLENGE:
			if err := z.sendHex(zACK, h.data); err != nil {
				return err
			}
		case zFIN, zABORT, zCAN, zFERR:
			return ErrCanceled
		}
	}
	return errTimeout
}

func (z *zmodem) send(f File) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()

	offer := func() error {
		z.sendBin(zFILE, [4]byte{3: 1}) // binary
		z.sendData(fileInfo(f), zCRCW)
		return z.out.Flush()
	}
	if err := offer(); err != nil {
		return err
	}
	pos := int64(-1)
	for tries := 0; pos < 0; {
		h, err := z.header(10 * time.Second)
		if errors.Is(err, errTimeout) || err == nil && (h.kind == zNAK || h.kind == zRINIT) {
			if tries++; tries > 6 {
				return errTimeout
			}
			if err == nil && h.kind == zRINIT && z.pending() {
				continue // duplicate, the real answer follows
			}
			if err := offer(); err != nil {
				return err
			}
			continue
		}
		if err != nil {
			return err
		}
		switch h.kind {
		case zRPOS:
			pos = h.pos()
		case zSKIP:
			return nil
		case zCRC:
			sum := crc32.NewIEEE()
			if _, err := io.Copy(sum, r); err != nil {
				return err
			}
			if err := z.sendHex(zCRC, posData(int64(sum.Sum32()))); err != nil {
				return err
			}
		case zFIN, zABORT, zCAN, zFERR:
			return ErrCanceled
		}
	}

	block := make([]byte, 1024)
	for restarts := 0; ; restarts++ {
		if restarts > 100 {
			return errors.New("too many transmission errors")
		}
		next, err := z.stream(f, r, pos, block)
		if err != nil || next < 0 {
			return err
		}
		pos = next
	}
}

// stream sends data from pos to the end. It returns the position to restart
// from, or -1 when the file is complete.
func (z *zmodem) stream(f File, r io.ReadSeeker, pos int64, block []byte) (int64, error) {
	if _, err := r.Seek(pos, io.SeekStart); err != nil {
		return 0, err
	}
	z.sendBin(zDATA, posData(pos))
	window := int64(0)
	for {
		n, rerr := io.ReadFull(r, block)
		if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
			return 0, rerr
		}
		pos += int64(n)
		window += int64(n)
		if rerr != nil {
			z.sendData(block[:n], zCRCE)
			break
		}
		if z.bufLen > 0 && window+int64(len(block)) > z.bufLen {
			z.sendData(block[:n], zCRCW)
			if err := z.out.Flush(); err != nil {
				return 0, err
			}
			for {
				h, err := z.header(20 * time.Second)
				if err != nil {
					return 0, err
				}
				if h.kind == zRPOS {
					return h.pos(), nil
				}
				if h.kind == zSKIP {
					return -1, nil
				}
				if h.kind == zACK {
					break
				}
			}
			window = 0
			z.sendBin(zDATA, posData(pos))
		} else {
			z.sendData(block[:n], zCRCG)
		}
		z.report(f.Name, f.Size, pos, false)
		if z.ctx.Err() != nil {
			return 0, z.ctx.Err()
		}
		for z.pending() {
			if c := z.buf[0]; c != zPAD && c != zDLE {
				z.buf = z.buf[1:]
				continue
			}
			h, err := z.header(10 * time.Second)
			if err != nil {
				if errors.Is(err, errTimeout) {
					break
				}
				return 0, err
			}
			switch h.kind {
			case zRPOS:
				z.sendData(nil, zCRCE)
				return h.pos(), nil
			case zSKIP:
				z.sendData(nil, zCRCE)
				return -1, z.out.Flush()
			case zFIN, zABORT, zCAN, zFERR:
				return 0, ErrCanceled
			}
		}
	}
	z.report(f.Name, f.Size, pos, true)
	for range 6 {
		z.sendBin(zEOF, posData(pos))
		if err := z.out.Flush(); err != nil {
			return 0, err
		}
		h, err := z.header(15 * time.Second)
		for err == nil && h.kind == zACK {
			h, err = z.header(15 * time.Second)
		}
		if errors.Is(err, errTimeout) {
			continue
		}
		if err != nil {
			return 0, err
		}
		switch h.kind {
		case zRINIT, zSKIP:
			return -1, nil
		case zRPOS:
			return h.pos(), nil
		case zFIN, zABORT, zCAN, zFERR:
			return 0, ErrCanceled
		}
	}
	return 0, errTimeout
}
