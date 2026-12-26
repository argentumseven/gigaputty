// Package xfer implements the X, Y and ZMODEM file transfer protocols.
package xfer

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

var (
	// ErrCanceled means the other side gave up.
	ErrCanceled = errors.New("the remote side canceled the transfer")
	// ErrSkip is returned by Sink.Create to decline a file.
	ErrSkip    = errors.New("skipped")
	errTimeout = errors.New("the remote side does not answer")
)

// Progress describes the running transfer.
type Progress struct {
	Name string
	Size int64 // -1 when unknown
	Done int64
}

// File is a file to send.
type File struct {
	Name    string
	Size    int64
	ModTime time.Time
	Open    func() (io.ReadSeekCloser, error)
}

// LocalFile describes a file on disk.
func LocalFile(p string) (File, error) {
	st, err := os.Stat(p)
	if err != nil {
		return File{}, err
	}
	if !st.Mode().IsRegular() {
		return File{}, errors.New(p + " is not a regular file")
	}
	return File{Name: st.Name(), Size: st.Size(), ModTime: st.ModTime(), Open: func() (io.ReadSeekCloser, error) { return os.Open(p) }}, nil
}

// Sink receives files.
type Sink interface {
	// Create opens the destination; size is -1 when unknown. When it has a
	// method Broken, that is called before Close if the file is incomplete.
	Create(name string, size int64, mod time.Time) (io.WriteCloser, error)
}

func closeFile(w io.WriteCloser, err error) error {
	if b, ok := w.(interface{ Broken() }); ok && err != nil {
		b.Broken()
	}
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}

// Port connects a protocol to a terminal connection. Output of the connection
// is passed to Feed while a transfer is running.
type Port struct {
	w        io.Writer
	Progress func(Progress)

	in   chan []byte
	done chan struct{}
	once sync.Once
	buf  []byte
	last time.Time // when progress was reported
	sent time.Time // when a block was written
}

// NewPort creates a port that writes to w.
func NewPort(w io.Writer) *Port {
	return &Port{w: w, in: make(chan []byte, 64), done: make(chan struct{})}
}

// Feed hands over received bytes. It returns false once the transfer is over.
func (p *Port) Feed(b []byte) bool {
	select {
	case <-p.done:
		return false
	default:
	}
	select {
	case p.in <- append([]byte(nil), b...):
		return true
	case <-p.done:
		return false
	}
}

// Finish ends the transfer and returns bytes that were not part of it.
func (p *Port) Finish() []byte {
	p.once.Do(func() { close(p.done) })
	rest := p.buf
	p.buf = nil
	for {
		select {
		case b := <-p.in:
			rest = append(rest, b...)
		default:
			return rest
		}
	}
}

func (p *Port) pending() bool {
	if len(p.buf) > 0 {
		return true
	}
	select {
	case p.buf = <-p.in:
		return len(p.buf) > 0
	default:
		return false
	}
}

func (p *Port) readByte(ctx context.Context, timeout time.Duration) (byte, error) {
	if len(p.buf) == 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		for len(p.buf) == 0 {
			select {
			case p.buf = <-p.in:
			case <-t.C:
				return 0, errTimeout
			case <-ctx.Done():
				return 0, ctx.Err()
			}
		}
	}
	b := p.buf[0]
	p.buf = p.buf[1:]
	return b, nil
}

// purge drops input until the line has been quiet for a moment.
func (p *Port) purge(ctx context.Context, quiet time.Duration) {
	p.buf = nil
	for {
		if _, err := p.readByte(ctx, quiet); err != nil {
			return
		}
		p.buf = nil
	}
}

func (p *Port) write(b ...byte) error {
	_, err := p.w.Write(b)
	return err
}

func (p *Port) report(name string, size, done int64, force bool) {
	if p.Progress != nil && (force || time.Since(p.last) > 100*time.Millisecond) {
		p.last = time.Now()
		p.Progress(Progress{name, size, done})
	}
}

// Cancel tells the other side to stop.
func (p *Port) Cancel() {
	p.write([]byte("\x18\x18\x18\x18\x18\x18\x18\x18\b\b\b\b\b\b\b\b")...)
}

func baseName(n string) string {
	n = path.Base(strings.ReplaceAll(n, `\`, "/"))
	if n == "." || n == ".." || n == "/" || strings.ContainsAny(n, "\x00:") {
		return "received"
	}
	return n
}
