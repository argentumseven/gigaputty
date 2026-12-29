package history

import (
	"bytes"
	"crypto/hpke"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// Saved keeps the commands of sessions between connections, for users who have
// asked for that. There is one file for each session.
//
// A file has one sealed part in each line. Writing needs only the public key, so
// commands can be saved while the vault, which has the private one, is locked.
// The parts are sealed as in RFC 9180 (HPKE), with a key exchange that joins
// ML-KEM-1024, which withstands quantum computers, and the curve P-384. Both
// would have to be broken. What is inside is encrypted with AES-256-GCM.
//
// Who can write to the folder can delete parts, or put back older ones, but
// cannot read them, change them, or move them to another session.
type Saved struct{ Dir string }

var (
	kem  = hpke.MLKEM1024P384()
	kdf  = hpke.HKDFSHA384()
	aead = hpke.AES256GCM()
)

const (
	biggest  = 4 << 20 // of a file. The oldest parts go first.
	manyPart = 40      // more are put together when the private key is there
	padding  = 1 << 10 // so that the size does not tell what is inside
)

// Key opens what was saved.
type Key struct{ private hpke.PrivateKey }

// NewKey makes a key.
func NewKey() (*Key, error) {
	p, err := kem.GenerateKey()
	return &Key{p}, err
}

// ParseKey reads what String has returned.
func ParseKey(text string) (*Key, error) {
	b, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		return nil, err
	}
	defer clear(b)
	p, err := kem.NewPrivateKey(b)
	return &Key{p}, err
}

// String is the private key, for the vault.
func (k *Key) String() string {
	b, err := k.private.Bytes()
	if err != nil {
		return ""
	}
	defer clear(b)
	return base64.StdEncoding.EncodeToString(b)
}

// Public is the part that can only seal.
func (k *Key) Public() hpke.PublicKey { return k.private.PublicKey() }

// Visit is what one tab has saved.
type Visit struct {
	Tab  string  `json:"tab"`
	List []Typed `json:"list"`
}

func label(session string) []byte { return []byte("gigaputty command history 1\n" + session) }

func seal(to hpke.PublicKey, session string, visits []Visit) (string, error) {
	plain, err := json.Marshal(visits)
	if err != nil {
		return "", err
	}
	defer clear(plain)
	padded := slices.Concat(plain, bytes.Repeat([]byte{' '}, padding-len(plain)%padding))
	defer clear(padded)
	data, err := hpke.Seal(to, kdf, aead, label(session), padded)
	return base64.StdEncoding.EncodeToString(data), err
}

func (k *Key) open(line, session string) (visits []Visit, err error) {
	data, err := base64.StdEncoding.DecodeString(line)
	if err != nil {
		return nil, err
	}
	plain, err := hpke.Open(k.private, kdf, aead, label(session), data)
	if err != nil {
		return nil, err
	}
	defer clear(plain)
	return visits, json.Unmarshal(plain, &visits)
}

var sessionID = regexp.MustCompile(`^[\w-]{1,64}$`)

func (s Saved) path(session string) (string, error) {
	if !sessionID.MatchString(session) {
		return "", errors.New("this session has no name for a file")
	}
	return filepath.Join(s.Dir, session+".sealed"), nil
}

// A portable copy or an earlier visit has no link into a live terminal.
// Apply the same display policy on read, including pre-filter history files.
func forStorage(list []Typed) []Typed {
	for i, e := range list {
		e.at, e.stamp, e.After, e.RowsBack, e.Origin = 0, 0, 0, 0, 0
		list[i] = protected(e)
	}
	return list
}

