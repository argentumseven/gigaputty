package vault

// Terminal logs can grow while a session runs. Seal one random log key with
// hybrid HPKE. Each buffered flush is an authenticated XChaCha20-Poly1305
// record bound to its file offset. No temporary plaintext file is required.
import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const streamMagic = "GigaPuTTY sealed log 1\n"
const frameLimit = 64 << 10

type LogWriter struct {
	key    *hidden
	pos    int64
	writer io.Writer
}

func (l *LogWriter) Size() int64 { return l.pos }

func (l *LogWriter) Close() {
	if l != nil {
		l.key.free()
	}
}

func (l *LogWriter) Write(b []byte) (int, error) {
	total := 0
	for len(b) > 0 {
		part := b[:min(len(b), frameLimit)]
		record, err := sealHere(l.key.bytes(), part, binary.BigEndian.AppendUint64(nil, uint64(l.pos)))
		if err != nil {
			return total, err
		}
		buf := binary.BigEndian.AppendUint32(nil, uint32(len(record)))
		if _, err := l.writer.Write(append(buf, record...)); err != nil {
			return total, err
		}
		l.pos += int64(4 + len(record))
		total += len(part)
		b = b[len(part):]
	}
	return total, nil
}

func (p *Profile) newLog(path string, w io.Writer) (*LogWriter, error) {
	key := random()
	defer clear(key)
	capsule, err := p.encrypt("log key\n"+p.label(path), key)
	if err != nil {
		return nil, err
	}
	header := binary.BigEndian.AppendUint32([]byte(streamMagic), uint32(len(capsule)))
	n, err := w.Write(append(header, capsule...))
	if err != nil {
		return nil, err
	}
	return &LogWriter{key: hide(key), pos: int64(n), writer: w}, nil
}

func (p *Profile) logKey(path string, r io.Reader) (*hidden, int64, error) {
	header := make([]byte, len(streamMagic)+4)
	if _, err := io.ReadFull(r, header); err != nil || !bytes.HasPrefix(header, []byte(streamMagic)) {
		return nil, 0, errors.New("cannot append to an unencrypted or damaged log. Choose a new file")
	}
	n := binary.BigEndian.Uint32(header[len(streamMagic):])
	if n > 8192 {
		return nil, 0, errSealed
	}
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, 0, errSealed
	}
	key, err := p.decrypt("log key\n"+p.label(path), buf)
	if err != nil || len(key) != 32 {
		clear(key)
		return nil, 0, errSealed
	}
	return hide(key), int64(len(buf) + len(header)), nil
}

// Log opens a newly created file or continues the same encrypted log. What a
// crash left of a last record is cut off first, or nothing behind it could be
// read.
func (p *Profile) Log(f *os.File, size int64) (*LogWriter, error) {
	if size == 0 {
		return p.newLog(f.Name(), f)
	}
	end, whole, err := p.scanLog(f.Name(), bufio.NewReader(io.NewSectionReader(f, 0, size)), io.Discard)
	if err != nil {
		return nil, err
	}
	key, _, err := p.logKey(f.Name(), io.NewSectionReader(f, 0, size))
	if err != nil {
		return nil, err
	}
	l := &LogWriter{key: key, pos: end, writer: f}
	if !whole {
		// By its name, since Windows does not shorten a file that is open to append.
		if err = os.Truncate(f.Name(), end); err == nil {
			_, err = io.WriteString(l, cutNote)
		}
		if err != nil {
			l.Close()
			return nil, err
		}
	}
	return l, nil
}

// cutNote stands where the end of a log is missing.
const cutNote = "\n--- The last part of this log is incomplete ---\n"

// readLog writes the text of a log. A crash can cut the last record short.
// What is before it is still good.
func (p *Profile) readLog(path string, r io.Reader, w io.Writer) error {
	_, whole, err := p.scanLog(path, r, w)
	if err == nil && !whole {
		_, err = io.WriteString(w, cutNote)
	}
	return err
}

