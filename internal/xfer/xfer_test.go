package xfer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type memSink struct {
	files map[string]*bytes.Buffer
	skip  string
}
type closer struct{ io.Writer }

func (closer) Close() error { return nil }

func (m *memSink) Create(name string, size int64, _ time.Time) (io.WriteCloser, error) {
	if name == m.skip {
		return nil, ErrSkip
	}
	b := &bytes.Buffer{}
	m.files[name] = b
	return closer{b}, nil
}

func sample(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n))).Read(b)
	copy(b, "@\r@\r\x18\x18\x18\x18\x18\x18\x11\x13\x7f\xff") // awkward bytes
	return b
}

// noise flips bytes in one direction to exercise error recovery.
type noise struct {
	w     io.Writer
	every int
	n     int
}

func (x *noise) Write(b []byte) (int, error) {
	if x.every > 0 {
		b = append([]byte(nil), b...)
		for i := range b {
			if x.n++; x.n%x.every == 0 {
				b[i] ^= 0x55
			}
		}
	}
	return x.w.Write(b)
}

// peer runs an lrzsz program and connects a port to it.
func peer(t *testing.T, dir string, every int, fn func(ctx context.Context, p *Port) error, args ...string) {
	t.Helper()
	bin, err := exec.LookPath(args[0])
	if err != nil {
		t.Skip("lrzsz is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args[1:]...)
	cmd.Dir = dir
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p := NewPort(in)
	go func() {
		buf := make([]byte, 4096)
		n := &noise{w: feeder{p}, every: every}
		for {
			k, err := out.Read(buf)
			n.Write(buf[:k])
			if err != nil {
				return
			}
		}
	}()
	err = fn(ctx, p)
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		t.Fatalf("%v: %v\n%s", args, err, log.String())
	}
	in.Close()
	if err := cmd.Wait(); err != nil {
		t.Errorf("%v exited with %v\n%s", args, err, log.String())
	}
}

type feeder struct{ p *Port }

func (f feeder) Write(b []byte) (int, error) { f.p.Feed(b); return len(b), nil }

func TestAgainstLrzsz(t *testing.T) {
	sizes := map[string]int{"empty": 0, "one": 1, "block": 1024, "big": 300_000}
	src := t.TempDir()
	var names []string
	var files []File
	for n, size := range sizes {
		os.WriteFile(filepath.Join(src, n), sample(size), 0o600)
		names = append(names, n)
		f, err := LocalFile(filepath.Join(src, n))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	check := func(t *testing.T, got func(string) []byte) {
		for n, size := range sizes {
			if !bytes.Equal(got(n), sample(size)) {
				t.Errorf("%s: %d bytes differ from the original", n, len(got(n)))
			}
		}
	}
	for name, args := range map[string][]string{
		"zmodem": {"sz", "-q"}, "zmodem crc16": {"sz", "-q", "-o"}, "zmodem escape": {"sz", "-q", "-e"}, "zmodem window": {"sz", "-q", "-w", "2048"},
		"ymodem": {"sb", "-q"}, "ymodem 1k": {"sb", "-q", "-k"},
	} {
		t.Run("receive "+name, func(t *testing.T) {
			t.Parallel()
			sink := &memSink{files: map[string]*bytes.Buffer{}}
			peer(t, src, 0, func(ctx context.Context, p *Port) error {
				if args[0] == "sb" {
					return ReceiveY(ctx, p, sink)
				}
				return ReceiveZ(ctx, p, sink)
			}, append(args, names...)...)
			check(t, func(n string) []byte {
				if b := sink.files[n]; b != nil {
					return b.Bytes()
				}
				return []byte("missing")
			})
		})
	}
	t.Run("receive with noise", func(t *testing.T) {
		t.Parallel()
		sink := &memSink{files: map[string]*bytes.Buffer{}}
		peer(t, src, 50_000, func(ctx context.Context, p *Port) error { return ReceiveZ(ctx, p, sink) }, "sz", "-q", "big")
		if !bytes.Equal(sink.files["big"].Bytes(), sample(sizes["big"])) {
			t.Error("damaged")
		}
	})
	t.Run("receive skip", func(t *testing.T) {
		t.Parallel()
		sink := &memSink{files: map[string]*bytes.Buffer{}, skip: "big"}
		peer(t, src, 0, func(ctx context.Context, p *Port) error { return ReceiveZ(ctx, p, sink) }, "sz", "-q", "big", "one")
		if sink.files["big"] != nil || sink.files["one"] == nil {
			t.Error("skipping failed")
		}
	})
	for name, args := range map[string][]string{"zmodem": {"rz", "-q", "-b"}, "zmodem escape": {"rz", "-q", "-b", "-e"}, "zmodem buffer": {"rz", "-q", "-b", "-B", "4096"}, "ymodem": {"rb", "-q", "-b"}} {
		t.Run("send "+name, func(t *testing.T) {
			t.Parallel()
			dst := t.TempDir()
			peer(t, dst, 0, func(ctx context.Context, p *Port) error {
				if args[0] == "rb" {
					return SendY(ctx, p, files)
				}
				return SendZ(ctx, p, files)
			}, args...)
			check(t, func(n string) []byte { b, _ := os.ReadFile(filepath.Join(dst, n)); return b })
		})
	}
	padded := append(sample(300_000), bytes.Repeat([]byte{sub}, 128-300_000%128)...)
	for name, args := range map[string][]string{"xmodem": {"sx", "-q"}, "xmodem 1k": {"sx", "-q", "-k"}} {
		t.Run("receive "+name, func(t *testing.T) {
			t.Parallel()
			var got bytes.Buffer
			peer(t, src, 0, func(ctx context.Context, p *Port) error { return ReceiveX(ctx, p, &got, "x") }, append(args, "big")...)
			if !bytes.HasPrefix(got.Bytes(), padded) {
				t.Errorf("%d bytes differ", got.Len())
			}
		})
	}
	for name, args := range map[string][]string{"xmodem": {"rx", "-q", "-b"}, "xmodem crc": {"rx", "-q", "-b", "-c"}} {
		t.Run("send "+name, func(t *testing.T) {
			t.Parallel()
			dst := t.TempDir()
			f, _ := LocalFile(filepath.Join(src, "big"))
			peer(t, dst, 0, func(ctx context.Context, p *Port) error { return SendX(ctx, p, f, name != "xmodem") }, append(args, "out")...)
			if got, _ := os.ReadFile(filepath.Join(dst, "out")); !bytes.HasPrefix(got, sample(300_000)) {
				t.Errorf("%d bytes differ", len(got))
			}
		})
	}
}

func TestSelfAndCancel(t *testing.T) {
	a, b := NewPort(nil), NewPort(nil)
	a.w, b.w = &noise{w: feeder{b}, every: 70_001}, &noise{w: feeder{a}, every: 0}
	f := filepath.Join(t.TempDir(), "f")
	os.WriteFile(f, sample(200_000), 0o600)
	lf, _ := LocalFile(f)
	sink := &memSink{files: map[string]*bytes.Buffer{}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	errs := make(chan error, 1)
	go func() { errs <- SendZ(ctx, a, []File{lf}) }()
	if err := ReceiveZ(ctx, b, sink); err != nil {
		t.Fatal(err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sink.files["f"].Bytes(), sample(200_000)) {
		t.Error("damaged")
	}

	p := NewPort(io.Discard)
	p.Feed([]byte("\x18\x18\x18\x18\x18\x18\x18\x18\b\b\b"))
	if err := ReceiveZ(ctx, p, sink); !errors.Is(err, ErrCanceled) {
		t.Errorf("cancel: %v", err)
	}
	p.Feed([]byte("$ "))
	if rest := p.Finish(); !bytes.HasSuffix(rest, []byte("$ ")) || p.Feed([]byte("x")) {
		t.Errorf("rest %q", rest)
	}
}

// Some receivers end without confirming the end, or in the middle. A command
// line reads then what is sent.
func TestReceiverLeft(t *testing.T) {
	defer func(d time.Duration) { replyTime = d }(replyTime)
	replyTime = 300 * time.Millisecond
	f := filepath.Join(t.TempDir(), "f")
	os.WriteFile(f, sample(3000), 0o600)
	lf, _ := LocalFile(f)
	send := map[string]func(context.Context, *Port) error{
		"x": func(ctx context.Context, p *Port) error { return SendX(ctx, p, lf, true) },
		"y": func(ctx context.Context, p *Port) error { return SendY(ctx, p, []File{lf}) },
	}
	const prompt = "\r\nCore-01# "
	for _, x := range []struct {
		name, how string
		answers   []string // one for each thing that is sent
		err       error
	}{
		{"file", "x", []string{"\x06", "\x06", "\x06", prompt}, nil},
		{"batch", "y", []string{"\x06C", "\x06", "\x06", "\x06", "\x06C", prompt}, nil},
		{"quiet batch", "y", []string{"\x06C", "\x06", "\x06", "\x06", "\x06C", ""}, nil},
		{"middle", "x", []string{"\x06", "%Error writing flash:" + prompt}, errLeft},
		{"messages between", "x", []string{"\rBytes: 1024 \x06", "\rBytes: 2048 \x06", "\rBytes: 3000 \x06", "\rDone. \x06" + prompt}, nil},
		{"damaged answer", "x", []string{"S", "\x06", "\x06", "\x06", "\x06" + prompt}, nil},
	} {
		p := NewPort(nil)
		sent := 0
		p.w = writer(func(b []byte) {
			if sent++; sent <= len(x.answers) {
				p.Feed([]byte(x.answers[sent-1]))
			}
		})
		p.Feed([]byte("Core-01# copy xmodem: flash:\r\nCCNP lab. Begin the Copy now...\r\nC"))
		err := send[x.how](t.Context(), p)
		if rest := string(p.Finish()); !errors.Is(err, x.err) || sent != len(x.answers) || !strings.HasSuffix(rest, prompt) && x.name != "quiet batch" {
			t.Errorf("%s: %v, sent %d times, left %q", x.name, err, sent, rest)
		}
	}
	// Nothing goes to a prompt but the sign to stop, for a receiver that is
	// only starting.
	p := NewPort(writer(func(b []byte) {
		if len(bytes.Trim(b, "\x18\b")) > 0 {
			t.Errorf("sent %q", b)
		}
	}))
	p.Feed([]byte("Copyright (C) 2026 C\r\nCore-01#"))
	ctx, cancel := context.WithTimeout(t.Context(), time.Second/2)
	defer cancel()
	if err := send["y"](ctx, p); !errors.Is(err, context.DeadlineExceeded) {
		t.Error(err)
	}
}

type writer func([]byte)

func (w writer) Write(b []byte) (int, error) { w(b); return len(b), nil }

func TestDetector(t *testing.T) {
	for in, want := range map[string]string{
		"rz waiting to receive.**\x18B0100000023be50\r\x8a\x11": "send",
		"***\x18B00000000000000\r":                              "receive",
		"** bold ** \x18B":                                      "",
	} {
		for i := 0; i <= len(in); i++ {
			var d Detector
			m, _ := d.Find([]byte(in[:i]))
			if m == "" {
				m, _ = d.Find([]byte(in[i:]))
			}
			if m != want {
				t.Fatalf("%q at %d: %q", in, i, m)
			}
		}
	}
	for in, want := range map[string]string{"../../etc/passwd": "passwd", `C:\x\y.txt`: "y.txt", "..": "received", "a:b": "received", "ok": "ok"} {
		if got := baseName(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}
