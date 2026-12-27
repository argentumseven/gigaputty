package termlog

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"slices"
)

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

const (
	maxLine = 8 << 20 // longer ones are left out
	maxTime = 1e8     // about three years
)

// Player reads a recording piece by piece, so that its size does not matter.
type Player struct {
	Width, Height int
	Title         string
	End           float64 // the time of the last output
	f             io.ReadSeeker
	r             *bufio.Reader
	start         int64
	last          float64
}

// OpenData plays a decrypted recording without writing it back to disk.
func OpenData(data []byte) (*Player, error) { return newPlayer(bytes.NewReader(data)) }

// OpenCast opens an asciicast v2 recording.
func OpenCast(path string) (*Player, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	p, err := newPlayer(f)
	if err != nil {
		f.Close()
		return nil, err
	}
	return p, nil
}

func newPlayer(f io.ReadSeeker) (*Player, error) {
	p := &Player{f: f, r: bufio.NewReaderSize(f, 64<<10)}
	line, n, err := p.line()
	var head struct {
		Version, Width, Height int
		Title                  string
	}
	if err != nil && err != io.EOF || json.Unmarshal(line, &head) != nil || head.Version != 2 {
		return nil, errors.New("this is not an asciicast v2 recording")
	}
	p.Width, p.Height, p.Title, p.start = head.Width, head.Height, head.Title, n
	if p.End, err = p.end(); err != nil {
		return nil, err
	}
	return p, p.Rewind()
}

// line returns the next line and how many bytes it had. A line that is too
// long is empty.
func (p *Player) line() (line []byte, n int64, err error) {
	for {
		part, err := p.r.ReadSlice('\n')
		n += int64(len(part))
		if n <= maxLine {
			line = append(line, part...)
		} else {
			line = nil
		}
		if err != bufio.ErrBufferFull {
			return line, n, err
		}
	}
}

func parse(line []byte) (e Event, ok bool) {
	if line = bytes.TrimSpace(line); len(line) == 0 || line[0] != '[' {
		return e, false
	}
	var v []json.RawMessage
	if json.Unmarshal(line, &v) != nil || len(v) < 3 {
		return e, false
	}
	if json.Unmarshal(v[0], &e.Time) != nil || json.Unmarshal(v[1], &e.Kind) != nil || json.Unmarshal(v[2], &e.Data) != nil {
		return e, false
	}
	e.Time = min(max(e.Time, 0), maxTime)
	return e, e.Kind == "o" || e.Kind == "r"
}

// end looks for the last time in the last part of the file, and in the whole
// file only if there is none.
func (p *Player) end() (float64, error) {
	size, err := p.f.Seek(0, io.SeekEnd)
	if err != nil {
		return 0, err
	}
	from := max(p.start, size-1<<20)
	if _, err := p.f.Seek(from, io.SeekStart); err != nil {
		return 0, err
	}
	tail, err := io.ReadAll(io.LimitReader(p.f, 1<<20))
	if err != nil {
		return 0, err
	}
	for _, l := range slices.Backward(bytes.Split(tail, []byte("\n"))) {
		if e, ok := parse(l); ok {
			return e.Time, nil
		}
	}
	if from == p.start {
		return 0, nil
	}
	if err := p.Rewind(); err != nil {
		return 0, err
	}
	last := 0.
	for {
		e, err := p.Next()
		if err == io.EOF {
			return last, nil
		} else if err != nil {
			return 0, err
		}
		last = e.Time
	}
}

// Next is the next output or change of the size, or io.EOF.
func (p *Player) Next() (Event, error) {
	for {
		line, _, err := p.line()
		if e, ok := parse(line); ok {
			e.Time = math.Max(e.Time, p.last) // time does not run backwards
			p.last = e.Time
			return e, nil
		}
		if err != nil { // the end, or a recording cut short
			return Event{}, err
		}
	}
}

// Rewind begins again with the first event.
func (p *Player) Rewind() error {
	_, err := p.f.Seek(p.start, io.SeekStart)
	p.r.Reset(p.f)
	p.last = 0
	return err
}

// Close closes the file.
func (p *Player) Close() error {
	if c, ok := p.f.(io.Closer); ok {
		return c.Close()
	}
	return nil
}

// ReadCast loads a whole recording.
func ReadCast(r io.ReadSeeker) (*Recording, error) {
	p, err := newPlayer(r)
	if err != nil {
		return nil, err
	}
	rec := &Recording{Width: p.Width, Height: p.Height, Title: p.Title, Events: []Event{}}
	for {
		e, err := p.Next()
		if err != nil {
			return rec, nil
		}
		rec.Events = append(rec.Events, e)
	}
}
