package app

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/textproto"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// fileConn is a connection without a terminal: FTP, FTPS, SFTP or SCP alone.
type fileConn struct {
	fs     remoteFS
	client *transport.SSHClient // SFTP or SCP
	info   transport.Info
	alive  func() error
	stop   func()
	once   sync.Once
	done   chan struct{}
}

func (c *fileConn) Read([]byte) (int, error)    { <-c.done; return 0, io.EOF }
func (c *fileConn) Write(b []byte) (int, error) { return len(b), nil }
func (c *fileConn) Resize(int, int) error       { return nil }
func (c *fileConn) Info() transport.Info        { return c.info }
func (c *fileConn) Close() error {
	c.once.Do(func() { close(c.done); c.stop() })
	return nil
}
func (c *fileConn) NoOp() error {
	err := c.alive()
	if err != nil {
		c.Close()
	}
	return err
}

func openFiles(ctx context.Context, o *transport.Options) (transport.Conn, error) {
	c := &fileConn{done: make(chan struct{})}
	if o.Session.Protocol == model.ProtoSFTP || o.Session.Protocol == model.ProtoSCP {
		cl, err := transport.DialSSH(ctx, o)
		if err != nil {
			return nil, err
		}
		if o.Session.Protocol == model.ProtoSCP {
			// SCP opens one exec channel per copy. No shell, PTY or SFTP
			// subsystem is needed, even on a device with a single channel.
			c.client, c.info = cl, cl.Info()
			c.stop = func() { cl.Close() }
			c.alive = func() error {
				_, _, err := cl.SendRequest("keepalive@openssh.com", false, nil)
				return err
			}
			go func() { cl.Wait(); c.Close() }()
			return c, nil
		}
		f, err := openSFTP(cl)
		if err != nil {
			cl.Close()
			return nil, err
		}
		c.client, c.info, c.fs = cl, cl.Info(), remoteSet{f}
		c.stop = func() { f.Close(); cl.Close() }
		c.alive = func() error { _, err := f.Getwd(); return err }
		go func() { cl.Wait(); c.Close() }()
		return c, nil
	}
	fs, err := dialFTP(ctx, o)
	if err != nil {
		return nil, err
	}
	c.fs, c.info = fs, fs.info
	c.stop = func() { fs.close(); fs.dialer.Close() }
	c.alive = fs.noop
	return c, nil
}

// ftpSet is an FTP connection. The protocol handles one request at a time.
type ftpSet struct {
	mu     sync.Mutex
	c      *ftp.ServerConn
	dial   func(ctx context.Context) (*ftp.ServerConn, error)
	dialer *transport.Dialer
	info   transport.Info
}

// The FTP library leaves its final-reply timeout on the control socket.
// Give each command a fresh, finite deadline after user inactivity.
type ftpControl struct{ net.Conn }

func (c ftpControl) Write(b []byte) (int, error) {
	if err := c.SetDeadline(time.Now().Add(time.Minute)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

func dialFTP(ctx context.Context, o *transport.Options) (*ftpSet, error) {
	d, err := transport.NewDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	s := &ftpSet{dialer: d, info: transport.Info{Protocol: o.Session.Protocol, Remote: o.Address()}}
	user, pass := o.Session.Username, ""
	if user == "" {
		user, pass = "anonymous", "anonymous"
	}
	key := transport.PasswordKey(o.Session)
	stored := false
	if user != "anonymous" {
		pass, stored = o.Secrets.Get(key)
	}
	var cfg *tls.Config
	if o.Session.Protocol == model.ProtoFTPS {
		cfg = transport.TLSConfig(ctx, o)
	}
	implicit := o.Session.Port == 990
	s.dial = func(ctx context.Context) (*ftp.ServerConn, error) {
		control := true
		opts := []ftp.DialOption{ftp.DialWithShutTimeout(5 * time.Second), ftp.DialWithDialFunc(func(_, addr string) (net.Conn, error) {
			dctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			c, err := d.Dial(dctx, addr)
			if err != nil {
				return nil, err
			}
			first := control
			control = false
			if first {
				c = ftpControl{c}
			}
			if cfg == nil || first && !implicit {
				return c, nil // plain, or secured by the library after AUTH TLS
			}
			return tls.Client(c, cfg), nil
		})}
		if cfg != nil && !implicit {
			opts = append(opts, ftp.DialWithExplicitTLS(cfg))
		} else if cfg != nil {
			opts = append(opts, ftp.DialWithTLS(cfg))
		}
		c, err := ftp.Dial(o.Address(), opts...)
		if err != nil {
			return nil, err
		}
		if err := c.Login(user, pass); err != nil {
			c.Quit()
			return nil, err
		}
		return c, nil
	}
	o.Prompter.Status("Connecting to " + o.Address())
	for try := 0; ; try++ {
		var savePass bool
		if user != "anonymous" && !stored {
			v, save, err := o.Prompter.Secret(ctx, transport.SecretQuestion{Title: or(o.Session.Name, o.Session.Host), Prompt: "Password for " + user, Retry: try > 0, CanSave: o.Session.ID != "" || o.Session.CredentialID != ""})
			if err != nil {
				d.Close()
				return nil, err
			}
			pass, savePass = v, save
		}
		s.c, err = s.dial(context.WithoutCancel(ctx))
		var code *textproto.Error
		if errors.As(err, &code) && code.Code == ftp.StatusNotLoggedIn && user != "anonymous" && try < 3 {
			stored = false
			continue
		}
		if err != nil {
			d.Close()
			return nil, err
		}
		if !stored && user != "anonymous" {
			if savePass {
				if err := o.Secrets.Set(key, pass); err != nil {
					s.c.Quit()
					d.Close()
					return nil, err
				}
			} else {
				o.Secrets.Remember(key, pass)
			}
		}
		s.info.Encrypted = cfg != nil
		return s, nil
	}
}

func (s *ftpSet) close() {
	if s.mu.TryLock() {
		s.c.Quit()
		s.mu.Unlock()
	}
}

func (s *ftpSet) noop() error {
	if !s.mu.TryLock() {
		return nil // busy, so it is alive
	}
	defer s.mu.Unlock()
	return s.c.NoOp()
}

func (s *ftpSet) fork(ctx context.Context) (remoteFS, func(), error) {
	c, err := s.dial(ctx)
	if err != nil {
		return nil, nil, err
	}
	f := &ftpSet{c: c, dial: s.dial, dialer: s.dialer, info: s.info}
	return f, func() { c.Quit() }, nil
}

type ftpInfo struct{ e *ftp.Entry }

func (i ftpInfo) Name() string       { return path.Base(i.e.Name) }
func (i ftpInfo) Size() int64        { return int64(i.e.Size) }
func (i ftpInfo) ModTime() time.Time { return i.e.Time }
func (i ftpInfo) IsDir() bool        { return i.e.Type == ftp.EntryTypeFolder }
func (i ftpInfo) Sys() any           { return nil }
func (i ftpInfo) Mode() os.FileMode {
	switch i.e.Type {
	case ftp.EntryTypeFolder:
		return os.ModeDir | 0o755
	case ftp.EntryTypeLink:
		return os.ModeSymlink | 0o777
	}
	return 0o644
}

func (s *ftpSet) home() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.CurrentDir()
}
func (s *ftpSet) abs(p string) (string, error) { return path.Clean("/" + p), nil }

func (s *ftpSet) list(p string) ([]os.FileInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	es, err := s.c.List(p)
	var out []os.FileInfo
	for _, e := range es {
		if n := path.Base(e.Name); n != "." && n != ".." && n != "/" {
			out = append(out, ftpInfo{e})
		}
	}
	return out, err
}

func (s *ftpSet) lstat(p string) (os.FileInfo, error) {
	p = path.Clean(p)
	if p == "/" {
		return ftpInfo{&ftp.Entry{Name: "/", Type: ftp.EntryTypeFolder}}, nil
	}
	// Not every server can describe a single file; all can list its folder.
	list, err := s.list(path.Dir(p))
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		if i.Name() == path.Base(p) {
			return i, nil
		}
	}
	return nil, os.ErrNotExist
}

