package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"

	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Entry is one file in a listing.
type Entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir,omitempty"`
	Link bool   `json:"link,omitempty"`
	Size int64  `json:"size"`
	Time int64  `json:"time"` // ms
	Mode string `json:"mode"`
}

// Listing is the content of a directory.
type Listing struct {
	Path    string  `json:"path"`
	Parent  string  `json:"parent"`
	Entries []Entry `json:"entries"`
}

func listing(p, parent string, infos []os.FileInfo) Listing {
	l := Listing{Path: p, Parent: parent, Entries: []Entry{}}
	for _, i := range infos {
		l.Entries = append(l.Entries, Entry{Name: i.Name(), Dir: i.IsDir(), Link: i.Mode()&os.ModeSymlink != 0, Size: i.Size(), Time: i.ModTime().UnixMilli(), Mode: modeText(i.Mode())})
	}
	slices.SortFunc(l.Entries, func(a, b Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return l
}

// remoteFS is a file system on a server.
type remoteFS interface {
	fileSet
	home() (string, error)
	abs(p string) (string, error)
	lstat(p string) (os.FileInfo, error)
	removeDir(p string) error
	chmod(p string, m os.FileMode) error
	// fork returns a file system for one long transfer, so that browsing
	// keeps working. release ends it.
	fork(ctx context.Context) (fs remoteFS, release func(), err error)
}

// remote returns the files of a tab. SFTP is opened on first use.
func (a *App) remote(tab string) (remoteFS, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	conn := t.conn
	t.mu.Unlock()
	if f, ok := conn.(*fileConn); ok {
		if f.fs == nil {
			return nil, errors.New("SCP copies a file by name. Use SFTP to browse folders")
		}
		return f.fs, nil
	}
	c, err := a.ssh(tab)
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	f := a.sftps[c]
	a.mu.Unlock()
	if f == nil {
		if f, err = openSFTP(c); err != nil {
			return nil, err
		}
		a.mu.Lock()
		a.sftps[c] = f
		a.mu.Unlock()
		go func() {
			c.Wait()
			f.Close()
			a.mu.Lock()
			delete(a.sftps, c)
			a.mu.Unlock()
		}()
	}
	return remoteSet{f}, nil
}

// A rejected session channel occurs before a subsystem is requested. The
// same server might still accept SFTP on a separate SSH connection.
var (
	ErrFileChannelLimit = errors.New("The device refused the file transfer channel. Try a separate connection in Files.")
	ErrNoSFTP           = errors.New("The device did not accept the SFTP subsystem.")
)

func fileSession(c *transport.SSHClient) (*ssh.Session, error) {
	s, err := c.NewSession()
	var refusal *ssh.OpenChannelError
	if errors.As(err, &refusal) && refusal.Reason == ssh.ResourceShortage {
		return nil, ErrFileChannelLimit
	}
	return s, err
}

func openSFTP(c *transport.SSHClient) (*sftp.Client, error) {
	s, err := fileSession(c)
	if err != nil {
		return nil, err
	}
	in, err1 := s.StdinPipe()
	out, err2 := s.StdoutPipe()
	if err := errors.Join(err1, err2); err != nil {
		s.Close()
		return nil, err
	}
	if err := s.RequestSubsystem("sftp"); err != nil {
		s.Close()
		return nil, ErrNoSFTP
	}
	f, err := sftp.NewClientPipe(out, in, sftp.UseConcurrentWrites(true))
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("could not start the SFTP browser: %w", err)
	}
	return f, nil
}

// ListRemote lists a directory on the server; "" is the home directory.
func (a *App) ListRemote(tab, dir string) (Listing, error) {
	f, err := a.remote(tab)
	if err != nil {
		return Listing{}, err
	}
	if dir == "" {
		dir, err = f.home()
	} else {
		dir, err = f.abs(dir)
	}
	if err != nil {
		return Listing{}, err
	}
	infos, err := f.list(dir)
	if err != nil {
		return Listing{}, fmt.Errorf("%s: %w", dir, err)
	}
	for i, x := range infos { // show links to directories as directories
		if x.Mode()&os.ModeSymlink != 0 {
			if st, err := f.stat(path.Join(dir, x.Name())); err == nil {
				infos[i] = linkInfo{st, x}
			}
		}
	}
	return listing(dir, path.Dir(dir), infos), nil
}

type linkInfo struct {
	os.FileInfo
	link os.FileInfo
}

func (l linkInfo) Name() string      { return l.link.Name() }
func (l linkInfo) Mode() os.FileMode { return l.FileInfo.Mode() | os.ModeSymlink }

// ListLocal lists a directory on this computer; "" is the home directory.
func (a *App) ListLocal(dir string) (Listing, error) {
	if dir == "" {
		var err error
		if dir, err = os.UserHomeDir(); err != nil {
			return Listing{}, err
		}
	}
	if runtime.GOOS == "windows" && dir == `\` {
		l := Listing{Path: `\`, Parent: `\`}
		for c := 'A'; c <= 'Z'; c++ {
			if isDir(string(c) + `:\`) {
				l.Entries = append(l.Entries, Entry{Name: string(c) + `:\`, Dir: true})
			}
		}
		return l, nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Listing{}, err
	}
	des, err := os.ReadDir(dir)
	if err != nil {
		return Listing{}, err
	}
	var infos []os.FileInfo
	for _, d := range des {
		i, err := d.Info()
		if err != nil {
			continue
		}
		if i.Mode()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(dir, d.Name())); err == nil {
				i = linkInfo{st, i}
			}
		}
		infos = append(infos, i)
	}
	parent := filepath.Dir(dir)
	if runtime.GOOS == "windows" && parent == dir {
		parent = `\`
	}
	return listing(dir, parent, infos), nil
}

// JoinLocal appends a name to a local path.
func (a *App) JoinLocal(dir, name string) string {
	if dir == `\` {
		return name
	}
	return filepath.Join(dir, name)
}

func (a *App) MakeRemoteDir(tab, p string) error {
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	return f.mkdir(p)
}

func (a *App) MakeLocalDir(p string) error { return os.Mkdir(p, 0o755) }

// RenameRemote refuses to replace an existing file.
func (a *App) RenameRemote(tab, from, to string) error {
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	if _, err := f.lstat(to); err == nil {
		return fmt.Errorf("%s already exists", to)
	}
	return f.rename(from, to)
}

func (a *App) ChmodRemote(tab, p, octal string) error {
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	m, err := strconv.ParseUint(octal, 8, 12)
	if err != nil {
		return errors.New("permissions are three or four digits from 0 to 7")
	}
	return f.chmod(p, os.FileMode(m&0o777)|os.FileMode(m&0o1000)<<11|os.FileMode(m&0o6000)<<12)
}

// modeText writes permissions as ls does, for example -rwsr-xr-x.
func modeText(m os.FileMode) string {
	b := []byte(m.Perm().String())
	for _, k := range []struct {
		bit  os.FileMode
		sign byte
	}{{os.ModeDir, 'd'}, {os.ModeSymlink, 'l'}, {os.ModeNamedPipe, 'p'}, {os.ModeSocket, 's'}, {os.ModeDevice, 'b'}, {os.ModeCharDevice, 'c'}} {
		if m&k.bit != 0 {
			b[0] = k.sign
		}
	}
	for _, k := range []struct {
		bit os.FileMode
		at  int
		on  string // without and with the right to run
	}{{os.ModeSetuid, 3, "Ss"}, {os.ModeSetgid, 6, "Ss"}, {os.ModeSticky, 9, "Tt"}} {
		if m&k.bit != 0 {
			sign := k.on[0]
			if b[k.at] == 'x' {
				sign = k.on[1]
			}
			b[k.at] = sign
		}
	}
	return string(b)
}

// DeleteRemote deletes files and folders with everything in them.
func (a *App) DeleteRemote(tab string, paths []string) error {
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	var del func(p string) error
	del = func(p string) error {
		st, err := f.lstat(p) // a link is removed, not what it points to
		if err != nil {
			return err
		}
		if !st.IsDir() {
			return f.remove(p)
		}
		list, err := f.list(p)
		if err != nil {
			return err
		}
		for _, x := range list {
			if err := del(path.Join(p, x.Name())); err != nil {
				return err
			}
		}
		return f.removeDir(p)
	}
	for _, p := range paths {
		if path.Clean(p) == "/" || path.Clean(p) == "." {
			return errors.New("refusing to delete " + p)
		}
		if err := del(p); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	return nil
}

const maxEdit = 2 << 20

// ReadRemote opens a small text file for editing.
func (a *App) ReadRemote(tab, p string) (string, error) {
	f, err := a.remote(tab)
	if err != nil {
		return "", err
	}
	r, err := f.open(p, 0)
	if err != nil {
		return "", err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, maxEdit+1))
	if err != nil {
		return "", err
	}
	if len(b) > maxEdit {
		return "", errors.New("this file is too large to edit here, download it instead")
	}
	if bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", errors.New("this is not a text file, download it instead")
	}
	return string(b), nil
}

// WriteRemote saves an edited file. old is the text that was loaded; a file
// that changed on the server since then is not overwritten.
func (a *App) WriteRemote(tab, p, old, text string) error {
	now, err := a.ReadRemote(tab, p)
	if err != nil {
		return err
	}
	if now != old {
		return errors.New("the file was changed on the server in the meantime; reload it first")
	}
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	// Written in place to keep owner, permissions and links.
	w, err := f.create(p, 0)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(text))
	return errors.Join(err, w.Close())
}

// fileSet hides whether files are here or on the server.
type fileSet interface {
	stat(p string) (os.FileInfo, error)
	list(p string) ([]os.FileInfo, error)
	mkdir(p string) error
	open(p string, at int64) (io.ReadCloser, error)
	create(p string, at int64) (io.WriteCloser, error)
	rename(from, to string) error
	remove(p string) error
	join(a, b string) string
	base(p string) string
	finish(p string, i os.FileInfo)
}

type localSet struct{}

func (localSet) stat(p string) (os.FileInfo, error) { return os.Stat(p) }
func (localSet) list(p string) (out []os.FileInfo, err error) {
	des, err := os.ReadDir(p)
	for _, d := range des {
		if i, err := os.Stat(filepath.Join(p, d.Name())); err == nil {
			out = append(out, named{i, d.Name()})
		}
	}
	return out, err
}

type named struct {
	os.FileInfo
	name string
}

func (n named) Name() string { return n.name }

func (localSet) mkdir(p string) error { return os.MkdirAll(p, 0o755) }
func (localSet) open(p string, at int64) (io.ReadCloser, error) {
	f, err := os.Open(p)
	if err == nil {
		_, err = f.Seek(at, io.SeekStart)
	}
	return f, err
}
func (localSet) create(p string, at int64) (io.WriteCloser, error) {
	flag := os.O_WRONLY | os.O_CREATE
	if at == 0 {
		flag |= os.O_TRUNC
	}
	f, err := os.OpenFile(p, flag, 0o644)
	if err == nil && at > 0 {
		_, err = f.Seek(at, io.SeekStart)
	}
	return f, err
}
func (localSet) rename(a, b string) error { return os.Rename(a, b) }
func (localSet) remove(p string) error    { return os.Remove(p) }
func (localSet) join(a, b string) string  { return filepath.Join(a, b) }
func (localSet) base(p string) string     { return filepath.Base(p) }
func (localSet) finish(p string, i os.FileInfo) {
	os.Chtimes(p, i.ModTime(), i.ModTime())
}

type remoteSet struct{ c *sftp.Client }

func (r remoteSet) stat(p string) (os.FileInfo, error)   { return r.c.Stat(p) }
func (r remoteSet) list(p string) ([]os.FileInfo, error) { return r.c.ReadDir(p) }
func (r remoteSet) mkdir(p string) error                 { return r.c.MkdirAll(p) }
func (r remoteSet) open(p string, at int64) (io.ReadCloser, error) {
	f, err := r.c.Open(p)
	if err == nil && at > 0 {
		_, err = f.Seek(at, io.SeekStart)
	}
	return f, err
}
func (r remoteSet) create(p string, at int64) (io.WriteCloser, error) {
	flag := os.O_WRONLY | os.O_CREATE
	if at == 0 {
		flag |= os.O_TRUNC
	}
	f, err := r.c.OpenFile(p, flag)
	if err == nil && at > 0 {
		_, err = f.Seek(at, io.SeekStart)
	}
	return f, err
}
func (r remoteSet) rename(a, b string) error {
	if err := r.c.PosixRename(a, b); err == nil {
		return nil
	}
	r.c.Remove(b)
	return r.c.Rename(a, b)
}
func (r remoteSet) remove(p string) error   { return r.c.Remove(p) }
func (r remoteSet) join(a, b string) string { return path.Join(a, b) }
func (r remoteSet) base(p string) string    { return path.Base(p) }
func (r remoteSet) finish(p string, i os.FileInfo) {
	r.c.Chtimes(p, i.ModTime(), i.ModTime())
	if runtime.GOOS != "windows" {
		r.c.Chmod(p, i.Mode().Perm())
	}
}

func (r remoteSet) home() (string, error)               { return r.c.RealPath(".") }
func (r remoteSet) abs(p string) (string, error)        { return r.c.RealPath(p) }
func (r remoteSet) lstat(p string) (os.FileInfo, error) { return r.c.Lstat(p) }
func (r remoteSet) removeDir(p string) error            { return r.c.RemoveDirectory(p) }
func (r remoteSet) chmod(p string, m os.FileMode) error { return r.c.Chmod(p, m) }
func (r remoteSet) fork(context.Context) (remoteFS, func(), error) {
	return r, func() {}, nil // SFTP runs requests side by side
}

// Conflict policies of Upload and Download.
const (
	keepBoth  = "rename"
	overwrite = "overwrite"
	skip      = "skip"
)

type copier struct {
	ctx      context.Context
	from, to fileSet
	policy   string
	progress func(name string, done, size int64)
	copied   int
	skipped  int
}

func (c *copier) copy(src, dst string, i os.FileInfo) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if i.IsDir() {
		if err := c.to.mkdir(dst); err != nil {
			return fmt.Errorf("%s: %w", dst, err)
		}
		list, err := c.from.list(src)
		if err != nil {
			return fmt.Errorf("%s: %w", src, err)
		}
		for _, x := range list {
			// Names come from the other side.
			if n := x.Name(); n == ".." || strings.ContainsAny(n, "/\x00") || runtime.GOOS == "windows" && strings.ContainsAny(n, `\:`) {
				return fmt.Errorf("%s: unsafe file name %q", src, n)
			}
			if x.Mode()&os.ModeSymlink != 0 {
				st, err := c.from.stat(c.from.join(src, x.Name()))
				if err != nil || st.IsDir() { // could be a loop
					c.skipped++
					continue
				}
				x = named{st, x.Name()}
			}
			if err := c.copy(c.from.join(src, x.Name()), c.to.join(dst, x.Name()), x); err != nil {
				return err
			}
		}
		return nil
	}
	if !i.Mode().IsRegular() {
		c.skipped++
		return nil
	}
	if _, err := c.to.stat(dst); err == nil {
		switch c.policy {
		case skip:
			c.skipped++
			return nil
		case keepBoth:
			ext := path.Ext(dst)
			base := strings.TrimSuffix(dst, ext)
			for n := 2; n < 1000; n++ {
				if dst = fmt.Sprintf("%s (%d)%s", base, n, ext); !c.exists(dst) {
					break
				}
			}
		}
	}
	// Written under a temporary name, so that a broken transfer never looks
	// complete and can be continued.
	part := dst + ".gppart"
	var at int64
	if st, err := c.to.stat(part); err == nil && st.Size() <= i.Size() && st.ModTime().After(i.ModTime()) {
		at = st.Size()
	}
	r, err := c.from.open(src, at)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	defer r.Close()
	w, err := c.to.create(part, at)
	if err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	name := c.from.base(src)
	c.progress(name, at, i.Size())
	done := at
	_, err = io.Copy(w, readerFunc(func(b []byte) (int, error) {
		if err := c.ctx.Err(); err != nil {
			return 0, err
		}
		n, err := r.Read(b)
		done += int64(n)
		c.progress(name, done, max(i.Size(), done))
		return n, err
	}))
	if err := errors.Join(err, w.Close()); err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	if err := c.to.rename(part, dst); err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	c.to.finish(dst, i)
	c.copied++
	return nil
}

func (c *copier) exists(p string) bool { _, err := c.to.stat(p); return err == nil }

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func (a *App) copyFiles(tab string, up bool, paths []string, dir, policy string, generation int) (*job, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	f, err := a.remote(tab)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	gen, life := t.gen, t.life
	t.mu.Unlock()
	if generation != 0 && generation != gen {
		return nil, errNotConnected
	}
	c := &copier{from: f, to: localSet{}, policy: or(policy, keepBoth)}
	title := "Download"
	if up {
		c.from, c.to, title = localSet{}, f, "Upload"
	}
	if len(paths) == 1 {
		title += " " + c.from.base(paths[0])
	} else {
		title += fmt.Sprintf(" %d items", len(paths))
	}
	return a.start(bindAttempt(a.ctx, t, life), t.ID, "transfer", title, func(ctx context.Context, j *job) error {
		fs, release, err := f.fork(ctx)
		if err != nil {
			return err
		}
		defer release()
		if up {
			c.to = fs
		} else {
			c.from = fs
		}
		c.ctx = ctx
		c.progress = func(name string, done, size int64) { a.progress(j, name, done, size) }
		for _, p := range paths {
			i, err := c.from.stat(p)
			if err != nil {
				return err
			}
			if err := c.copy(p, c.to.join(dir, c.from.base(p)), i); err != nil {
				return err
			}
		}
		if c.copied == 0 && c.skipped > 0 {
			return fmt.Errorf("nothing copied, %d skipped", c.skipped)
		}
		return nil
	}), nil
}

// Upload and Download copy files and folders over SFTP. policy says what to do
// with files that exist: rename, overwrite or skip.
func (a *App) Upload(tab string, paths []string, dir, policy string) error {
	_, err := a.copyFiles(tab, true, paths, dir, policy, 0)
	return err
}
func (a *App) Download(tab string, paths []string, dir, policy string) error {
	_, err := a.copyFiles(tab, false, paths, dir, policy, 0)
	return err
}

// ScpUpload and ScpDownload copy a single file with the older SCP protocol,
// which network devices often support when they have no SFTP server.
func (a *App) ScpUpload(tab, local, remote string) error {
	if err := checkSCPPath(remote); err != nil {
		return err
	}
	c, err := a.ssh(tab)
	if err != nil {
		return err
	}
	a.start(a.ctx, tab, "transfer", "SCP upload "+filepath.Base(local), func(ctx context.Context, j *job) error {
		f, err := os.Open(local)
		if err != nil {
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() {
			return errors.New("choose a regular file to send over SCP")
		}
		return scp(ctx, c, "scp -t "+shellQuote(remote), func(r *bufio.Reader, w io.Writer) error {
			ack := func() error {
				b, err := r.ReadByte()
				if err != nil {
					return errors.New("the device closed the copy; is SCP enabled there?")
				}
				if b != 0 {
					msg, _ := r.ReadString('\n')
					return errors.New(or(strings.TrimSpace(msg), "the device refused the file"))
				}
				return nil
			}
			if err := ack(); err != nil {
				return err
			}
			fmt.Fprintf(w, "C0644 %d %s\n", st.Size(), path.Base(filepath.ToSlash(remote)))
			if err := ack(); err != nil {
				return err
			}
			var done int64
			if _, err := io.CopyN(w, readerFunc(func(b []byte) (int, error) {
				n, err := f.Read(b)
				done += int64(n)
				a.progress(j, st.Name(), done, st.Size())
				return n, err
			}), st.Size()); err != nil {
				return err
			}
			if _, err := w.Write([]byte{0}); err != nil {
				return err
			}
			if err := ack(); err != nil {
				return err
			}
			a.result(j, "Sent "+st.Name()+" as "+remote)
			return nil
		})
	})
	return nil
}

func checkSCPPath(remote string) error {
	if strings.TrimSpace(remote) == "" || strings.ContainsAny(remote, "\r\n\x00") || strings.HasPrefix(remote, "-") || strings.HasSuffix(remote, "/") {
		return errors.New("enter a remote file path including its name")
	}
	return nil
}

func (a *App) ScpDownload(tab, remote, local string) error {
	if err := checkSCPPath(remote); err != nil {
		return err
	}
	c, err := a.ssh(tab)
	if err != nil {
		return err
	}
	a.start(a.ctx, tab, "transfer", "SCP download "+path.Base(remote), func(ctx context.Context, j *job) error {
		return scp(ctx, c, "scp -f "+shellQuote(remote), func(r *bufio.Reader, w io.Writer) error {
			w.Write([]byte{0})
			var size int64
			for {
				l, err := r.ReadString('\n')
				if err != nil {
					return errors.New("the device closed the copy; is SCP enabled there?")
				}
				if l[0] == 1 || l[0] == 2 {
					return errors.New(strings.TrimSpace(l[1:]))
				}
				if l[0] == 'T' { // times
					w.Write([]byte{0})
					continue
				}
				p := strings.SplitN(strings.TrimSpace(l), " ", 3)
				if l[0] != 'C' || len(p) != 3 {
					return fmt.Errorf("unexpected reply %q", l)
				}
				if size, err = strconv.ParseInt(p[1], 10, 64); err != nil || size < 0 {
					return fmt.Errorf("unexpected reply %q", l)
				}
				break
			}
			f, err := createNew(local)
			if err != nil {
				return err
			}
			w.Write([]byte{0})
			var done int64
			_, err = io.CopyN(f, readerFunc(func(b []byte) (int, error) {
				n, err := r.Read(b)
				done += int64(n)
				a.progress(j, path.Base(remote), min(done, size), size)
				return n, err
			}), size)
			// The byte after the data is the sender's final status.
			if err == nil {
				var code byte
				code, err = r.ReadByte()
				if err == nil && code != 0 {
					msg, _ := r.ReadString('\n')
					err = errors.New(or(strings.TrimSpace(msg), "the device could not finish sending the file"))
				}
			}
			if err := errors.Join(err, f.Close()); err != nil {
				os.Remove(f.Name()) // ours, and incomplete
				return err
			}
			a.result(j, "Received "+f.Name())
			w.Write([]byte{0})
			return nil
		})
	})
	return nil
}

func shellQuote(s string) string {
	if strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/:._-+@,=~", r))
	}) < 0 {
		return s // network devices do not understand quotes
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func scp(ctx context.Context, c *transport.SSHClient, cmd string, fn func(r *bufio.Reader, w io.Writer) error) error {
	s, err := fileSession(c)
	// With MaxSessions 1, sshd can still be releasing the previous session
	// when it receives the next channel open. Retry only that request, once,
	// before sending any command or file data.
	var refusal *ssh.OpenChannelError
	if errors.As(err, &refusal) && refusal.Reason == ssh.ConnectionFailed {
		if err := wait(ctx, 100*time.Millisecond); err != nil {
			return err
		}
		s, err = fileSession(c)
	}
	if err != nil {
		return err
	}
	defer s.Close()
	in, err1 := s.StdinPipe()
	out, err2 := s.StdoutPipe()
	if err := errors.Join(err1, err2, s.Start(cmd)); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { s.Close() })
	defer stop()
	if err := fn(bufio.NewReader(out), in); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}
	in.Close()
	done := make(chan struct{})
	go func() { s.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second): // some devices never report the end
	}
	return nil
}
