package serve

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"path"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

func (s *Server) ftp(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.Listening = l.Addr().String()
	srv := ftpserver.NewFtpServer(&ftpDriver{s: s, l: s.limit(l)})
	if err := srv.Listen(); err != nil {
		l.Close()
		return err
	}
	go srv.Serve()
	s.stop = func() { srv.Stop() }
	return nil
}

type ftpDriver struct {
	s *Server
	l net.Listener
}

func (d *ftpDriver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{
		Listener: d.l, Banner: "Ready", IdleTimeout: 600, ActiveTransferPortNon20: true, DisableSite: true,
		// Many devices are behind translation, but data must come from the
		// address that signed in.
		ActiveConnectionsCheck: ftpserver.IPMatchRequired, PasvConnectionsCheck: ftpserver.IPMatchRequired,
		DefaultTransferType: ftpserver.TransferTypeBinary, DisableASCIIConversion: true,
	}, nil
}

type ftpClient struct {
	ftpserver.ClientContext
}

func (c ftpClient) Close() error { return c.ClientContext.Close() }

func (d *ftpDriver) ClientConnected(cc ftpserver.ClientContext) (string, error) {
	d.s.track(ftpClient{cc})
	return "Ready", nil
}
func (d *ftpDriver) ClientDisconnected(cc ftpserver.ClientContext) {
	d.s.mu.Lock()
	delete(d.s.conns, ftpClient{cc})
	d.s.mu.Unlock()
}
func (d *ftpDriver) GetTLSConfig() (*tls.Config, error) { return nil, errors.New("not configured") }
func (d *ftpDriver) AuthUser(cc ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	if err := d.s.login(cc.RemoteAddr().String(), user, pass); err != nil {
		d.s.event(cc.RemoteAddr().String(), "denied", user, 0, err)
		return nil, err
	}
	return &rootFs{s: d.s, peer: cc.RemoteAddr().String(), sent: &uploads{}}, nil
}

// rootFs is the folder as seen by an FTP client.
type rootFs struct {
	s    *Server
	peer string
	sent *uploads
}

func (r *rootFs) Name() string { return "folder" }

func (r *rootFs) writable() error {
	if !r.s.Write {
		return errReadOnly
	}
	return nil
}

// mayReplace guards operations that lose a file.
func (r *rootFs) mayReplace() error {
	if err := r.writable(); err != nil {
		return err
	}
	if !r.s.Overwrite {
		return errors.New("this server does not replace or delete files")
	}
	return nil
}

func (r *rootFs) Create(name string) (afero.File, error) {
	return r.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
}
func (r *rootFs) Open(name string) (afero.File, error) { return r.OpenFile(name, os.O_RDONLY, 0) }
func (r *rootFs) OpenFile(name string, flag int, _ os.FileMode) (afero.File, error) {
	if flag&(os.O_WRONLY|os.O_RDWR) != 0 {
		if flag&os.O_APPEND != 0 || flag&os.O_TRUNC == 0 {
			return nil, errors.New("continuing an upload is not supported")
		}
		u, err := r.s.create(name, r.peer, r.sent)
		if err != nil {
			r.s.event(r.peer, "denied", name, 0, err)
			return nil, err
		}
		return &ftpUpload{upload: u}, nil
	}
	f, err := r.s.open(name)
	if err != nil {
		r.s.event(r.peer, "denied", name, 0, err)
		return nil, err
	}
	return &ftpDownload{File: f, r: r, name: name}, nil
}

type ftpUpload struct {
	*upload
	err error
}

func (f *ftpUpload) Close() error { return f.finish(f.err) }

// TransferError is called when the connection broke, before Close.
func (f *ftpUpload) TransferError(err error) { f.err = err }

type ftpDownload struct {
	*os.File
	r    *rootFs
	name string
	err  error
}

func (f *ftpDownload) TransferError(err error) { f.err = err }
func (f *ftpDownload) Close() error {
	if st, err := f.File.Stat(); err == nil && !st.IsDir() {
		n, _ := f.File.Seek(0, io.SeekCurrent)
		f.r.s.event(f.r.peer, "sent", f.name, n, f.err)
	}
	return f.File.Close()
}

func (r *rootFs) Mkdir(name string, _ os.FileMode) error {
	if err := r.writable(); err != nil {
		return err
	}
	return plainOrNil(r.s.root.Mkdir(clean(name), 0o755))
}
func (r *rootFs) MkdirAll(name string, _ os.FileMode) error {
	if err := r.writable(); err != nil {
		return err
	}
	return plainOrNil(r.s.root.MkdirAll(clean(name), 0o755))
}
func (r *rootFs) Remove(name string) error {
	if err := r.mayReplace(); err != nil {
		return err
	}
	return plainOrNil(r.s.root.Remove(clean(name)))
}
func (r *rootFs) RemoveAll(name string) error {
	if err := r.mayReplace(); err != nil {
		return err
	}
	if path.Clean("/"+name) == "/" {
		return os.ErrPermission
	}
	return plainOrNil(r.s.root.RemoveAll(clean(name)))
}
func (r *rootFs) Rename(from, to string) error {
	if err := r.writable(); err != nil {
		return err
	}
	r.s.filesMu.Lock()
	defer r.s.filesMu.Unlock()
	if !r.s.Overwrite {
		info, err := r.s.root.Lstat(clean(from))
		if err != nil {
			return plain(err)
		}
		if !r.sent.has(clean(from), info) {
			return os.ErrPermission
		}
		if _, err = r.s.root.Lstat(clean(to)); !os.IsNotExist(err) {
			return os.ErrPermission
		}
	}
	err := r.s.root.Rename(clean(from), clean(to))
	if err == nil {
		r.sent.moved(clean(from), clean(to))
	}
	return plainOrNil(err)
}
func (r *rootFs) Stat(name string) (os.FileInfo, error) {
	i, err := r.s.root.Stat(or(clean(name), "."))
	return i, plainOrNil(err)
}
func (r *rootFs) Chmod(string, os.FileMode) error { return nil }
func (r *rootFs) Chown(string, int, int) error    { return os.ErrPermission }
func (r *rootFs) Chtimes(name string, a, m time.Time) error {
	if err := r.writable(); err != nil {
		return err
	}
	return plainOrNil(r.s.root.Chtimes(clean(name), a, m))
}

func plainOrNil(err error) error {
	if err == nil {
		return nil
	}
	return plain(err)
}
