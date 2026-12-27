package app

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/argentumseven/gigaputty/internal/xfer"
)

func utf16Of(s string) []uint16 { return utf16.Encode([]rune(s)) }

// dirSink stores received files in a directory without overwriting anything.
type dirSink struct {
	dir   string
	names []string // as they are stored
}

// result says what was stored, and under which name.
func (d *dirSink) result() string { return about("Received", d.names) + " in " + d.dir }

func about(did string, names []string) string {
	if len(names) == 1 {
		return did + " " + names[0]
	}
	return did + " " + strconv.Itoa(len(names)) + " files"
}

func sent(files []xfer.File) string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = f.Name
	}
	return about("Sent", names)
}

type receivedFile struct {
	*os.File
	mod    time.Time
	broken bool
}

func (f *receivedFile) Broken() { f.broken = true }

func (f *receivedFile) Close() error {
	err := f.File.Close()
	if f.broken { // it must not look like a whole one
		os.Remove(f.Name())
	} else if !f.mod.IsZero() {
		os.Chtimes(f.Name(), f.mod, f.mod)
	}
	return err
}

func (d *dirSink) Create(name string, _ int64, mod time.Time) (io.WriteCloser, error) {
	// The name comes from the other side: only its last element counts.
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	if name == "." || name == ".." || name == "/" || strings.ContainsAny(name, "\x00:") {
		name = "received"
	}
	f, err := createNew(filepath.Join(d.dir, name))
	if err != nil {
		return nil, err
	}
	d.names = append(d.names, filepath.Base(f.Name()))
	return &receivedFile{File: f, mod: mod}, nil
}

// createNew creates path, or "name (2).ext" when it exists.
func createNew(path string) (*os.File, error) {
	ext := filepath.Ext(path)
	base := strings.TrimSuffix(path, ext)
	for i := 1; ; i++ {
		p := path
		if i > 1 {
			p = base + " (" + itoa(i) + ")" + ext
		}
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) && i < 1000 {
			continue
		}
		return f, err
	}
}

// Downloads is the folder for received files.
func Downloads() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return os.TempDir()
	}
	if d := filepath.Join(home, "Downloads"); isDir(d) {
		return d
	}
	return home
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

var errTransfer = errors.New("a file transfer is running in this terminal")
var errTerminalTransferBlocked = errors.New("STIG hardening blocks terminal file transfers. Use SFTP or SCP over SSH-2")

// transfer runs a protocol on the terminal connection. rest is input that was
// already read.
func (t *Tab) transfer(ctx context.Context, name string, rest []byte, fn func(ctx context.Context, p *xfer.Port) (string, error)) error {
	if t.app.security.Strict() {
		return errTerminalTransferBlocked
	}
	t.mu.Lock()
	if t.conn == nil {
		t.mu.Unlock()
		return errNotConnected
	}
	p := xfer.NewPort(t.conn)
	ctx = bindAttempt(ctx, t, t.life)
	if t.port != nil {
		t.mu.Unlock()
		return errTransfer
	}
	ctx, stop := context.WithCancel(ctx)
	t.port, t.halt = p, stop
	t.mu.Unlock()
	if len(rest) > 0 {
		p.Feed(rest)
	}
	t.app.start(ctx, t.ID, "transfer", name, func(ctx context.Context, j *job) error {
		defer stop()
		p.Progress = func(x xfer.Progress) { t.app.progress(j, x.Name, x.Done, x.Size) }
		err := ctx.Err()
		result := ""
		if err == nil {
			result, err = fn(ctx, p)
		}
		if err == nil {
			t.app.result(j, result)
		}
		t.mu.Lock()
		t.port = nil
		t.mu.Unlock()
		left := p.Finish()
		if len(left) > 0 {
			t.output(left, left)
		}
		return err
	})
	return nil
}