// Add saves commands of a session. key puts many small parts together, and can
// be nil.
func (s Saved) Add(to hpke.PublicKey, key *Key, session string, run Visit) error {
	path, err := s.path(session)
	if err != nil {
		return err
	}
	run.List = forStorage(slices.Clone(run.List))
	part, err := seal(to, session, []Visit{run})
	if err != nil {
		return err
	}
	return disk.Update(path, func(old []byte) ([]byte, error) {
		lines := append(strings.Fields(string(old)), part)
		if key != nil && len(lines) > manyPart {
			if visits, damaged := key.all(lines, session); damaged == 0 {
				if one, err := seal(to, session, visits); err == nil {
					lines = []string{one}
				}
			}
		}
		size := 0
		for i, l := range slices.Backward(lines) {
			if size += len(l) + 1; size > biggest && i < len(lines)-1 {
				lines = lines[i+1:]
				break
			}
		}
		return []byte(strings.Join(lines, "\n") + "\n"), nil
	})
}

// all reads the parts of a file, and puts the parts of one tab together. Not
// more than the latest commands are taken.
func (k *Key) all(lines []string, session string) (visits []Visit, damaged int) {
	for _, l := range lines {
		some, err := k.open(l, session)
		if err != nil {
			damaged++
			continue
		}
		for _, r := range some {
			forStorage(r.List)
			if i := slices.IndexFunc(visits, func(x Visit) bool { return x.Tab == r.Tab }); i >= 0 {
				visits[i].List = append(visits[i].List, r.List...)
			} else {
				visits = append(visits, r)
			}
		}
	}
	n := 0
	for i, r := range slices.Backward(visits) {
		if n += len(r.List); n > mostKept {
			visits[i].List = r.List[n-mostKept:]
			return visits[i:], damaged
		}
	}
	return visits, damaged
}

// Read returns what was saved of a session, the oldest first. damaged is the
// number of parts that cannot be read.
func (s Saved) Read(key *Key, session string) (visits []Visit, damaged int, err error) {
	path, err := s.path(session)
	if err != nil {
		return nil, 0, err
	}
	data, err := disk.Read(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	visits, damaged = key.all(strings.Fields(string(data)), session)
	return visits, damaged, nil
}

// Has tells whether something of a session is there.
func (s Saved) Has(session string) bool {
	path, err := s.path(session)
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}

// Delete removes what was saved of a session.
func (s Saved) Delete(session string) error {
	path, err := s.path(session)
	if err != nil {
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Transfer re-seals each authenticated line with a fresh history key.
// No command text or private key is staged on disk.
func Transfer(src, dst *os.Root, oldKey string) (string, error) {
	old, err := ParseKey(oldKey)
	if err != nil {
		return "", err
	}
	next, err := NewKey()
	if err != nil {
		return "", err
	}
	info, err := src.Lstat("commands")
	if errors.Is(err, fs.ErrNotExist) {
		return next.String(), nil
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("invalid command history folder")
	}
	files, err := fs.ReadDir(src.FS(), "commands")
	if err != nil {
		return "", err
	}
	if err := dst.Mkdir("commands", 0700); err != nil {
		return "", err
	}
	for _, e := range files {
		session, ok := strings.CutSuffix(e.Name(), ".sealed")
		if !ok {
			continue
		}
		if !sessionID.MatchString(session) || !e.Type().IsRegular() {
			return "", errors.New("invalid command history file")
		}
		path := filepath.Join("commands", e.Name())
		in, err := src.Open(path)
		if err != nil {
			return "", err
		}
		raw, err := io.ReadAll(io.LimitReader(in, (16<<20)+1))
		in.Close()
		if err != nil {
			return "", err
		}
		if len(raw) > 16<<20 {
			return "", errors.New("command history file exceeds 16 MiB")
		}
		var data strings.Builder
		for _, line := range strings.Fields(string(raw)) {
			visits, err := old.open(line, session)
			if err != nil {
				return "", err
			}
			for i := range visits {
				forStorage(visits[i].List)
			}
			part, err := seal(next.Public(), session, visits)
			if err != nil {
				return "", err
			}
			data.WriteString(part)
			data.WriteByte(10)
		}
		if err := dst.WriteFile(path, []byte(data.String()), 0600); err != nil {
			return "", err
		}
	}
	return next.String(), nil
}
