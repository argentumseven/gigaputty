package app

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pkg/sftp"

	"github.com/argentumseven/gigaputty/internal/transport"
)

// WriteRemote is for callers editing the current connection.
func (a *App) WriteRemote(tab, p, old, text string) error {
	return a.WriteRemoteAt(tab, 0, p, old, text)
}

// WriteRemoteAt binds the edit, including any confirmation, to one connection.
func (a *App) WriteRemoteAt(tab string, generation int, p, old, text string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if len(text) > maxEdit || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return errors.New("save a UTF-8 text file no larger than 2 MiB")
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	t.mu.Lock()
	life, gen := t.life, t.gen
	t.mu.Unlock()
	if life == nil || generation != 0 && generation != gen {
		return errNotConnected
	}
	current := func() error {
		if err := a.requireOpen(); err != nil {
			return err
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.closed || t.state != "open" || t.life != life || life.Err() != nil {
			return errNotConnected
		}
		return nil
	}
	if err := current(); err != nil {
		return err
	}
	f, err := a.remote(tab)
	if err != nil {
		return err
	}
	if err := current(); err != nil {
		return err
	}
	before, err := checkEdit(f, p, old)
	if err != nil {
		return err
	}
	if old == text {
		return nil
	}
	if before.Mode().Perm()&0222 == 0 {
		return errors.New("the remote file is read-only")
	}
	reason := "This server does not offer atomic replacement over this connection."
	if r, ok := f.(remoteSet); ok {
		if _, ok := r.c.HasExtension("posix-rename@openssh.com"); ok {
			_, sync := r.c.HasExtension("fsync@openssh.com")
			err = stageEdit(r, p, old, text, before, sync, current)
			// Only a confirmed inability to restrict an empty temporary file
			// permits offering in-place editing. Never retry a failed write.
			if err != errEditPrivacy {
				return err
			}
			reason = err.Error()
		}
	}
	if err := a.confirmDirectEdit(life, tab, p, reason); err != nil {
		return err
	}
	r, sftpEdit := f.(remoteSet)
	var now os.FileInfo
	if sftpEdit {
		now, err = f.lstat(p) // check content through the write handle below
	} else {
		now, err = checkEdit(f, p, old)
	}
	if err != nil {
		return err
	}
	if !sameEditFile(before, now) {
		return errEditChanged
	}
	if err := current(); err != nil {
		return err
	}
	if sftpEdit {
		err = r.writeInPlace(p, old, text, before, current)
		if errors.Is(err, errEditChanged) || errors.Is(err, errNotConnected) {
			return err
		}
	} else {
		var w io.WriteCloser
		w, err = f.create(p, 0)
		if err == nil {
			err = errors.Join(writeText(w, text), w.Close())
		}
	}
	if err == nil {
		now, err = checkEdit(f, p, text)
		if err == nil && !sameEditAccess(before, now) {
			err = errors.New("file ownership or permissions changed")
		}
	}
	if err != nil {
		return fmt.Errorf("the remote file may be damaged. Keep this editor open and check the server before retrying: %w", err)
	}
	return nil
}

var errEditChanged = errors.New("the remote file or its permissions changed. Reload it before saving")

func sameEditAccess(a, b os.FileInfo) bool {
	x, xok := a.Sys().(*sftp.FileStat)
	y, yok := b.Sys().(*sftp.FileStat)
	return a.Mode() == b.Mode() && xok == yok && (!xok ||
		x.UID == y.UID && x.GID == y.GID && slices.Equal(x.Extended, y.Extended))
}

func sameEditFile(a, b os.FileInfo) bool {
	return sameEditAccess(a, b) && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime())
}

// Even after confirmation, never create a missing SFTP file or truncate by
// name. Verify and modify the same open handle. FTP doesn't offer this.
func (r remoteSet) writeInPlace(p, old, text string, before os.FileInfo, current func() error) (err error) {
	h, err := r.c.OpenFile(p, os.O_RDWR)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, h.Close()) }()
	st, err := h.Stat()
	if err != nil {
		return err
	}
	if !sameEditFile(before, st) {
		return errEditChanged
	}
	data, err := io.ReadAll(io.LimitReader(h, maxEdit+1))
	if err != nil {
		return err
	}
	if string(data) != old {
		return errEditChanged
	}
	if _, err := h.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := current(); err != nil {
		return err
	}
	if err := h.Truncate(0); err != nil {
		return err
	}
	return writeText(h, text)
}

// A server-side limitation is never consent to truncate a remote file.
func (a *App) confirmDirectEdit(life context.Context, tab, p, reason string) error {
	if a.security.Strict() {
		return errors.New(reason + " STIG mode requires a verified, atomic save. The original is unchanged.")
	}
	var ok bool
	q := map[string]any{"title": "Save in place?", "text": reason + " Saving in place can empty or damage the original if the connection drops or storage fills up. No backup will be made. Make a separate copy first.", "code": p, "ok": "Save in place", "danger": true}
	if err := a.ask(life, tab, "confirm", q, &ok); err != nil {
		return err
	}
	if !ok {
		return transport.ErrCanceled
	}

	return nil
}