// zmodem reacts to a transfer started on the server.
func (t *Tab) zmodem(ctx context.Context, mode string, rest []byte) {
	fn := func(ctx context.Context, p *xfer.Port) (string, error) {
		if mode == "receive" {
			var dir string
			err := t.app.ask(ctx, t.ID, "receive", map[string]any{"dir": Downloads()}, &dir)
			if err != nil {
				p.Cancel()
				return "", err
			}
			return receive(ctx, p, dir, xfer.ReceiveZ)
		}
		var paths []string
		err := t.app.ask(ctx, t.ID, "send", nil, &paths)
		if err != nil {
			p.Cancel()
			return "", err
		}
		files, err := localFiles(paths)
		if err != nil {
			p.Cancel()
			return "", err
		}
		return sent(files), xfer.SendZ(ctx, p, files)
	}
	if err := t.transfer(ctx, "ZMODEM", rest, fn); err != nil {
		t.app.shell.Emit("notice", map[string]any{"tab": t.ID, "text": err.Error()})
	}
}

func receive(ctx context.Context, p *xfer.Port, dir string, fn func(context.Context, *xfer.Port, xfer.Sink) error) (string, error) {
	d := &dirSink{dir: dir}
	err := fn(ctx, p, d)
	return d.result(), err
}

func localFiles(paths []string) (files []xfer.File, err error) {
	if len(paths) == 0 {
		return nil, errors.New("no files chosen")
	}
	for _, p := range paths {
		f, err := xfer.LocalFile(p)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// SendFiles sends local files over the terminal with xmodem, xmodem-1k,
// ymodem or zmodem.
func (a *App) SendFiles(tab, protocol string, paths []string) error {
	if a.security.Strict() {
		return errTerminalTransferBlocked
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	files, err := localFiles(paths)
	if err != nil {
		return err
	}
	var fn func(ctx context.Context, p *xfer.Port) (string, error)
	switch protocol {
	case "xmodem", "xmodem-1k":
		if len(files) > 1 {
			return errors.New("XMODEM sends one file at a time")
		}
		fn = func(ctx context.Context, p *xfer.Port) (string, error) {
			return sent(files), xfer.SendX(ctx, p, files[0], protocol == "xmodem-1k")
		}
	case "ymodem":
		fn = func(ctx context.Context, p *xfer.Port) (string, error) { return sent(files), xfer.SendY(ctx, p, files) }
	case "zmodem":
		fn = func(ctx context.Context, p *xfer.Port) (string, error) { return sent(files), xfer.SendZ(ctx, p, files) }
	default:
		return errors.New("unknown protocol " + protocol)
	}
	return t.transfer(a.ctx, strings.ToUpper(protocol), nil, fn)
}

// ReceiveFiles receives files over the terminal. For xmodem, dest is a file;
// otherwise a directory.
func (a *App) ReceiveFiles(tab, protocol, dest string) error {
	if a.security.Strict() {
		return errTerminalTransferBlocked
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	var fn func(ctx context.Context, p *xfer.Port) (string, error)
	switch protocol {
	case "xmodem":
		fn = func(ctx context.Context, p *xfer.Port) (string, error) {
			f, err := createNew(dest)
			if err != nil {
				p.Cancel()
				return "", err
			}
			err = errors.Join(xfer.ReceiveX(ctx, p, f, filepath.Base(dest)), f.Close())
			if err != nil {
				os.Remove(f.Name()) // ours, and incomplete
			}
			return "Received " + f.Name(), err
		}
	case "ymodem":
		fn = func(ctx context.Context, p *xfer.Port) (string, error) { return receive(ctx, p, dest, xfer.ReceiveY) }
	case "zmodem":
		fn = func(ctx context.Context, p *xfer.Port) (string, error) { return receive(ctx, p, dest, xfer.ReceiveZ) }
	default:
		return errors.New("unknown protocol " + protocol)
	}
	return t.transfer(a.ctx, strings.ToUpper(protocol), nil, fn)
}
