package xfer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	soh = 0x01
	stx = 0x02
	eot = 0x04
	ack = 0x06
	nak = 0x15
	can = 0x18
	sub = 0x1a
)

var (
	errBlock = errors.New("damaged block")
	errEOT   = errors.New("end of file")
)

func crc16(crc uint16, data ...byte) uint16 {
	for _, b := range data {
		crc ^= uint16(b) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

// readBlock returns the next block, errEOT or an error.
func (p *Port) readBlock(ctx context.Context, crc bool, first time.Duration) (num byte, data []byte, err error) {
	size := 0
	for cans := 0; size == 0; {
		c, err := p.readByte(ctx, first)
		if err != nil {
			return 0, nil, err
		}
		if c == can {
			if cans++; cans >= 2 {
				return 0, nil, ErrCancelled
			}
			continue
		}
		cans = 0
		switch c {
		case soh:
			size = 128
		case stx:
			size = 1024
		case eot:
			return 0, nil, errEOT
		}
	}
	tail := 1
	if crc {
		tail = 2
	}
	b := make([]byte, 2+size+tail)
	for i := range b {
		if b[i], err = p.readByte(ctx, 5*time.Second); err != nil {
			if errors.Is(err, errTimeout) {
				err = errBlock
			}
			return 0, nil, err
		}
	}
	data = b[2 : 2+size]
	ok := b[0] == ^b[1]
	if crc {
		ok = ok && crc16(0, data...) == uint16(b[2+size])<<8|uint16(b[3+size])
	} else {
		var sum byte
		for _, c := range data {
			sum += c
		}
		ok = ok && sum == b[2+size]
	}
	if !ok {
		return 0, nil, errBlock
	}
	return b[0], data, nil
}

// receiveBlocks stores the data blocks of one file. start holds a block that
// was read already.
func (p *Port) receiveBlocks(ctx context.Context, w io.Writer, name string, size int64) error {
	expect := byte(1)
	var done int64
	crc, started, fails := true, false, 0
	for {
		if !started {
			c := byte('C')
			if fails >= 4 { // very old senders only know the checksum
				crc, c = false, nak
			}
			if err := p.write(c); err != nil {
				return err
			}
		}
		num, data, err := p.readBlock(ctx, crc, pickDuration(started, 10*time.Second, 3*time.Second))
		switch {
		case err == nil:
			started = true
			switch num {
			case expect:
				if size >= 0 && done+int64(len(data)) > size {
					data = data[:size-done]
				}
				if _, err := w.Write(data); err != nil {
					p.Cancel()
					return err
				}
				done += int64(len(data))
				expect++
				p.report(name, size, done, false)
			case expect - 1: // our ACK was lost
			default:
				p.Cancel()
				return errors.New("blocks arrived out of order")
			}
			fails = 0
			if err := p.write(ack); err != nil {
				return err
			}
		case errors.Is(err, errEOT):
			p.report(name, size, done, true)
			return p.write(ack)
		case errors.Is(err, errBlock), errors.Is(err, errTimeout):
			if fails++; fails > 12 {
				p.Cancel()
				return errTimeout
			}
			if errors.Is(err, errBlock) {
				p.purge(ctx, 200*time.Millisecond)
				started = true
			}
			if started {
				if err := p.write(nak); err != nil {
					return err
				}
			}
		default:
			return err
		}
	}
}

func pickDuration(c bool, a, b time.Duration) time.Duration {
	if c {
		return a
	}
	return b
}

// ReceiveX receives a single file with XMODEM (checksum, CRC or 1K).
func ReceiveX(ctx context.Context, p *Port, w io.Writer, name string) error {
	return p.receiveBlocks(ctx, w, name, -1)
}

// ReceiveY receives files with YMODEM batch.
func ReceiveY(ctx context.Context, p *Port, sink Sink) error {
	for {
		var head []byte
		for tries := 0; head == nil; tries++ {
			if tries > 12 {
				p.Cancel()
				return errTimeout
			}
			if err := p.write('C'); err != nil {
				return err
			}
			num, data, err := p.readBlock(ctx, true, 4*time.Second)
			switch {
			case err == nil && num == 0:
				head = data
			case errors.Is(err, errEOT): // repeated end of the previous file
				p.write(ack)
			case err == nil, errors.Is(err, errBlock), errors.Is(err, errTimeout):
				p.purge(ctx, 100*time.Millisecond)
			default:
				return err
			}
		}
		if err := p.write(ack); err != nil {
			return err
		}
		if head[0] == 0 {
			return nil
		}
		name, size, mod := parseInfo(head)
		w, err := sink.Create(name, size, mod)
		if err != nil {
			p.Cancel() // the protocol cannot skip a single file
			if errors.Is(err, ErrSkip) {
				return nil
			}
			return err
		}
		err = p.receiveBlocks(ctx, w, name, size)
		if cerr := w.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}

// parseInfo reads "name\0size mtime mode …".
func parseInfo(b []byte) (name string, size int64, mod time.Time) {
	n, rest, _ := bytes.Cut(b, []byte{0})
	rest, _, _ = bytes.Cut(rest, []byte{0})
	f := strings.Fields(string(rest))
	size = -1
	if len(f) > 0 {
		if v, err := strconv.ParseInt(f[0], 10, 64); err == nil && v >= 0 {
			size = v
		}
	}
	if len(f) > 1 {
		if v, err := strconv.ParseInt(f[1], 8, 64); err == nil && v > 0 {
			mod = time.Unix(v, 0)
		}
	}
	return baseName(string(n)), size, mod
}

func fileInfo(f File) []byte {
	return fmt.Appendf(append([]byte(f.Name), 0), "%d %o 100644 0 1 %d\x00", f.Size, f.ModTime.Unix(), f.Size)
}

// waitStart waits for the receiver and reports whether it wants CRCs.
func (p *Port) waitStart(ctx context.Context) (crc bool, err error) {
	deadline := time.Now().Add(60 * time.Second)
	for cans := 0; ; {
		c, err := p.readByte(ctx, time.Until(deadline))
		if err != nil {
			return false, err
		}
		if c != can {
			cans = 0
		}
		switch c {
		case 'C':
			return true, nil
		case nak:
			return false, nil
		case can:
			if cans++; cans >= 2 {
				return false, ErrCancelled
			}
		}
	}
}

func (p *Port) sendBlock(ctx context.Context, num byte, data []byte, crc bool) error {
	b := []byte{soh, num, ^num}
	if len(data) > 128 {
		b[0] = stx
	}
	b = append(b, data...)
	if crc {
		c := crc16(0, data...)
		b = append(b, byte(c>>8), byte(c))
	} else {
		var sum byte
		for _, c := range data {
			sum += c
		}
		b = append(b, sum)
	}
	return p.sendAcked(ctx, b)
}

func (p *Port) sendAcked(ctx context.Context, b []byte) error {
	for range 12 {
		if err := p.write(b...); err != nil {
			return err
		}
	reply:
		for cans := 0; ; {
			c, err := p.readByte(ctx, 15*time.Second)
			if errors.Is(err, errTimeout) {
				break
			}
			if err != nil {
				return err
			}
			switch c {
			case ack:
				return nil
			case nak:
				break reply
			case can:
				if cans++; cans >= 2 {
					return ErrCancelled
				}
				continue
			}
			cans = 0
		}
	}
	p.Cancel()
	return errTimeout
}

func (p *Port) sendBlocks(ctx context.Context, f File, r io.Reader, crc, large bool) error {
	size := 128
	if large && crc {
		size = 1024
	}
	buf := make([]byte, size)
	num := byte(1)
	var done int64
	for {
		n, err := io.ReadFull(r, buf)
		if n > 0 {
			b := buf
			if n <= 128 {
				b = buf[:128]
			}
			for i := n; i < len(b); i++ {
				b[i] = sub
			}
			if err := p.sendBlock(ctx, num, b, crc); err != nil {
				return err
			}
			num++
			done += int64(n)
			p.report(f.Name, f.Size, done, false)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			break
		}
		if err != nil {
			p.Cancel()
			return err
		}
	}
	p.report(f.Name, f.Size, done, true)
	return p.sendAcked(ctx, []byte{eot})
}

// SendX sends a single file with XMODEM.
func SendX(ctx context.Context, p *Port, f File, large bool) error {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	crc, err := p.waitStart(ctx)
	if err != nil {
		return err
	}
	return p.sendBlocks(ctx, f, r, crc, large)
}

// SendY sends files with YMODEM batch.
func SendY(ctx context.Context, p *Port, files []File) error {
	for _, f := range files {
		if err := p.sendY(ctx, f); err != nil {
			return err
		}
	}
	if _, err := p.waitStart(ctx); err != nil {
		return err
	}
	return p.sendBlock(ctx, 0, make([]byte, 128), true)
}

func (p *Port) sendY(ctx context.Context, f File) error {
	r, err := f.Open()
	if err != nil {
		p.Cancel()
		return err
	}
	defer r.Close()
	if _, err := p.waitStart(ctx); err != nil {
		return err
	}
	info := fileInfo(f)
	head := make([]byte, 128)
	if len(info) > 128 {
		head = make([]byte, 1024)
	}
	copy(head, info)
	if err := p.sendBlock(ctx, 0, head, true); err != nil {
		return err
	}
	crc, err := p.waitStart(ctx)
	if err != nil {
		return err
	}
	return p.sendBlocks(ctx, f, r, crc, true)
}
