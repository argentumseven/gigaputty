// Package termlog writes session logs and terminal recordings.
package termlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Formats.
const (
	Clean = "clean" // text as seen, without control sequences
	Raw   = "raw"   // bytes as received
	Cast  = "cast"  // asciicast v2 recording
)

// Expand fills in a file name template:
//
//	%N session  %H host  %U user  %F folder  %P protocol
//	%Y %M %D date   %h %m %s time   %% percent
func Expand(tmpl string, s *model.Session, now time.Time) string {
	safe := func(v string) string {
		v = strings.Map(func(r rune) rune {
			if r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r) {
				return '_'
			}
			return r
		}, v)
		v = strings.Trim(v, ". ")
		if v == "" {
			return "_"
		}
		return v
	}
	host := s.Host
	if s.Protocol == model.ProtoSerial {
		host = s.Serial.Device
	}
	var folder []string
	for _, p := range strings.Split(s.Folder, "/") {
		if p != "" {
			folder = append(folder, safe(p))
		}
	}
	return strings.NewReplacer(
		"%%", "%", "%N", safe(s.Name), "%H", safe(host), "%U", safe(s.Username), "%P", s.Protocol,
		"%F", strings.Join(folder, "/"),
		"%Y", now.Format("2006"), "%M", now.Format("01"), "%D", now.Format("02"),
		"%h", now.Format("15"), "%m", now.Format("04"), "%s", now.Format("05"),
	).Replace(tmpl)
}

// Options control a log.
type Options struct {
	Profile    *vault.Profile
	Path       string
	Format     string
	Timestamps bool
	Overwrite  bool
	Cols, Rows int
	Title      string
	Moved      func(path string) // a new file was begun because the old one is large
}

const (
	maxFile  = 100 << 20 // then a new file is begun
	keepFree = 500 << 20 // logs leave that much of the disk alone
)

// ErrSpace ends a log before the disk is full.
var ErrSpace = errors.New("the disk is almost full")

// Variables for the tests.
var (
	largest   int64 = maxFile
	diskSpace       = disk.Space
)

func roomFor(path string) error {
	free, total, ok := diskSpace(filepath.Dir(path))
	if ok && free < min(keepFree, total/20) {
		return ErrSpace
	}
	return nil
}

// Log is an open log file.
type Log struct {
	Format string

	mu     sync.Mutex
	o      Options
	path   string
	size   int64 // of the file
	seen   int64 // its size when the disk was last looked at
	f      *os.File
	sealed *vault.LogWriter
	w      *bufio.Writer
	stream *textstream.Stream
	start  time.Time
	stamp  bool
	bol    bool // raw: at the beginning of a line
	err    error
	stop   chan struct{}
}

// Open creates the file and its directories.
func Open(o Options) (*Log, error) {
	if o.Path == "" {
		return nil, errors.New("the log needs a file name")
	}
	if err := os.MkdirAll(filepath.Dir(o.Path), 0o700); err != nil {
		return nil, err
	}
	if err := roomFor(o.Path); err != nil {
		return nil, err
	}
	l := &Log{Format: o.Format, o: o, start: time.Now(), stamp: o.Timestamps, bol: true, stop: make(chan struct{})}
	if l.Format != Raw && l.Format != Cast {
		l.Format = Clean
		l.stream = &textstream.Stream{OnLine: l.line}
	}
	if err := l.open(o.Path, !o.Overwrite); err != nil {
		return nil, err
	}
	if l.size >= largest {
		if err := l.next(); err != nil {
			l.f.Close()
			l.sealed.Close()
			return nil, err
		}
	}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				l.mu.Lock()
				if l.f != nil {
					l.fail(l.w.Flush())
				}
				l.mu.Unlock()
			case <-l.stop:
				return
			}
		}
	}()
	return l, nil
}

