package vault

// The master passphrase unlocks the profile and its saved passwords together.
// A nil Profile is the explicit, unprotected mode.

import (
	"bytes"
	"crypto/hpke"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"

	"github.com/argentumseven/gigaputty/internal/disk"
)

const (
	profileFile = "profile.key"
	plainChoice = ".profile-unprotected"
	keyMagic    = "GigaPuTTY profile key 1\n"
	docMagic    = "GigaPuTTY sealed file 1\n"
)

var (
	profileKEM  = hpke.MLKEM1024P384()
	profileKDF  = hpke.HKDFSHA384()
	profileAEAD = hpke.AES256GCM()
	errProfile  = errors.New("incorrect master passphrase or damaged profile key")
	errSealed   = errors.New("encrypted profile data is damaged, misplaced or belongs to another profile")
)

type Profile struct {
	dir     string
	auth    sync.Mutex // passphrase changes and screen unlocks
	screen  screenLock
	mu      sync.RWMutex
	private *hidden
	public  hpke.PublicKey
}

// ProfileState runs before the backend reads any configuration. An encrypted
// profile can never be opened by choosing the plaintext option.
func ProfileState(dir string) (protected, asked bool, err error) {
	if _, err := os.Lstat(filepath.Join(dir, resetMarker)); err == nil {
		return false, false, errors.New("profile reset was interrupted. Choose Start fresh to finish it")
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, false, err
	}
	for i, name := range []string{profileFile, plainChoice} {
		st, e := os.Lstat(filepath.Join(dir, name))
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return false, false, e
		}
		if !st.Mode().IsRegular() {
			return false, false, fmt.Errorf("%s must be a regular file", name)
		}
		return i == 0, true, nil
	}
	return false, false, nil
}

func ChoosePlain(dir string) error {
	if protected, _, err := ProfileState(dir); err != nil {
		return err
	} else if protected {
		return errProfile
	}
	if err := checkUnsealed(dir, false); err != nil {
		return err
	}
	return disk.Write(filepath.Join(dir, plainChoice), []byte("Unprotected profile\n"))
}

func (p *Profile) CheckDir(dir string) error {
	protected, _, err := ProfileState(dir)
	if err != nil {
		return err
	}
	if p != nil {
		p.mu.RLock()
		defer p.mu.RUnlock()
		if p.private == nil {
			return ErrLocked
		}
	}
	if protected != (p != nil) || p != nil && filepath.Clean(dir) != p.dir {
		return errors.New("unlock the encrypted profile before opening it")
	}
	return nil
}

func (p *Profile) Close() {
	if p != nil {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.private.free()
		p.private = nil
		p.public = nil
	}
}

// The key file is persisted before conversion. Its authenticated 'P' marker
// makes migration resumable. Only after conversion is it marked ready ('R').
func profileWrap(pass string, salt []byte) []byte {
	b := []byte(pass)
	defer clear(b)
	return argon2.IDKey(b, salt, costTime, costMemory, costThreads, 32)
}

func wrapProfile(secret, key, salt []byte, state byte) ([]byte, error) {
	header := append(append([]byte(keyMagic), state), salt...)
	body, err := seal(key, secret, header)
	if err != nil {
		return nil, err
	}
	return append(header, body...), nil
}

func unwrapProfile(data []byte, pass string) (secret, key []byte, err error) {
	const start = len(keyMagic) + 1
	const off = start + 32
	if len(data) < off+40 || !bytes.HasPrefix(data, []byte(keyMagic)) || (data[start-1] != 'R' && data[start-1] != 'P') {
		return nil, nil, errProfile
	}
	key = profileWrap(pass, data[start:off])
	secret, err = unseal(key, data[off:], data[:off])
	if err != nil || len(secret) > 4096 {
		clear(secret)
		clear(key)
		return nil, nil, errProfile
	}
	return secret, key, nil
}

// OpenProfile requires a distinct create action. Missing or corrupted key
// material during unlock must never silently create a replacement.
func OpenProfile(dir, pass string, create bool) (*Profile, error) {
	dir = filepath.Clean(dir)
	path := filepath.Join(dir, profileFile)
	exists, _, err := ProfileState(dir)
	if err != nil {
		return nil, err
	}
	if exists == create {
		return nil, errors.New("the profile changed. Close and reopen GigaPuTTY")
	}
	var raw, secret, key []byte
	var priv hpke.PrivateKey
	if create {
		if r := Rate(pass); !r.OK {
			return nil, errors.New(r.Text)
		}
		if err := checkUnsealed(dir, true); err != nil {
			return nil, err
		}
		priv, err = profileKEM.GenerateKey()
		if err != nil {
			return nil, err
		}
		secret, err = priv.Bytes()
		if err != nil {
			return nil, err
		}
		defer clear(secret)
		salt := random()
		key = profileWrap(pass, salt)
		defer clear(key)
		raw, err = wrapProfile(secret, key, salt, 'P')
		if err != nil {
			return nil, err
		}
		if err = disk.ReplaceIf(path, nil, raw); err != nil {
			return nil, err
		}
	} else {
		raw, err = disk.Read(path)
		if err != nil {
			return nil, err
		}
		secret, key, err = unwrapProfile(raw, pass)
		if err != nil {
			return nil, err
		}
		defer clear(secret)
		defer clear(key)
		priv, err = profileKEM.NewPrivateKey(secret)
		if err != nil {
			return nil, errProfile
		}
	}
	p := &Profile{dir: dir, public: priv.PublicKey(), private: hide(bytes.Clone(secret))}
	if raw[len(keyMagic)] == 'P' {
		if err = os.Remove(filepath.Join(dir, plainChoice)); err == nil || errors.Is(err, os.ErrNotExist) {
			err = p.migrate()
		}
		if err == nil {
			var ready []byte
			ready, err = wrapProfile(secret, key, raw[len(keyMagic)+1:len(keyMagic)+33], 'R')
			if err == nil {
				err = disk.ReplaceIf(path, raw, ready)
			}
		}
		if err != nil {
			p.Close()
			return nil, fmt.Errorf("profile conversion paused. Keep profile.key and unlock with the same master passphrase to resume. %w", err)
		}
	}
	return p, nil
}

