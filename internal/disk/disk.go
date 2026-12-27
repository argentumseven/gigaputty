// Package disk replaces files in one step, so that neither a crash nor a second
// window leaves half of one.
package disk

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Glob applies a slash-separated pattern inside a literal directory. A
// portable folder named "USB [1]" must never match files inside "USB 1".
func Glob(dir, pattern string) ([]string, error) {
	matches, err := fs.Glob(os.DirFS(dir), pattern)
	for i, path := range matches {
		matches[i] = filepath.Join(dir, filepath.FromSlash(path))
	}
	return matches, err
}

// patient repeats what Windows refuses while another program has the file open,
// such as a second window or a virus scanner.
func patient(fn func() error) error {
	end := time.Now().Add(2 * time.Second)
	for {
		err := fn()
		if err == nil || !busy(err) || time.Now().After(end) {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Read is os.ReadFile for files that may be replaced at that moment.
func Read(path string) (data []byte, err error) {
	err = patient(func() (err error) { data, err = os.ReadFile(path); return })
	return data, err
}

// lock keeps the other windows from writing.
func lock(path string) (unlock func(), err error) {
	lock := path + ".lock"
	deadline := time.Now().Add(5 * time.Second)
	for {
		f, err := os.OpenFile(lock, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			f.Close()
			return func() { patient(func() error { return os.Remove(lock) }) }, nil
		}
		// Windows reports a permission error while the file is being deleted.
		if !errors.Is(err, fs.ErrExist) && !errors.Is(err, fs.ErrPermission) {
			return nil, err
		}
		if st, serr := os.Stat(lock); serr == nil && time.Since(st.ModTime()) > 10*time.Second {
			os.Remove(lock) // left behind by a crash
			continue
		}
		if time.Now().After(deadline) {
			return nil, errors.New("configuration is locked by another window")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Write replaces a file, whatever is in it.
func Write(path string, data []byte) error {
	return Update(path, func([]byte) ([]byte, error) { return data, nil })
}

// Update rewrites a file while holding its lock. fn receives nil when the file
// does not exist yet.
func Update(path string, fn func(old []byte) ([]byte, error)) error {
	return replace(path, false, fn)
}

func replace(path string, remove bool, fn func(old []byte) ([]byte, error)) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := Read(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	data, err := fn(old)
	if err != nil {
		return err
	}
	if remove {
		if old == nil {
			return nil
		}
		return patient(func() error { return os.Remove(path) })
	}
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return patient(func() error { return os.Rename(f.Name(), path) })
}

// ReplaceIf applies a reviewed change only if the file is still the one
// reviewed. nil denotes a missing file, including on rollback.
func ReplaceIf(path string, before, after []byte) error {
	return replace(path, after == nil, func(old []byte) ([]byte, error) {
		if (old == nil) != (before == nil) || !bytes.Equal(old, before) {
			return nil, fmt.Errorf("%s changed since preview. Review changes again", filepath.Base(path))
		}
		return after, nil
	})
}

// Convert streams an existing file into an atomic replacement. A false
// result means the file was already in the requested format.
func Convert(path string, convert func(io.Reader, io.Writer) (bool, error)) error {
	unlock, err := lock(path)
	if err != nil {
		return err
	}
	defer unlock()
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(dst.Name())
	defer dst.Close()
	replace, err := convert(src, dst)
	if err != nil || !replace {
		return err
	}
	if err := errors.Join(src.Close(), dst.Sync(), dst.Close()); err != nil {
		return err
	}
	return patient(func() error { return os.Rename(dst.Name(), path) })
}
