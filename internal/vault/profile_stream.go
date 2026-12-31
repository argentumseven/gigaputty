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

// ErrIncompleteLog is only returned after verifying at least one record.
// An authentication failure never qualifies for partial export.
var ErrIncompleteLog = errors.New("the encrypted log ends in a partial record. Choose a new file for logging. Use Export readable copy in Profile security to recover verified data")

const recoveryNotice = "INCOMPLETE ENCRYPTED LOG — only previously verified records follow. The end is missing.\n\n"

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

// Log opens a newly created file or continues the same encrypted log.
func (p *Profile) Log(f *os.File, size int64) (*LogWriter, error) {
	if size == 0 {
		return p.newLog(f.Name(), f)
	}
	// Appending behind an unreadable record would hide all later events.
	// Verify once at open. Never shorten the original, even after a crash.
	r := bufio.NewReader(io.NewSectionReader(f, 0, size))
	key, pos, err := p.logKey(f.Name(), r)
	if err != nil {
		return nil, err
	}
	if err = readFrames(r, io.Discard, key, pos); err != nil {
		key.free()
		return nil, err
	}
	st, err := f.Stat()
	if err != nil || st.Size() != size {
		key.free()
		if err != nil {
			return nil, err
		}
		return nil, errors.New("log changed while opening it. Choose another file")
	}
	return &LogWriter{key: key, pos: size, writer: f}, nil
}

func (p *Profile) readLog(path string, r io.Reader, w io.Writer) error {
	key, pos, err := p.logKey(path, r)
	if err != nil {
		return err
	}
	defer key.free()
	return readFrames(r, w, key, pos)
}

func readFrames(r io.Reader, w io.Writer, key *hidden, pos int64) error {
	start := pos
	short := func(err error) error {
		if err != io.EOF && err != io.ErrUnexpectedEOF {
			return err
		}
		if pos == start {
			return errSealed
		}
		return ErrIncompleteLog
	}
	var length [4]byte
	for {
		if _, err := io.ReadFull(r, length[:]); err == io.EOF {
			return nil
		} else if err != nil {
			return short(err)
		}
		n := binary.BigEndian.Uint32(length[:])
		if n < 40 || n > frameLimit+40 {
			return errSealed
		}
		buf := make([]byte, n)
		if _, err := io.ReadFull(r, buf); err != nil {
			return short(err)
		}
		plain, err := unsealHere(key.bytes(), buf, binary.BigEndian.AppendUint64(nil, uint64(pos)))
		if err != nil {
			return errSealed
		}
		_, err = w.Write(plain)
		clear(plain)
		if err != nil {
			return err
		}
		pos += int64(4 + n)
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
	return p.exportCopy(src, dst, false)
}

// RecoverLog exports a clearly marked, incomplete transcript. Strict read,
// playback, normal export and append all continue to reject the original.
func (p *Profile) RecoverLog(src, dst string) error {
	if !strings.EqualFold(filepath.Ext(dst), ".txt") {
		return errors.New("save the incomplete log as a .txt file")
	}
	return p.exportCopy(src, dst, true)
}

func (p *Profile) exportCopy(src, dst string, partial bool) error {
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
		read := func(w io.Writer) error {
			return p.readLog(src, bufio.NewReader(io.NewSectionReader(f, 0, info.Size())), w)
		}
		// Verify before creating any plaintext on disk. Verify again while
		// writing, on the very same open file and within the original size.
		err = read(io.Discard)
		if !partial {
			if err != nil {
				return err
			}
			write = read
		} else {
			if !errors.Is(err, ErrIncompleteLog) {
				if err != nil {
					return err
				}
				return errors.New("this log is complete. Use Export readable copy")
			}
			write = func(w io.Writer) error {
				if _, err := io.WriteString(w, recoveryNotice); err != nil {
					return err
				}
				err := read(w)
				if errors.Is(err, ErrIncompleteLog) {
					return nil
				}
				if err == nil {
					return errors.New("log changed during recovery")
				}
				return err
			}
		}
	} else {
		if partial {
			return errors.New("choose an incomplete encrypted log")
		}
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
	return newExport(dir, name, write)
}

// ExportText creates a user-requested, readable snapshot outside the profile.
// Use the same directory and exclusive-create rules as log exports.
func (p *Profile) ExportText(path, text string) error {
	parent, name := filepath.Split(path)
	var dir *os.Root
	var err error
	if p == nil {
		dir, err = os.OpenRoot(parent)
	} else {
		if p.ScreenLocked() {
			return ErrLocked
		}
		dir, err = p.exportDir(parent)
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	return newExport(dir, name, func(w io.Writer) error {
		_, err := io.WriteString(w, text)
		return err
	})
}

func newExport(dir *os.Root, name string, write func(io.Writer) error) error {
	out, err := dir.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = errors.Join(write(out), out.Sync(), out.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}