func checkEdit(f fileSet, p, want string) (os.FileInfo, error) {
	st, err := f.lstat(p)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) != 0 {
		return nil, errors.New("only regular files without special permissions can be edited")
	}
	got, err := readRemoteText(f, p)
	if err != nil {
		return nil, err
	}
	if got != want {
		return nil, errors.New("the file changed on the server. Reload it before saving")
	}
	return st, nil
}

func writeText(w io.Writer, text string) error {
	n, err := io.WriteString(w, text)
	if err == nil && n != len(text) {
		return io.ErrShortWrite
	}
	return err
}

type editFS interface {
	fileSet
	mkdirEdit(string) error
	chmod(string, os.FileMode) error
	removeDir(string) error
}

// The transfer API uses MkdirAll. An edit must own the new directory.
func (r remoteSet) mkdirEdit(p string) error { return r.c.Mkdir(p) }

type editFile interface {
	io.WriteCloser
	Chmod(os.FileMode) error
	Chown(int, int) error
	Stat() (os.FileInfo, error)
	Sync() error
}

var errEditPrivacy = errors.New("The server did not enforce private temporary file permissions.")

// stageEdit writes only the replacement. There is no copy of the old file,
// no reopen for writing by name and no destructive rollback on disconnect.
func stageEdit(f editFS, p, old, text string, before os.FileInfo, sync bool, current func() error) (err error) {
	owner, ok := before.Sys().(*sftp.FileStat)
	if !ok || len(owner.Extended) > 0 {
		return errors.New("cannot preserve the original owner or extended attributes")
	}
	dir, _ := path.Split(p)
	// Even an empty file may start out world-readable on SFTP v3.
	// Restrict a fresh enclosing directory before creating the file so
	// other users cannot open a handle during that window.
	work := dir + ".gp-" + rand.Text()
	if err := f.mkdirEdit(work); err != nil {
		return fmt.Errorf("cannot create a private staging folder. The original is unchanged: %w", err)
	}
	defer func() {
		if e := f.removeDir(work); e != nil && !errors.Is(e, os.ErrNotExist) {
			if err == nil {
				err = fmt.Errorf("file saved, but the temporary folder %s could not be removed: %w", work, e)
			} else {
				err = errors.Join(err, fmt.Errorf("could not remove temporary folder %s: %w", work, e))
			}
		}
	}()
	modeErr := f.chmod(work, 0700)
	folder, err := f.lstat(work)
	if err != nil {
		return err
	}
	if !folder.IsDir() {
		return errors.New("invalid temporary directory")
	}
	if folder.Mode().Perm() != 0700 {
		return errEditPrivacy
	}
	if modeErr != nil {
		return modeErr
	}
	tmp := work + "/edit"
	w, err := f.stage(tmp, 0)
	if err != nil {
		return fmt.Errorf("could not create a private temporary file. The original is unchanged: %w", err)
	}
	published := false
	defer func() {
		if w != nil {
			if e := w.Close(); e != nil {
				err = errors.Join(err, e)
			}
		}
		if !published {
			if e := f.remove(tmp); e != nil && !errors.Is(e, os.ErrNotExist) {
				err = errors.Join(err, fmt.Errorf("check the remote temporary file %s. It may contain edited text and cleanup failed: %w", tmp, e))
			}
		}
	}()
	h, ok := w.(editFile)
	if !ok {
		return errors.New("cannot secure the remote temporary file")
	}
	if err := privateUpload(h); err != nil {
		return err
	}
	if err := writeText(h, text); err != nil {
		return err
	}
	if sync {
		if err := h.Sync(); err != nil {
			return err
		}
	}
	st, err := h.Stat()
	if err != nil {
		return err
	}
	user, ok := st.Sys().(*sftp.FileStat)
	if !ok {
		return errors.New("cannot verify temporary file ownership")
	}
	if user.UID != owner.UID || user.GID != owner.GID {
		if err := h.Chown(int(owner.UID), int(owner.GID)); err != nil {
			return err
		}
	}
	if err := h.Chmod(before.Mode().Perm()); err != nil {
		return err
	}
	err = w.Close()
	w = nil
	if err != nil {
		return err
	}
	staged, err := checkEdit(f, tmp, text)
	if err != nil {
		return fmt.Errorf("could not verify the edited text: %w", err)
	}
	if !sameEditAccess(before, staged) {
		return errors.New("the server did not preserve file ownership or permissions")
	}
	now, err := checkEdit(f, p, old)
	if err != nil {
		return err
	}
	if !sameEditFile(before, now) {
		return errEditChanged
	}
	if err := current(); err != nil {
		return err
	}
	if err := f.rename(tmp, p, true); err != nil {
		return fmt.Errorf("could not confirm replacement. Check the remote file before retrying: %w", err)
	}
	published = true
	return nil
}