func (s *ftpSet) stat(p string) (os.FileInfo, error) {
	i, err := s.lstat(p)
	if err != nil || i.Mode()&os.ModeSymlink == 0 {
		return i, err
	}
	target := i.(ftpInfo).e.Target
	if target == "" {
		return nil, errors.New("this link has no known target")
	}
	if !strings.HasPrefix(target, "/") {
		target = path.Join(path.Dir(p), target)
	}
	if i, err = s.lstat(target); err == nil && i.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("this link points to another link")
	}
	return i, err
}

func (s *ftpSet) mkdir(p string) error {
	if i, err := s.lstat(p); err == nil && i.IsDir() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.MakeDir(p)
}

type unlockCloser struct {
	io.ReadCloser
	unlock func()
}

func (u unlockCloser) Close() error { defer u.unlock(); return u.ReadCloser.Close() }

func (s *ftpSet) open(p string, at int64) (io.ReadCloser, error) {
	s.mu.Lock()
	r, err := s.c.RetrFrom(p, uint64(at))
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return unlockCloser{r, s.mu.Unlock}, nil
}

type storing struct {
	*io.PipeWriter
	done chan error
}

func (w storing) Close() error { w.PipeWriter.Close(); return <-w.done }

func (s *ftpSet) create(p string, at int64) (io.WriteCloser, error) {
	r, w := io.Pipe()
	st := storing{w, make(chan error, 1)}
	s.mu.Lock()
	go func() {
		err := s.c.StorFrom(p, r, uint64(at))
		s.mu.Unlock()
		if err != nil {
			r.CloseWithError(err)
		}
		st.done <- err
	}()
	return st, nil
}

func (s *ftpSet) stage(p string, at int64) (io.WriteCloser, error) {
	return s.create(p, at)
}

func (s *ftpSet) rename(from, to string, replace bool) error {
	// FTP has no atomic no-replace flag. Recheck immediately before RNFR,
	// and never delete a destination if the server refuses RNTO.
	if !replace {
		if _, err := s.lstat(to); err == nil {
			return os.ErrExist
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.c.Rename(from, to)
}
func (s *ftpSet) remove(p string) error    { s.mu.Lock(); defer s.mu.Unlock(); return s.c.Delete(p) }
func (s *ftpSet) removeDir(p string) error { s.mu.Lock(); defer s.mu.Unlock(); return s.c.RemoveDir(p) }
func (s *ftpSet) chmod(string, os.FileMode) error {
	return errors.New("FTP cannot change permissions")
}
func (s *ftpSet) join(a, b string) string { return path.Join(a, b) }
func (s *ftpSet) base(p string) string    { return path.Base(p) }
func (s *ftpSet) finish(p string, i os.FileInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.c.IsSetTimeSupported() {
		s.c.SetTime(p, i.ModTime())
	}
}
