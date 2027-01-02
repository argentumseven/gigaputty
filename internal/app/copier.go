package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// All paths on this side are relative to the directory selected by the
// operator. Root also checks symlinks and junctions during the operation.
type localSet struct{ root *os.Root }

func (l localSet) lstat(p string) (os.FileInfo, error) { return l.root.Lstat(p) }
func (l localSet) list(p string) ([]os.FileInfo, error) {
	d, err := l.root.Open(p)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	out := make([]os.FileInfo, 0, len(names))
	for _, name := range names {
		i, err := l.lstat(l.join(p, name))
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, nil
}
func (l localSet) mkdir(p string) error { return l.root.MkdirAll(p, 0755) }
func (l localSet) open(p string, at int64) (io.ReadCloser, error) {
	f, err := l.root.Open(p)
	if err != nil {
		return nil, err
	}
	if _, err = f.Seek(at, io.SeekStart); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
func (l localSet) stage(p string, at int64) (io.WriteCloser, error) {
	// Never append to a pre-existing local file. Even an ordinary-looking
	// partial may be a hard link to an unrelated file.
	if at != 0 {
		return nil, errors.New("downloads require a new staging file")
	}
	return l.root.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
}
func (l localSet) rename(a, b string, replace bool) error {
	if replace {
		return l.root.Rename(a, b)
	}
	// Linking atomically fails if another writer won the name.
	if err := l.root.Link(a, b); err != nil {
		return err
	}
	return l.root.Remove(a)
}
func (l localSet) remove(p string) error          { return l.root.Remove(p) }
func (localSet) join(a, b string) string          { return filepath.Join(a, b) }
func (localSet) base(p string) string             { return filepath.Base(p) }
func (l localSet) finish(p string, i os.FileInfo) { l.root.Chtimes(p, i.ModTime(), i.ModTime()) }

const (
	keepBoth  = "rename"
	overwrite = "overwrite"
	skip      = "skip"
)

type copier struct {
	ctx              context.Context
	from, to         fileSet
	policy, identity string
	progress         func(name string, done, size int64)
	copied, skipped  int
}

// Only a single portable component may cross from one namespace to the
// other. In particular, a backslash in an SSH listing is a separator on Windows.
func checkTransferName(n string) error {
	if n == "." || !filepath.IsLocal(n) || strings.ContainsAny(n, "/\\:\x00\r\n") || strings.HasSuffix(n, ".") || strings.HasSuffix(n, " ") {
		return fmt.Errorf("unsafe file name %q", n)
	}
	return nil
}

func (c *copier) selected(src, dir string) error { return c.selectedAs(src, c.from.base(src), dir) }

// selectedAs copies what someone has picked under another name.
func (c *copier) selectedAs(src, n, dir string) error {
	if err := checkTransferName(n); err != nil {
		return err
	}
	i, err := c.from.lstat(src)
	if err != nil {
		return err
	}
	return c.copy(src, c.to.join(dir, n), i)
}

func (c *copier) copy(src, dst string, i os.FileInfo) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	if i.Mode()&os.ModeSymlink != 0 || !i.IsDir() && !i.Mode().IsRegular() {
		c.skipped++
		return nil
	}
	existing, err := c.to.lstat(dst)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if i.IsDir() {
		if existing != nil && !existing.IsDir() {
			return fmt.Errorf("%s is not a directory", dst)
		}
		if err := c.to.mkdir(dst); err != nil {
			return fmt.Errorf("%s: %w", dst, err)
		}
		list, err := c.from.list(src)
		if err != nil {
			return fmt.Errorf("%s: %w", src, err)
		}
		for _, x := range list {
			n := x.Name()
			if err := checkTransferName(n); err != nil {
				return err
			}
			if err := c.copy(c.from.join(src, n), c.to.join(dst, n), x); err != nil {
				return err
			}
		}
		return nil
	}
	if existing != nil {
		switch c.policy {
		case skip:
			c.skipped++
			return nil
		case keepBoth:
			dst, err = c.freeName(dst)
			if err != nil {
				return err
			}
		case overwrite:
			if !existing.Mode().IsRegular() {
				return fmt.Errorf("%s is not a regular file", dst)
			}
		default:
			return errors.New("unknown file conflict policy")
		}
	}
	return c.transfer(src, dst, i, existing)
}

func (c *copier) freeName(dst string) (string, error) {
	ext := filepath.Ext(c.to.base(dst))
	base := strings.TrimSuffix(dst, ext)
	for n := 2; n < 1000; n++ {
		p := fmt.Sprintf("%s (%d)%s", base, n, ext)
		if _, err := c.to.lstat(p); errors.Is(err, os.ErrNotExist) {
			return p, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no unused numbered name for %s", dst)
}

func (c *copier) partial(src, dst string, i os.FileInfo) string {
	key := sha256.Sum256([]byte(fmt.Sprintf("%q/%q/%q/%d/%d", c.identity, src, dst, i.Size(), i.ModTime().UnixNano())))
	return c.stagingName(dst, fmt.Sprintf("%x", key[:16]))
}

// Keep temporary components short even for a maximum-length filename.
func (c *copier) stagingName(dst, id string) string {
	return strings.TrimSuffix(dst, c.to.base(dst)) + "gp-" + id + ".gppart"
}

func (c *copier) reader(r io.Reader) io.Reader {
	return readerFunc(func(b []byte) (int, error) {
		if err := c.ctx.Err(); err != nil {
			return 0, err
		}
		return r.Read(b)
	})
}

// Verify bytes on disk, including previously transferred data. Never trust
// timestamps as evidence that two files have the same contents.
func (c *copier) verify(p, name string, n int64, want []byte) error {
	i, err := c.to.lstat(p)
	if err != nil {
		return err
	}
	if !i.Mode().IsRegular() || i.Size() != n {
		return fmt.Errorf("%s: unexpected transfer size or type", p)
	}
	r, err := c.to.open(p, 0)
	if err != nil {
		return err
	}
	h := sha256.New()
	var read int64
	label := "Verifying " + name
	c.progress(label, 0, n)
	got, err := io.CopyN(h, c.reader(readerFunc(func(b []byte) (int, error) {
		k, e := r.Read(b)
		read += int64(k)
		c.progress(label, read, n)
		return k, e
	})), n)
	if err == nil {
		var extra [1]byte
		if m, e := io.ReadFull(c.reader(r), extra[:]); m != 0 || e != io.EOF {
			err = errors.New("staged file exceeds the expected size or could not be read completely")
		}
	}
	if err = errors.Join(err, r.Close()); err != nil {
		return err
	}
	if got != n || !bytes.Equal(h.Sum(nil), want) {
		return fmt.Errorf("%s: transfer content verification failed", p)
	}
	return nil
}

func (c *copier) transfer(src, dst string, i, existing os.FileInfo) error {
	part := c.partial(src, dst, i)
	_, download := c.to.(localSet)
	r, err := c.from.open(src, 0)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	h := sha256.New()
	var at int64
	if download {
		// Without a trusted remote prefix digest a download would have to
		// fetch the entire prefix again anyway. Restart in a private file.
		part = c.stagingName(dst, rand.Text())
	} else if old, e := c.to.lstat(part); e == nil {
		// Uploads may continue only after comparing the remote partial
		// with this exact local source. Leave unrecognized files alone.
		if old.Mode().IsRegular() && old.Size() > 0 && old.Size() <= i.Size() {
			at = old.Size()
			if _, err = io.CopyN(h, c.reader(r), at); err != nil {
				r.Close()
				return err
			}
		}
		if at == 0 || c.verify(part, c.from.base(src), at, h.Sum(nil)) != nil {
			r.Close()
			if err := c.ctx.Err(); err != nil {
				return err
			}
			r, err = c.from.open(src, 0)
			if err != nil {
				return err
			}
			h.Reset()
			part, at = c.stagingName(dst, rand.Text()), 0
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		r.Close()
		return e
	}
	if err = c.ctx.Err(); err != nil {
		r.Close()
		return err
	}
	w, err := c.to.stage(part, at)
	if err != nil {
		r.Close()
		return fmt.Errorf("%s: %w", dst, err)
	}
	remote, sftpUpload := c.to.(remoteSet)
	preserve := sftpUpload && c.policy == overwrite && existing != nil
	if preserve {
		// Do not expose bytes under the local file's broader permissions.
		if err := privateUpload(w); err != nil {
			w.Close()
			r.Close()
			if at == 0 {
				c.to.remove(part)
			}
			return fmt.Errorf("cannot secure the temporary file for %s: %w", dst, err)
		}
	}
	if download {
		// Only remove a file that this operation successfully created.
		defer c.to.remove(part)
	}
	name := c.from.base(src)
	c.progress(name, at, i.Size())
	done := at
	_, err = io.Copy(io.MultiWriter(w, h), readerFunc(func(b []byte) (int, error) {
		if err := c.ctx.Err(); err != nil {
			return 0, err
		}
		n, err := r.Read(b)
		if int64(n) > i.Size()-done {
			return 0, errors.New("source exceeded the reported file size")
		}
		done += int64(n)
		c.progress(name, done, i.Size())
		return n, err
	}))
	if err = errors.Join(err, w.Close(), r.Close()); err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	now, err := c.from.lstat(src)
	if err != nil {
		return err
	}
	if !now.Mode().IsRegular() || now.Size() != i.Size() || !now.ModTime().Equal(i.ModTime()) || done != i.Size() {
		return fmt.Errorf("%s changed during transfer or returned an incomplete file", src)
	}
	if err = c.verify(part, name, done, h.Sum(nil)); err != nil {
		return err
	}
	if err = c.ctx.Err(); err != nil {
		return err
	}
	if preserve {
		// No partially updated permissions may reach the destination.
		if err := remote.preserve(part, dst, existing, i.ModTime()); err != nil {
			return errors.Join(fmt.Errorf("cannot safely replace %s: %w", dst, err), remote.remove(part))
		}
	} else {
		c.to.finish(part, i)
	}
	if err := c.to.rename(part, dst, c.policy == overwrite && existing != nil); err != nil {
		return fmt.Errorf("%s: %w", dst, err)
	}
	c.copied++
	return nil
}