// ChangePassphrase rewraps the private key without rewriting the profile.
func (p *Profile) ChangePassphrase(now, next string) error {
	if p == nil {
		return ErrSetup
	}
	if r := Rate(next); !r.OK {
		return errors.New(r.Text)
	}
	p.auth.Lock()
	defer p.auth.Unlock()
	raw, secret, err := p.verify(now)
	if err != nil {
		return err
	}
	defer clear(secret)
	salt := random()
	k := profileWrap(next, salt)
	defer clear(k)
	data, err := wrapProfile(secret, k, salt, 'R')
	if err != nil {
		return err
	}
	return disk.ReplaceIf(filepath.Join(p.dir, profileFile), raw, data)
}

// verify is called with auth held. The caller must clear secret.
func (p *Profile) verify(pass string) (raw, secret []byte, err error) {
	raw, err = disk.Read(filepath.Join(p.dir, profileFile))
	if err != nil {
		return nil, nil, errProfile
	}
	secret, key, err := unwrapProfile(raw, pass)
	clear(key)
	if err != nil {
		return nil, nil, err
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.private == nil || !bytes.Equal(p.private.bytes(), secret) || raw[len(keyMagic)] != 'R' {
		clear(secret)
		return nil, nil, errProfile
	}
	return raw, secret, nil
}

// CheckOutput protects the one file whose loss would make every profile
// record unreadable. Check aliases before opening a user-selected path with
// truncation, including log templates and explicit text exports.
func (p *Profile) CheckOutput(path string) error {
	if p == nil {
		return nil
	}
	key := filepath.Join(p.dir, profileFile)
	st, err := os.Stat(key)
	if err != nil {
		return err
	}
	file, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if os.SameFile(st, file) {
		return errors.New("choose a different file to avoid overwriting the profile key")
	}
	return nil
}

// Bind each document to its purpose. Use a relative name so that moving a
// portable folder to another OS or drive does not change its identity.
func (p *Profile) label(path string) string {
	rel, err := filepath.Rel(p.dir, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "external/" + filepath.Base(path)
	}
	name := filepath.ToSlash(rel)
	if name == "activity.log.1" {
		return "activity.log"
	}
	if strings.HasPrefix(name, "crash-") && strings.HasSuffix(name, ".log") {
		return "crash.log"
	}
	return name
}

func (p *Profile) encrypt(label string, data []byte) ([]byte, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.private == nil {
		return nil, ErrLocked
	}
	b, err := hpke.Seal(p.public, profileKDF, profileAEAD, []byte(docMagic+label), data)
	if err != nil {
		return nil, err
	}
	return append([]byte(docMagic), b...), nil
}

func (p *Profile) decrypt(label string, data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(docMagic)) {
		return nil, errSealed
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.private == nil {
		return nil, ErrLocked
	}
	k, err := profileKEM.NewPrivateKey(p.private.bytes())
	if err != nil {
		return nil, errSealed
	}
	b, err := hpke.Open(k, profileKDF, profileAEAD, []byte(docMagic+label), data[len(docMagic):])
	if err != nil {
		return nil, errSealed
	}
	return b, nil
}

func (p *Profile) Read(path string) ([]byte, error) {
	data, err := disk.Read(path)
	if err != nil || p == nil {
		if err == nil && sealedData(data) {
			return nil, ErrLocked
		}
		return data, err
	}
	return p.decrypt(p.label(path), data)
}

func sealedData(data []byte) bool {
	return bytes.HasPrefix(data, []byte(docMagic)) || bytes.HasPrefix(data, []byte(streamMagic))
}

func (p *Profile) Update(path string, fn func([]byte) ([]byte, error)) error {
	return disk.Update(path, func(raw []byte) ([]byte, error) {
		if p == nil {
			if sealedData(raw) {
				return nil, ErrLocked
			}
			return fn(raw)
		}
		var old []byte
		var err error
		if raw != nil {
			old, err = p.decrypt(p.label(path), raw)
			if err != nil {
				return nil, err
			}
		}
		data, err := fn(old)
		if err != nil {
			return nil, err
		}
		return p.encrypt(p.label(path), data)
	})
}

func (p *Profile) Write(path string, data []byte) error {
	return p.Update(path, func([]byte) ([]byte, error) { return data, nil })
}

// ReplaceIf is used by import and undo. Compare the plaintext, then atomically
// compare and replace the original ciphertext, preserving missing files.
func (p *Profile) ReplaceIf(path string, before, after []byte) error {
	if p == nil {
		return disk.ReplaceIf(path, before, after)
	}
	raw, err := disk.Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if raw != nil {
		b, err := p.decrypt(p.label(path), raw)
		if err != nil {
			return err
		}
		if before == nil || !bytes.Equal(b, before) {
			return fmt.Errorf("%s changed since preview", filepath.Base(path))
		}
	} else if before != nil {
		return fmt.Errorf("%s changed since preview", filepath.Base(path))
	}
	if after != nil {
		after, err = p.encrypt(p.label(path), after)
		if err != nil {
			return err
		}
	}
	return disk.ReplaceIf(path, raw, after)
}
