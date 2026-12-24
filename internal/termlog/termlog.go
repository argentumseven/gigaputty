// Package termlog writes session logs and terminal recordings.
package termlog

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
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
	Path       string
	Format     string
	Timestamps bool
	Overwrite  bool
	Cols, Rows int
	Title      string
}

// Log is an open log file.
type Log struct {
	Path   string
	Format string

	mu     sync.Mutex
	f      *os.File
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
	mode := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if o.Overwrite || o.Format == Cast {
		mode = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(o.Path, mode, 0o600)
	if err != nil {
		return nil, err
	}
	l := &Log{Path: o.Path, Format: o.Format, f: f, w: bufio.NewWriterSize(f, 32<<10), start: time.Now(), stamp: o.Timestamps, bol: true, stop: make(chan struct{})}
	switch o.Format {
	case Raw:
	case Cast:
		head, _ := json.Marshal(map[string]any{"version": 2, "width": max(o.Cols, 1), "height": max(o.Rows, 1), "timestamp": l.start.Unix(), "title": o.Title})
		l.w.Write(append(head, '\n'))
	default:
		l.Format = Clean
		l.stream = &textstream.Stream{OnLine: l.line}
	}
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				l.mu.Lock()
				l.fail(l.w.Flush())
				l.mu.Unlock()
			case <-l.stop:
				return
			}
		}
	}()
	return l, nil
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
	if l.Format == Cast {
		l.event("r", fmt.Sprintf("%dx%d", cols, rows))
	}
}

// Note adds a comment line, such as "connection closed".
func (l *Log) Note(s string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.Format == Clean {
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
	l.f = nil
	return l.err
}

// Event is one entry of a recording.
type Event struct {
	Time float64 `json:"t"`
	Kind string  `json:"k"`
	Data string  `json:"d"`
}

// Recording is a parsed asciicast file.
type Recording struct {
	Width  int     `json:"width"`
	Height int     `json:"height"`
	Title  string  `json:"title"`
	Events []Event `json:"events"`
}

// ReadCast loads an asciicast v2 recording.
func ReadCast(r io.Reader) (*Recording, error) {
	d := json.NewDecoder(r)
	var head struct {
		Version, Width, Height int
		Title                  string
	}
	if err := d.Decode(&head); err != nil || head.Version != 2 {
		return nil, errors.New("this is not an asciicast v2 recording")
	}
	rec := &Recording{Width: head.Width, Height: head.Height, Title: head.Title, Events: []Event{}}
	for {
		var e []json.RawMessage
		if err := d.Decode(&e); err != nil {
			return rec, nil // the end, or a recording cut short
		}
		if len(e) < 3 {
			continue
		}
		var ev Event
		if json.Unmarshal(e[0], &ev.Time) != nil || json.Unmarshal(e[1], &ev.Kind) != nil || json.Unmarshal(e[2], &ev.Data) != nil {
			continue
		}
		if ev.Kind == "o" || ev.Kind == "r" {
			rec.Events = append(rec.Events, ev)
		}
	}
}
