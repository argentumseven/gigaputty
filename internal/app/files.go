package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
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
	create(p string, at int64) (io.WriteCloser, error)
	stat(p string) (os.FileInfo, error)
	fileSet
	home() (string, error)
	abs(p string) (string, error)
	removeDir(p string) error
	chmod(p string, m os.FileMode) error
	// fork returns a file system for one long transfer, so that browsing
	// keeps working. release ends it.
	fork(ctx context.Context) (fs remoteFS, release func(), err error)
}

// remote returns the files of a tab. SFTP is opened on first use.
// The first request owns channel setup. Concurrent requests for the same
// connection await its result without tying up other sessions.
type openingSFTP struct {
	ready  chan struct{}
	client *sftp.Client
	err    error
}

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
	pending := a.sftps[c]
	if pending != nil {
		a.mu.Unlock()
		select {
		case <-pending.ready:
		case <-a.ctx.Done():
			return nil, a.ctx.Err()
		}
	} else {
		pending = &openingSFTP{ready: make(chan struct{})}
		a.sftps[c] = pending
		a.mu.Unlock()
		pending.client, pending.err = openSFTP(c)
		close(pending.ready)
		release := func() {
			a.mu.Lock()
			delete(a.sftps, c)
			a.mu.Unlock()
		}
		if pending.err != nil {
			release()
		} else {
			go func() {
				c.Wait()
				pending.client.Close()
				release()
			}()
		}
	}
	if pending.err != nil {
		return nil, pending.err
	}
	return remoteSet{pending.client}, nil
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
	return f.rename(from, to, false)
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
	return replaceText(f, p, old, text)
}

func replaceText(f remoteFS, p, old, text string) error {
	bak, err := backUp(f, p, old)
	if err != nil {
		return fmt.Errorf("nothing was changed, there is no room for a copy of the file: %w", err)
	}
	// Written in place to keep owner, permissions and links.
	w, err := f.create(p, 0)
	if err != nil { // nothing happened to the file
		if bak != "" {
			f.remove(bak)
		}
		return err
	}
	_, err = w.Write([]byte(text))
	if err = errors.Join(err, w.Close()); err != nil {
		if e := overwriteRemote(f, p, old); e == nil {
			err = fmt.Errorf("not saved, the file is as it was: %w", err)
		} else if bak != "" {
			return fmt.Errorf("not saved, and the file may be damaged. What was in it is in %s: %w", bak, err)
		} else {
			return fmt.Errorf("not saved, and the file may be damaged. Keep this window open and try again: %w", err)
		}
	}
	if bak != "" {
		f.remove(bak)
	}
	return err
}

func overwriteRemote(f remoteFS, p, text string) error {
	w, err := f.create(p, 0)
	if err != nil {
		return err
	}
	_, err = w.Write([]byte(text))
	return errors.Join(err, w.Close())
}

// backUp keeps what is in a file beside it while it is written. The copy has
// no name if the folder takes no new files, or if the copy could not be kept
// from others.
func backUp(f remoteFS, p, text string) (string, error) {
	bak := strings.TrimSuffix(p, f.base(p)) + "gp-" + rand.Text() + ".bak"
	if _, ok := f.(*ftpSet); ok {
		return "", nil // knows no permissions
	}
	w, err := f.stage(bak, 0)
	if err != nil {
		return "", nil
	}
	w.Close()
	err = f.chmod(bak, 0600)
	// Some servers accept that and do nothing.
	if st, e := f.lstat(bak); err != nil || e != nil || st.Mode().Perm()&0077 != 0 {
		f.remove(bak)
		return "", nil
	}
	if err := overwriteRemote(f, bak, text); err != nil {
		f.remove(bak)
		return "", err
	}
	return bak, nil
}

// fileSet hides whether files are here or on the server.
type fileSet interface {
	lstat(p string) (os.FileInfo, error)
	stage(p string, at int64) (io.WriteCloser, error)
	list(p string) ([]os.FileInfo, error)
	mkdir(p string) error
	open(p string, at int64) (io.ReadCloser, error)
	rename(from, to string, replace bool) error
	remove(p string) error
	join(a, b string) string
	base(p string) string
	finish(p string, i os.FileInfo)
}

type remoteSet struct{ c *sftp.Client }

