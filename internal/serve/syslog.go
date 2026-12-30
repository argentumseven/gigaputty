package serve

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

const (
	syslogFiles = 5    // of one device
	syslogHosts = 1000 // the sender of a message can be made up
	syslogLate  = time.Second
	syslogQuiet = 100 * time.Millisecond
)

var syslogSize int64 = 50 << 20 // a variable for the tests

// logbook writes the messages of devices to files, one for each. Only one
// goroutine uses it.
type logbook struct {
	s      *Server
	files  map[string]*logfile
	since  time.Time // the oldest message that is not on disk yet
	failed bool
	full   bool
}

type logfile struct {
	name    string
	f       *os.File
	w       *bufio.Writer
	size    int64
	checked int64
	failed  bool
}

func (b *logbook) name(host string, n int) string {
	if n > 0 {
		return fmt.Sprintf("%s.%d.log", host, n)
	}
	return host + ".log"
}

// A failed writer will never resume. Don't retain its descriptor or buffered
// messages for the rest of the server's lifetime.
func (l *logfile) release() error {
	if l.f == nil {
		return nil
	}
	f := l.f
	l.f, l.w = nil, nil
	return f.Close()
}

// Stop disk recording of one device visibly on a storage error. The others and
// the live viewer continue.
func (b *logbook) fail(l *logfile, err error) {
	if !l.failed {
		l.failed = true
		err = errors.Join(err, l.release())
		b.s.event(l.name, "denied", "", 0, fmt.Errorf("syslog recording of this device stopped: %w", err))
	}
}

func (b *logbook) add(host, line string) {
	if b.failed {
		return
	}
	l := b.files[host]
	if l == nil {
		if len(b.files) >= syslogHosts {
			return
		}
		l = &logfile{name: host}
		b.files[host] = l
	}
	if l.failed {
		return
	}
	if err := b.s.quota.take(int64(len(line))); err != nil {
		b.failed = true // for all of them
		b.s.event("", "denied", "", 0, fmt.Errorf("syslog recording stopped: %w", err))
		return
	}
	// An existing log may already be full when the server restarts.
	if l.f == nil && !b.open(l) {
		return
	}
	if l.size > 0 && l.size+int64(len(line)) > syslogSize {
		b.turn(l)
		if l.failed || !b.open(l) {
			return
		}
	}
	if l.size-l.checked > 1<<20 {
		if err := b.s.room(0); err != nil {
			if !b.full {
				b.s.event("", "denied", "", 0, fmt.Errorf("messages are not written to files any more: %w", err))
			}
			b.full = true
			return
		}
		b.full, l.checked = false, l.size
	}
	if b.since.IsZero() {
		b.since = time.Now()
	}
	n, err := l.w.WriteString(line)
	if err != nil {
		b.fail(l, err)
	}
	l.size += int64(n)
}

func (b *logbook) open(l *logfile) bool {
	f, err := b.s.root.OpenFile(b.name(l.name, 0), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		b.fail(l, err)
		return false
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		b.fail(l, errors.New("the syslog destination is not a regular file"))
		f.Close()
		return false
	}
	l.f, l.w, l.size = f, bufio.NewWriter(f), st.Size()
	l.checked = l.size - 2<<20 // look at the disk before the first message
	return true
}

// turn begins a new file and drops the oldest.
func (b *logbook) turn(l *logfile) {
	if err := l.w.Flush(); err != nil {
		b.fail(l, err)
		return
	}
	if err := l.release(); err != nil {
		b.fail(l, err)
		return
	}
	root := b.s.root
	if err := root.Remove(b.name(l.name, syslogFiles-1)); err != nil && !os.IsNotExist(err) {
		b.fail(l, err)
		return
	}
	for n := syslogFiles - 1; n > 0; n-- {
		if err := root.Rename(b.name(l.name, n-1), b.name(l.name, n)); err != nil && !os.IsNotExist(err) {
			b.fail(l, err)
			return
		}
	}
}

func (b *logbook) flush() {
	if b.since.IsZero() {
		return
	}
	b.since = time.Time{}
	for _, l := range b.files {
		if l.f != nil {
			if err := l.w.Flush(); err != nil {
				b.fail(l, err)
			}
		}
	}
}

func (b *logbook) close() {
	b.flush()
	for _, l := range b.files {
		if err := l.release(); err != nil {
			b.fail(l, err)
		}
	}
}

// next waits for a message. What came before is on disk when it is quiet for a
// moment, or after a second at the latest.
func (b *logbook) next(pc net.PacketConn, buf []byte) (int, net.Addr, error) {
	for {
		if b.since.IsZero() {
			pc.SetReadDeadline(time.Time{})
		} else {
			if time.Since(b.since) > syslogLate {
				b.flush()
			}
			pc.SetReadDeadline(time.Now().Add(syslogQuiet))
		}
		n, from, err := pc.ReadFrom(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			b.flush()
			continue
		}
		return n, from, err
	}
}