// open begins with a file. A recording never goes on with an old one.
func (l *Log) open(path string, add bool) error {
	if err := l.o.Profile.CheckOutput(path); err != nil {
		return err
	}
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if !add || l.Format == Cast {
		mode = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	if l.o.Profile != nil {
		mode = mode&^os.O_WRONLY | os.O_RDWR
	}
	f, err := os.OpenFile(path, mode, 0o600)
	if err != nil {
		return err
	}
	i, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	var sealed *vault.LogWriter
	if l.o.Profile != nil {
		sealed, err = l.o.Profile.Log(f, i.Size())
		if err != nil {
			f.Close()
			return err
		}
	}
	l.sealed.Close()
	l.f, l.path, l.size, l.sealed = f, path, i.Size(), sealed
	if sealed != nil {
		l.size = sealed.Size()
	}
	l.seen = l.size
	l.w = bufio.NewWriterSize(counted{l}, 32<<10)
	if l.Format == Cast {
		l.start = time.Now()
		head, _ := json.Marshal(map[string]any{"version": 2, "width": max(l.o.Cols, 1), "height": max(l.o.Rows, 1), "timestamp": l.start.Unix(), "title": l.o.Title})
		l.w.Write(append(head, '\n'))
	}
	return nil
}

// counted writes to the file and knows how large it is.
type counted struct{ l *Log }

func (c counted) Write(b []byte) (int, error) {
	l := c.l
	if l.size-l.seen > 4<<20 {
		if err := roomFor(l.path); err != nil {
			return 0, err
		}
		l.seen = l.size
	}
	if l.sealed != nil {
		n, err := l.sealed.Write(b)
		l.size = l.sealed.Size()
		return n, err
	}
	n, err := l.f.Write(b)
	l.size += int64(n)
	return n, err
}

// next goes on in "name (2).log" and so on, and never replaces one of them.
func (l *Log) next() error {
	ext := filepath.Ext(l.o.Path)
	for i := 2; ; i++ {
		path := fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(l.o.Path, ext), i, ext)
		if s, err := os.Lstat(path); err == nil {
			if path == l.path || l.Format == Cast || l.o.Overwrite || !s.Mode().IsRegular() || s.Size() >= largest {
				continue
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := l.w.Flush(); err != nil {
			return err
		}
		old := l.f
		if err := l.open(path, true); err != nil {
			return err
		}
		return old.Close()
	}
}

// split begins a new file when this one is large.
func (l *Log) split() {
	if l.err != nil || l.f == nil || l.size+int64(l.w.Buffered()) < largest {
		return
	}
	if err := l.next(); err != nil {
		l.fail(err)
	} else if l.o.Moved != nil {
		l.o.Moved(l.path)
	}
}

// Path is the file that is written now.
func (l *Log) Path() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.path
}

func (l *Log) fail(err error) {
	if err != nil && l.err == nil {
		l.err = err
	}
}

func (l *Log) line(s string) {
	if l.stamp {
		s = time.Now().Format("2006-01-02 15:04:05.000 ") + s
	}
	_, err := l.w.WriteString(s + "\n")
	l.fail(err)
}

// Write logs output; raw is what was received and text its UTF-8 form.
func (l *Log) Write(raw, text []byte) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return l.err
	}
	l.split()
	switch l.Format {
	case Clean:
		l.stream.Write(text)
	case Cast:
		l.event("o", string(text))
	case Raw:
		if !l.stamp {
			_, err := l.w.Write(raw)
			l.fail(err)
			break
		}
		for len(raw) > 0 {
			if l.bol {
				l.w.WriteString(time.Now().Format("2006-01-02 15:04:05.000 "))
			}
			i := strings.IndexByte(string(raw), '\n') + 1
			if l.bol = i > 0; !l.bol {
				i = len(raw)
			}
			_, err := l.w.Write(raw[:i])
			l.fail(err)
			raw = raw[i:]
		}
	}
	return l.err
}

func (l *Log) event(kind, data string) {
	b, _ := json.Marshal([]any{time.Since(l.start).Seconds(), kind, data})
	_, err := l.w.Write(append(b, '\n'))
	l.fail(err)
}

// Resize notes a new terminal size in recordings.
func (l *Log) Resize(cols, rows int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.o.Cols, l.o.Rows = cols, rows
	if l.Format == Cast && l.f != nil {
		l.event("r", fmt.Sprintf("%dx%d", cols, rows))
	}
}

// Note adds a comment line, such as "connection closed".
func (l *Log) Note(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Format == Clean && l.f != nil {
		l.stream.Flush()
		l.line("--- " + s + " ---")
	}
}

// Close finishes the log.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	if l.stream != nil {
		l.stream.Flush()
	}
	close(l.stop)
	l.fail(l.w.Flush())
	l.fail(l.f.Close())
	l.sealed.Close()
	l.f = nil
	return l.err
}