func (r remoteSet) stat(p string) (os.FileInfo, error)   { return r.c.Stat(p) }
func (r remoteSet) list(p string) ([]os.FileInfo, error) { return r.c.ReadDir(p) }
func (r remoteSet) mkdir(p string) error                 { return r.c.MkdirAll(p) }
func (r remoteSet) open(p string, at int64) (io.ReadCloser, error) {
	f, err := r.c.Open(p)
	if err == nil && at > 0 {
		if _, err = f.Seek(at, io.SeekStart); err != nil {
			f.Close()
			return nil, err
		}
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
		if _, err = f.Seek(at, io.SeekStart); err != nil {
			f.Close()
			return nil, err
		}
	}
	return f, err
}
func (r remoteSet) stage(p string, at int64) (io.WriteCloser, error) {
	if at == 0 {
		return r.c.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	}
	return r.create(p, at)
}
func (r remoteSet) rename(a, b string, replace bool) error {
	if _, ok := r.c.HasExtension("posix-rename@openssh.com"); replace && ok {
		return r.c.PosixRename(a, b)
	}
	if !replace {
		if _, err := r.lstat(b); err == nil {
			return os.ErrExist
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// Ordinary SFTP rename must refuse an existing destination. A server
	// without atomic replacement can still accept a new name.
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

func privateUpload(w io.WriteCloser) error {
	f, ok := w.(*sftp.File)
	if !ok {
		return errors.New("cannot inspect temporary file permissions")
	}
	if err := f.Chmod(0600); err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
		return errors.New("server did not restrict file access")
	}
	return nil
}

// Keep ownership and the existing mode when publishing a replacement. SFTP
// servers can acknowledge unsupported metadata changes, so read them back.
func (r remoteSet) preserve(part, dst string, old os.FileInfo, when time.Time) error {
	prev, ok := old.Sys().(*sftp.FileStat)
	if !ok || old.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return errors.New("cannot preserve special file attributes")
	}
	matches := func(i os.FileInfo) bool {
		v, ok := i.Sys().(*sftp.FileStat)
		return ok && v.UID == prev.UID && v.GID == prev.GID && i.Mode() == old.Mode()
	}
	now, err := r.lstat(dst)
	if err != nil {
		return err
	}
	if !matches(now) || now.Size() != old.Size() || !now.ModTime().Equal(old.ModTime()) {
		return errors.New("destination changed during transfer")
	}
	temp, err := r.lstat(part)
	if err != nil {
		return err
	}
	owner, ok := temp.Sys().(*sftp.FileStat)
	if !ok || !temp.Mode().IsRegular() {
		return errors.New("cannot verify temporary file")
	}
	r.c.Chtimes(part, when, when)
	if owner.UID != prev.UID || owner.GID != prev.GID {
		if err := r.c.Chown(part, int(prev.UID), int(prev.GID)); err != nil {
			return err
		}
	}
	if err := r.c.Chmod(part, old.Mode().Perm()); err != nil {
		return err
	}
	temp, err = r.lstat(part)
	if err != nil {
		return err
	}
	if !matches(temp) {
		return errors.New("server did not preserve permissions or ownership")
	}
	return nil
}

func (r remoteSet) home() (string, error)               { return r.c.RealPath(".") }
func (r remoteSet) abs(p string) (string, error)        { return r.c.RealPath(p) }
func (r remoteSet) lstat(p string) (os.FileInfo, error) { return r.c.Lstat(p) }
func (r remoteSet) removeDir(p string) error            { return r.c.RemoveDirectory(p) }
func (r remoteSet) chmod(p string, m os.FileMode) error { return r.c.Chmod(p, m) }
func (r remoteSet) fork(context.Context) (remoteFS, func(), error) {
	return r, func() {}, nil // SFTP runs requests side by side
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func (a *App) copyFiles(tab string, up bool, paths []string, dir, policy string, generation int) (*job, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	gen, life := t.gen, t.life
	peer := fmt.Sprintf("%q/%q/%q/%q", t.session.Protocol, endpoint(t.session), t.session.Username, t.connInfo.HostKeySHA256)
	t.mu.Unlock()
	if generation != 0 && generation != gen {
		return nil, errNotConnected
	}
	policy = or(policy, keepBoth)
	if policy != keepBoth && policy != skip && policy != overwrite {
		return nil, errors.New("choose rename, skip or overwrite for existing files")
	}
	base, title := path.Base, "Download"
	if up {
		base, title = filepath.Base, "Upload"
	}
	for _, p := range paths {
		if err := checkTransferName(base(p)); err != nil {
			return nil, err
		}
	}
	f, err := a.remote(tab)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	changed := t.closed || t.gen != gen
	t.mu.Unlock()
	if changed {
		return nil, errNotConnected
	}
	c := &copier{policy: policy}
	if len(paths) == 1 {
		title += " " + base(paths[0])
	} else {
		title += fmt.Sprintf(" %d items", len(paths))
	}
	return a.start(bindAttempt(a.ctx, t, life), t.ID, "transfer", title, func(ctx context.Context, j *job) error {
		fs, release, err := f.fork(ctx)
		if err != nil {
			return err
		}
		defer release()
		c.ctx = ctx
		c.progress = func(name string, done, size int64) { a.progress(j, name, done, size) }
		if up {
			c.to = fs
		} else {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return err
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				return err
			}
			defer root.Close()
			c.from, c.to = fs, localSet{root}
		}
		for _, p := range paths {
			c.identity = peer
			if up {
				full, err := filepath.Abs(p)
				if err != nil {
					return err
				}
				root, err := os.OpenRoot(filepath.Dir(full))
				if err != nil {
					return err
				}
				c.from = localSet{root}
				c.identity += "/" + filepath.Dir(full)
				err = c.selected(filepath.Base(full), dir)
				root.Close()
				if err != nil {
					return err
				}
			} else if err := c.selected(p, "."); err != nil {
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
					msg, _ := scpLine(r)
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
				l, err := scpLine(r)
				if errors.Is(err, bufio.ErrBufferFull) {
					return errors.New("unexpected reply, the line is too long")
				}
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
					msg, _ := scpLine(r)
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

// scpLine reads a line of the other side, but no more than the buffer holds.
func scpLine(r *bufio.Reader) (string, error) {
	b, err := r.ReadSlice('\n')
	return string(b), err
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
