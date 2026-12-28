package vault

// Desktop instances always seal the profile and saved passwords. A nil
// Profile supports old data, tooling and isolated backend tests only.

import (
	"bytes"
	"crypto/hpke"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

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
	dir        string
	auth       sync.Mutex        // serialize changes to profile.key and reauthentication
	keyVersion [sha256.Size]byte // authenticated key file at sign-in or last successful change
	screen     screenLock
	mu         sync.RWMutex
	private    *hidden
	public     hpke.PublicKey
	ring       Keyring
	name       string
	preset     string // as the sign-in list shows it
	temporary  bool
	portableID atomic.Pointer[string]
	automatic  atomic.Bool
	strong     atomic.Bool
}

// ProfileState runs before the backend reads any configuration. An encrypted
// profile can never be opened by choosing the plaintext option.
func ProfileState(dir string) (protected, asked bool, err error) {
	if _, err := os.Lstat(filepath.Join(dir, resetMarker)); err == nil {
		return false, false, errors.New("this profile was not deleted completely. Choose Delete profile to finish it")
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
	if err := checkUnsealed(dir, false, false); err != nil {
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
	if protected != (p != nil && !p.Temporary()) || p != nil && filepath.Clean(dir) != p.dir {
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
	key := derive(pass, salt, costTime, costMemory, costThreads)
	Scrub() // the hash and the estimate leave parts of the passphrase behind
	return key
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
	return openProfile(dir, pass, create, nil, "", "", false)
}

func openProfile(dir, pass string, create bool, ring Keyring, vaultPass, name string, portable bool) (*Profile, error) {
	dir = filepath.Clean(dir)
	path := filepath.Join(dir, profileFile)
	exists, _, err := ProfileState(dir)
	if err != nil {
		return nil, err
	}
	if exists == create {
		return nil, errors.New("the profile changed. Close and reopen GigaPuTTY")
	}
	var b *instance
	var raw, secret, key, salt []byte
	var priv hpke.PrivateKey
	var pending bool
	var previous *previousVault
	defer func() {
		if previous != nil {
			previous.v.Lock()
		}
	}()
	if create {
		auto := ring != nil && !portable && pass == ""
		if !auto {
			if err := meets(pass); err != nil {
				return nil, err
			}
		}
		if err := checkUnsealed(dir, true, ring != nil); err != nil {
			return nil, err
		}
		if ring != nil {
			previous, err = readPreviousVault(dir, vaultPass, ring)
			if err != nil {
				return nil, err
			}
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
		if !auto {
			salt = random()
			key = profileWrap(pass, salt)
			defer clear(key)
		}
		if portable {
			b = createPortable(name, key, salt)
		} else if ring != nil {
			b, err = createInstance(dir, auto, ring, name)
			if err != nil {
				return nil, err
			}
			defer clear(b.key)
		}
		raw, err = encodedProfile(b, secret, key, salt, 'P')
		if err == nil {
			err = disk.ReplaceIf(path, nil, raw)
		}
		if err != nil {
			if b != nil {
				err = errors.Join(err, b.remove())
			}
			return nil, err
		}
		pending = true
	} else {
		raw, err = disk.Read(path)
		if err != nil {
			return nil, err
		}
		inner := raw
		if instanceFormat(raw) {
			b, inner, err = openInstanceKey(dir, raw, ring, pass)
			if err != nil {
				return nil, err
			}
			defer clear(b.key)
			defer clear(inner)
		}
		if b.automatic() || b.portable() {
			if b.automatic() && pass != "" || (inner[0] != 'P' && inner[0] != 'R') {
				return nil, errProfile
			}
			pending, secret = inner[0] == 'P', inner[1:]
		} else {
			secret, key, err = unwrapProfile(inner, pass)
			if err != nil {
				return nil, err
			}
			defer clear(secret)
			defer clear(key)
			pending, salt = inner[len(keyMagic)] == 'P', inner[len(keyMagic)+1:len(keyMagic)+33]
		}
		priv, err = profileKEM.NewPrivateKey(secret)
		if err != nil {
			return nil, errProfile
		}
		if b == nil && ring != nil {
			// Existing passphrase-only profile. The passphrase and the
			// existing key have already been checked, before writing anything.
			b, err = createInstance(dir, false, ring, name)
			if err != nil {
				return nil, err
			}
			defer clear(b.key)
			next, e := b.wrap(raw)
			if e == nil {
				e = disk.ReplaceIf(path, raw, next)
			}
			if e != nil {
				return nil, errors.Join(e, b.remove())
			}
			raw = next
		}
	}
	p := &Profile{dir: dir, ring: ring, public: priv.PublicKey(), private: hide(bytes.Clone(secret))}
	if b != nil {
		p.name, p.preset = b.name, b.preset
		if b.portable() {
			// Desktop lock and reauthentication apply even without a keyring.
			if p.ring == nil {
				p.ring = osKeyring{}
			}
			p.portableID.Store(new(portableID(raw)))
		}
	}
	p.automatic.Store(b.automatic())
	p.strong.Store(!b.automatic() && StrongEnough(pass))
	if pending {
		if !create && ring != nil {
			previous, err = readPreviousVault(dir, vaultPass, ring)
		}
		if err == nil && previous != nil {
			err = previous.bind(p)
		}
		if err == nil {
			if err = os.Remove(filepath.Join(dir, plainChoice)); err == nil || errors.Is(err, os.ErrNotExist) {
				err = p.migrate()
			}
		}
		if err == nil {
			var ready []byte
			ready, err = encodedProfile(b, secret, key, salt, 'R')
			if err == nil {
				err = disk.ReplaceIf(path, raw, ready)
				raw = ready
			}
		}
		if err != nil {
			p.Close()
			return nil, fmt.Errorf("profile conversion paused. Keep profile.key and use the original unlock method to resume. %w", err)
		}
	}
	p.keyVersion = sha256.Sum256(raw)
	return p, nil
}

// ChangePassphrase rewraps the private key without rewriting the profile.
func (p *Profile) ChangePassphrase(now, next string) error {
	if p == nil || p.Temporary() {
		return ErrSetup
	}
	if err := meets(next); err != nil {
		return err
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
	// Changing a portable passphrase must keep the profile portable.
	// For a local user retire the previous device key, so a snapshot
	// from before setup cannot still be used for automatic sign-in.
	var old, b *instance
	if p.Portable() {
		b = createPortable(p.name, k, salt)
	} else if p.ring != nil {
		old, err = instanceRef(p.dir, raw, p.ring)
		if err != nil {
			return err
		}
		b, err = createInstance(p.dir, false, p.ring, p.name)
		if err != nil {
			return err
		}
		b.preset = p.preset
		defer clear(b.key)
	}
	data, err := encodedProfile(b, secret, k, salt, 'R')
	if err == nil {
		err = disk.ReplaceIf(filepath.Join(p.dir, profileFile), raw, data)
	}
	if err != nil {
		if b != nil {
			return errors.Join(err, b.remove())
		}
		return err
	}
	p.keyVersion = sha256.Sum256(data)
	if b.portable() {
		forget(p.PortableID(), p.ring)
		p.portableID.Store(new(portableID(data)))
		p.remember()
	}
	p.automatic.Store(false)
	p.strong.Store(StrongEnough(next))
	if old != nil {
		if err := old.remove(); err != nil {
			return fmt.Errorf("passphrase changed, but the previous OS key could not be removed. Protect older copies of profile.key: %w", err)
		}
	}
	return nil
}

// currentKey prevents a stale window from changing a replacement profile
// or undoing another window's rename. The caller holds auth.
func (p *Profile) currentKey() ([]byte, error) {
	raw, err := disk.Read(filepath.Join(p.dir, profileFile))
	if err != nil {
		return nil, errProfile
	}
	if sha256.Sum256(raw) != p.keyVersion {
		return nil, errors.New("the profile changed on disk. Sign in again")
	}
	return raw, nil
}

// verify is called with auth held. The caller must clear secret.
func (p *Profile) verify(pass string) (raw, secret []byte, err error) {
	raw, err = p.currentKey()
	if err != nil {
		return nil, nil, err
	}
	inner := raw
	if p.ring != nil {
		b, opened, e := openInstanceKey(p.dir, raw, p.ring, pass)
		if e != nil {
			return nil, nil, e
		}
		defer clear(b.key)
		defer clear(opened)
		inner = opened
		if b.automatic() != p.Automatic() || b.portable() != p.Portable() {
			return nil, nil, errProfile
		}
	}
	if p.Automatic() || p.Portable() {
		if p.Automatic() && pass != "" || inner[0] != 'R' {
			return nil, nil, errProfile
		}
		secret = bytes.Clone(inner[1:])
	} else {
		var key []byte
		secret, key, err = unwrapProfile(inner, pass)
		clear(key)
		if err != nil {
			return nil, nil, err
		}
		if inner[len(keyMagic)] != 'R' {
			clear(secret)
			return nil, nil, errProfile
		}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.private == nil || !bytes.Equal(p.private.bytes(), secret) {
		clear(secret)
		return nil, nil, errProfile
	}
	return raw, secret, nil
}

// CheckOutput protects the one file whose loss would make every profile
// record unreadable. Check aliases before opening a user-selected path with
// truncation, including log templates and explicit text exports.
func (p *Profile) CheckOutput(path string) error {
	if p == nil || p.Temporary() {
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

// Bind each document to its purpose. Keep relative names compatible with
// existing encrypted records when upgrading their profile key.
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