// scanLog returns where the last good record ends, and whether that is the end
// of the file. Damage with more records behind it is an error.
func (p *Profile) scanLog(path string, r io.Reader, w io.Writer) (end int64, whole bool, err error) {
	key, end, err := p.logKey(path, r)
	if err != nil {
		return 0, false, err
	}
	defer key.free()
	short := func(err error) bool { return err == io.EOF || err == io.ErrUnexpectedEOF }
	var length [4]byte
	for {
		if _, err = io.ReadFull(r, length[:]); err == io.EOF {
			return end, true, nil
		} else if short(err) {
			return end, false, nil
		} else if err != nil {
			return end, false, err
		}
		n := binary.BigEndian.Uint32(length[:])
		if n < 40 || n > frameLimit+40 {
			if n == 0 && onlyZeros(r) {
				return end, false, nil
			}
			return end, false, errSealed
		}
		buf := make([]byte, n)
		if _, err = io.ReadFull(r, buf); short(err) {
			return end, false, nil
		} else if err != nil {
			return end, false, err
		}
		plain, err := unsealHere(key.bytes(), buf, binary.BigEndian.AppendUint64(nil, uint64(end)))
		if err != nil {
			if onlyZeros(r) {
				return end, false, nil
			}
			return end, false, errSealed
		}
		_, err = w.Write(plain)
		clear(plain)
		if err != nil {
			return end, false, err
		}
		end += int64(4 + n)
	}
}

// onlyZeros tells whether nothing else follows. After a power cut a file can
// have its new size, but not yet what was written.
func onlyZeros(r io.Reader) bool {
	buf := make([]byte, 4096)
	for {
		n, err := r.Read(buf)
		if len(bytes.Trim(buf[:n], "\x00")) > 0 {
			return false
		}
		if err != nil {
			return err == io.EOF
		}
	}
}

// ReadSelected also accepts an ordinary file explicitly selected by the user.
// Configuration readers never use this fallback.
func (p *Profile) ReadSelected(path string) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(raw, []byte(streamMagic)) {
		if p == nil {
			return nil, ErrLocked
		}
		var out bytes.Buffer
		if err = p.readLog(path, bytes.NewReader(raw), &out); err != nil {
			return nil, err
		}
		return out.Bytes(), nil
	}
	if bytes.HasPrefix(raw, []byte(docMagic)) {
		if p == nil {
			return nil, ErrLocked
		}
		return p.decrypt(p.label(path), raw)
	}
	return raw, nil
}

// Compare directory identities, since Windows short names and links in a
// profile's parent can give the same directory several different paths.
func (p *Profile) exportDir(parent string) (*os.Root, error) {
	profile, err := os.Stat(p.dir)
	if err != nil {
		return nil, err
	}
	if parent == "" {
		parent = "."
	}
	dir, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return nil, err
	}
	dir, err = filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	for d := dir; ; {
		st, err := os.Stat(d)
		if err != nil {
			return nil, err
		}
		if os.SameFile(profile, st) {
			return nil, errors.New("choose a location outside the protected profile")
		}
		up := filepath.Dir(d)
		if up == d {
			break
		}
		d = up
	}
	return os.OpenRoot(dir)
}

// ExportCopy only creates new files outside the profile. The native UI must
// first confirm that the user wants a readable copy. Stream large recordings.
func (p *Profile) ExportCopy(src, dst string) error {
	if p == nil {
		return ErrLocked
	}
	parent, name := filepath.Split(dst)
	dir, err := p.exportDir(parent)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("choose a regular file")
	}
	label := p.label(src)
	// Never turn this action into an export of internal trust or key files.
	if !strings.HasPrefix(label, "logs/") && !strings.HasPrefix(label, "configurations/") && !strings.HasPrefix(label, "scripts/") && !strings.HasPrefix(label, "external/") {
		return errors.New("choose an encrypted log, configuration or script")
	}
	header := make([]byte, len(streamMagic))
	if _, err = io.ReadFull(f, header); err != nil {
		return errSealed
	}
	srcReader := io.NewSectionReader(f, 0, info.Size())
	var write func(io.Writer) error
	if string(header) == streamMagic {
		write = func(w io.Writer) error { return p.readLog(src, srcReader, w) }
	} else {
		if info.Size() > (256<<20)+8192 {
			return errors.New("file is too large")
		}
		data, err := io.ReadAll(srcReader)
		if err != nil {
			return err
		}
		plain, err := p.decrypt(label, data)
		if err != nil {
			return err
		}
		defer clear(plain)
		write = func(w io.Writer) error { _, err := w.Write(plain); return err }
	}
	out, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = errors.Join(write(out), out.Sync(), out.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}
