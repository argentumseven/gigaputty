// Package vault keeps passwords encrypted.
//
// What protects them, from the outside in:
//
//   - In an encrypted profile, the profile key wraps the random vault key.
//     A device secret protects the instance key. The optional passphrase adds
//     another layer. No copy of it is saved.
//   - For standalone vaults, the user's passphrase goes through Argon2id,
//     a slow function that needs much memory. Or a random secret in the credential store of the system
//     takes its place, or both are needed together.
//   - The result opens the key of the vault, 32 random bytes.
//   - That one encrypts the list of entries, so that not even their names can
//     be read, and each entry in it. Reading one password does not decrypt
//     the others.
//
// Entries and their list use XChaCha20-Poly1305 and a random nonce of 192
// bits, long enough to use one key for any number of things. Each is labeled
// with what it is, so that none can take the place of another. The
// parameters in the file are part of what is sealed, so nobody can weaken or
// mix them unnoticed. Sizes are padded, so the length of a password cannot be
// seen. The vault requests locked key memory and crash dump protection where
// available. MemoryWarning reports page protection failures. Lock wipes the key.
//
// What it cannot do: a program that runs as the same user, or as the
// administrator, while the vault is open can get at what this program can
// get at. With the credential store alone that is true at any time. And who
// can write to the file can put back an older copy of it, or delete it.
package vault

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/text/unicode/norm"
)

// Modes.
const (
	ModeNone       = "" // nothing stored yet
	ModeProfile    = "profile"
	ModeKeyring    = "keyring"
	ModePassphrase = "passphrase"
)

var (
	// ErrLocked means the passphrase is needed.
	ErrLocked = errors.New("the password vault is locked")
	// ErrSetup means the user has not chosen yet what protects the vault.
	ErrSetup = errors.New("choose first what protects saved passwords")
	// ErrPassphrase is returned for a wrong passphrase.
	ErrPassphrase = errors.New("this is not the passphrase")
	errDamaged    = errors.New("vault.json is damaged, or someone has changed it")
	errSeparate   = errors.New("this profile contains a separate password vault. Back up the folder and use the original version to retrieve those passwords before clearing them in Settings → Passwords")
	errNoStore    = errors.New("the credential store of this system cannot be used")
)

// Keyring is the operating system's credential store.
type Keyring interface {
	Get(service, user string) (string, error)
	Set(service, user, value string) error
	Delete(service, user string) error
}

type osKeyring struct{}

func (osKeyring) Get(s, u string) (string, error) { return keyring.Get(s, u) }
func (osKeyring) Set(s, u, v string) error        { return keyring.Set(s, u, v) }
func (osKeyring) Delete(s, u string) error        { return keyring.Delete(s, u) }

const service = "GigaPuTTY"

// The cost of trying one passphrase, in passes and KiB. It is four times the
// memory of the second recommended option of RFC 9106. Vaults with less are
// brought up to it when they are opened.
const (
	costTime    = 3
	costMemory  = 256 << 10
	costThreads = 4
	leastMemory = 64 << 10
	mostMemory  = 2 << 20
)

const version = 2

// Older readers should report an unsupported version, not a damaged vault.
// Keep the existing format for standalone vaults.
const profileVaultVersion = 3

// A NUL separates this purpose from every possible profile document path.
const vaultKeyLabel = "\x00vault key"

type file struct {
	Version int    `json:"version"`
	Mode    string `json:"mode"`
	Bound   bool   `json:"bound,omitempty"` // needs the passphrase and the credential store
	ID      string `json:"id,omitempty"`    // entry in the credential store
	Time    uint32 `json:"time,omitempty"`
	Memory  uint32 `json:"memory,omitempty"`
	Threads uint8  `json:"threads,omitempty"`
	Salt    []byte `json:"salt,omitempty"`
	Wrapped []byte `json:"wrapped,omitempty"` // the key of the vault
	Data    []byte `json:"data,omitempty"`    // the list of entries
}

// header is what is sealed together with the key and with the list. For the
// list that includes the sealed key, so that no part of the file can be
// replaced alone.
func (f *file) header(what string) []byte {
	h := *f
	h.Data = nil
	if what == "key" {
		h.Wrapped = nil
	}
	b, _ := json.Marshal(h)
	return append([]byte("gigaputty vault "+what+"\n"), b...)
}

// Vault implements transport.Secrets.
type Vault struct {
	Profile    *Profile
	path       string
	ring       Keyring
	memoryOnly bool
	forbidden  error // why nothing may be stored, set once at the start

	mu      sync.Mutex
	writing bool
	key     *hidden           // of the open vault
	weak    bool              // the passphrase does not meet the rules for a new one
	once    *hidden           // key for what is remembered during this run only
	memory  map[string][]byte // sealed with it
}

// Open returns the vault stored at path. A nil keyring uses the system's.
func Open(path string, ring Keyring) *Vault {
	if ring == nil {
		ring = osKeyring{}
	}
	return &Vault{path: path, ring: ring, memory: map[string][]byte{}}
}

// Status describes the vault for the UI.
type Status struct {
	Mode   string `json:"mode"`
	Bound  bool   `json:"bound,omitempty"`
	Locked bool   `json:"locked"`
	Weak   bool   `json:"weak,omitempty"`
	Items  int    `json:"items"`
	Error  string `json:"error,omitempty"`
}

func (v *Vault) load() (*file, error) {
	if v.Profile.ScreenLocked() {
		return nil, errScreenLocked
	}
	if v.memoryOnly {
		return parse(nil)
	}
	data, err := v.Profile.Read(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return parse(nil)
	}
	if err != nil {
		return nil, err
	}
	return parse(data)
}

func parse(data []byte) (*file, error) {
	f := &file{Version: version}
	if len(data) == 0 {
		return f, nil
	}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, fmt.Errorf("vault.json cannot be read: %w", err)
	}
	if f.Version > version && !(f.Version == profileVaultVersion && f.Mode == ModeProfile) {
		return nil, errors.New("vault.json was written by a newer version")
	}
	switch f.Mode {
	case ModeNone:
		if len(f.Data) > 0 {
			return nil, errDamaged
		}
	case ModeProfile:
		if f.Version != profileVaultVersion || f.Bound || f.ID != "" || f.Time != 0 || f.Memory != 0 || f.Threads != 0 || len(f.Salt) != 0 {
			return nil, errDamaged
		}
	case ModeKeyring:
	case ModePassphrase:
		// Only this program writes the file. Less than it ever used means that
		// someone else did.
		if f.Time < costTime || f.Time > 100 || f.Memory < leastMemory || f.Memory > mostMemory || f.Threads == 0 || len(f.Salt) < 16 {
			return nil, errDamaged
		}
	default:
		return nil, errDamaged
	}
	return f, nil
}

func seal(key, plain, header []byte) (out []byte, err error) {
	apart(func() { out, err = sealHere(key, plain, header) })
	return out, err
}

func unseal(key, data, header []byte) (plain []byte, err error) {
	apart(func() { plain, err = unsealHere(key, data, header) })
	return plain, err
}

func sealHere(key, plain, header []byte) ([]byte, error) {
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	defer wipeCipher(c, key)
	nonce := make([]byte, c.NonceSize(), c.NonceSize()+len(plain)+c.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return c.Seal(nonce, nonce, plain, header), nil
}

func unsealHere(key, data, header []byte) ([]byte, error) {
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	defer wipeCipher(c, key)
	if len(data) < c.NonceSize() {
		return nil, errDamaged
	}
	return c.Open(nil, data[:c.NonceSize()], data[c.NonceSize():], header)
}

func random() []byte {
	b := make([]byte, 32)
	rand.Read(b) // never fails, see crypto/rand
	return b
}

// An entry is padded to a multiple of 64 bytes, the list to 4 KiB.

func sealEntry(key []byte, name, value string) ([]byte, error) {
	plain := make([]byte, (len(value)/64+1)*64)
	defer clear(plain)
	plain[copy(plain, value)] = 0x80
	return seal(key, plain, entryLabel(name))
}

func entryLabel(name string) []byte { return []byte("gigaputty vault entry\n" + name) }

func openEntry(key []byte, name string, data []byte) (string, error) {
	plain, err := unseal(key, data, entryLabel(name))
	if err != nil {
		return "", errDamaged
	}
	defer clear(plain)
	end := bytes.LastIndexByte(plain, 0x80)
	if end < 0 || len(bytes.Trim(plain[end+1:], "\x00")) > 0 {
		return "", errDamaged
	}
	return string(plain[:end]), nil
}

func (f *file) setList(key []byte, list map[string][]byte) error {
	plain, err := json.Marshal(list)
	if err != nil {
		return err
	}
	plain = append(plain, bytes.Repeat([]byte(" "), 4096-len(plain)%4096)...)
	defer clear(plain)
	f.Data, err = seal(key, plain, f.header("list"))
	return err
}

func (f *file) list(key []byte) (list map[string][]byte, err error) {
	plain, err := unseal(key, f.Data, f.header("list"))
	if err != nil {
		return nil, errDamaged
	}
	defer clear(plain)
	return list, json.Unmarshal(plain, &list)
}

// fromStore reads the secret in the credential store.
func (v *Vault) fromStore(f *file) ([]byte, error) {
	s, err := v.ring.Get(service, "vault-"+f.ID)
	if err != nil {
		return nil, fmt.Errorf("the credential store of this system does not give out the key of the vault: %w", err)
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return nil, errors.New("the key of the vault in the credential store of this system is damaged")
	}
	return b, nil
}

// outer runs fn with the key that opens the key of the vault: the secret of
// the credential store, or what Argon2id makes of the passphrase. When both
// are needed the secret is a part of the salt.
func (v *Vault) outer(f *file, pass string, fn func(key []byte) error) error {
	var secret []byte
	if f.Mode == ModeKeyring || f.Bound {
		s, err := v.fromStore(f)
		if err != nil {
			return err
		}
		secret = s
		defer clear(secret)
	}
	if f.Mode == ModeKeyring {
		return fn(secret)
	}
	var key []byte
	defer func() { clear(key) }()
	apart(func() {
		p := norm.NFC.Bytes([]byte(pass)) // the same on every system, however it types an accent
		salt := slices.Concat(f.Salt, secret)
		key = argon2.IDKey(p, salt, f.Time, f.Memory, f.Threads, 32)
		clear(p)
		clear(salt)
	})
	Scrub() // Argon2 leaves what it made of the passphrase behind
	return fn(key)
}

// open gets the key of the vault.
func (v *Vault) open(f *file, pass string) error {
	if f.Mode == ModeProfile {
		if v.Profile == nil {
			return errors.New("unlock the encrypted profile to use saved passwords")
		}
		key, err := v.Profile.decrypt(vaultKeyLabel, f.Wrapped)
		if err != nil || len(key) != 32 {
			clear(key)
			return errDamaged
		}
		v.setKey(key)
		return nil
	}
	if f.Version < version {
		if v.writing { // the file would be locked twice
			return errors.New("an older version of this program is using the vault")
		}
		if err := v.upgrade(f, pass); err != nil {
			return err
		}
		n, err := v.load()
		if err == nil {
			*f = *n
		}
		return err
	}
	return v.outer(f, pass, func(k []byte) error {
		key, err := unseal(k, f.Wrapped, f.header("key"))
		if err != nil || len(key) != 32 {
			if f.Mode == ModePassphrase {
				return ErrPassphrase
			}
			return errDamaged
		}
		v.setKey(key)
		return nil
	})
}

// setKey takes over the key and wipes where it was.
func (v *Vault) setKey(key []byte) {
	v.key.free()
	v.key = nil
	if key != nil {
		v.key = hide(key)
	}
}

// access makes the key available without asking the user.
func (v *Vault) access(f *file) error {
	switch {
	case v.Profile != nil && f.Mode != ModeNone && f.Mode != ModeProfile:
		return errSeparate
	case v.key != nil && f.Version >= version:
		return nil
	case f.Mode == ModeNone:
		return ErrSetup
	case f.Mode == ModePassphrase:
		return ErrLocked
	}
	return v.open(f, "")
}

// entries gives the sealed entries by name.
func (v *Vault) entries(f *file) (map[string][]byte, error) {
	if err := v.access(f); err != nil {
		return nil, err
	}
	m, err := f.list(v.key.bytes())
	if err != nil { // another window may have given the vault a new key
		v.setKey(nil)
		if err := v.access(f); err != nil {
			return nil, err
		}
		m, err = f.list(v.key.bytes())
	}
	return m, err
}

// Status reports whether the vault can be used.
func (v *Vault) Status() Status {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return Status{Error: err.Error(), Locked: true}
	}
	s := Status{Mode: f.Mode, Bound: f.Bound, Weak: v.weak && f.Mode == ModePassphrase && v.key != nil}
	if f.Mode == ModeNone {
		return s
	}
	m, err := v.entries(f)
	s.Items, s.Locked = len(m), err != nil
	if err != nil && !errors.Is(err, ErrLocked) {
		s.Error = err.Error()
	}
	return s
}

// Unlock opens a vault that has a passphrase.
func (v *Vault) Unlock(pass string) error {
	if v.Profile != nil {
		return errors.New("saved passwords unlock with the profile")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil || f.Mode == ModeNone {
		return err
	}
	if err := v.open(f, pass); err != nil {
		return err
	}
	if _, err := f.list(v.key.bytes()); err != nil {
		v.setKey(nil)
		return err
	}
	v.weak = f.Mode == ModePassphrase && meets(pass) != nil
	if f.Mode == ModePassphrase && f.Memory < costMemory {
		return v.protect(Protection{Passphrase: pass, Bound: f.Bound}, v.weak)
	}
	return nil
}

// Lock wipes the key and everything remembered for this run.
func (v *Vault) Lock() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.forget()
}

func (v *Vault) forget() {
	v.setKey(nil)
	v.once.free()
	v.once = nil
	clear(v.memory)
}

func (v *Vault) update(fn func(f *file) error) error {
	v.writing = true
	defer func() { v.writing = false }()
	return v.Profile.Update(v.path, func(old []byte) ([]byte, error) {
		f, err := parse(old)
		if err != nil {
			return nil, err
		}
		if err := fn(f); err != nil {
			return nil, err
		}
		return json.MarshalIndent(f, "", "  ")
	})
}

// Protection is what the user chooses to protect the vault with.
type Protection struct {
	Passphrase string `json:"passphrase"` // empty = the credential store alone
	Bound      bool   `json:"bound"`      // the credential store as well, so that a copy of the file is of no use elsewhere
}

// CheckStore writes something into the credential store of the system, reads it
// and deletes it again. It returns what went wrong.
func (v *Vault) CheckStore() error {
	id, value := "test-"+rand.Text(), rand.Text()
	if err := v.ring.Set(service, id, value); err != nil {
		return fmt.Errorf("writing to it failed: %w", err)
	}
	got, err := v.ring.Get(service, id)
	if gone := v.ring.Delete(service, id); gone != nil {
		return fmt.Errorf("deleting from it failed: %w", gone)
	}
	if err != nil {
		return fmt.Errorf("reading from it failed: %w", err)
	}
	if got != value {
		return errors.New("it gave back something else than was written")
	}
	return nil
}

// Names lists what is in the vault, without decrypting any of it.
func (v *Vault) Names() ([]string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil || f.Mode == ModeNone {
		return nil, err
	}
	m, err := v.entries(f)
	if err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(m)), nil
}

// InitProfile creates the vault on the first requested save. Check again
// under the file lock so setup cannot replace an existing protection choice.
func (v *Vault) InitProfile() error {
	if v.Profile == nil {
		return ErrSetup
	}
	if v.Profile.ScreenLocked() {
		return errScreenLocked
	}
	if v.forbidden != nil {
		return v.forbidden
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	key := random()
	defer clear(key)
	return v.swap(Protection{}, false, key, func(f *file) (map[string][]byte, error) {
		if f.Mode != ModeNone {
			return nil, errors.New("the vault has already been set up")
		}
		return map[string][]byte{}, nil
	})
}

// Protect chooses what protects the vault. When a passphrase protects it now
// that one is needed, also while the vault is open.
func (v *Vault) Protect(now string, p Protection) error {
	if v.memoryOnly {
		return v.forbidden
	}
	if v.Profile != nil {
		return errors.New("saved passwords are protected by the master passphrase")
	}
	if p.Passphrase != "" {
		if err := meets(p.Passphrase); err != nil {
			return err
		}
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return err
	}
	if f.Mode == ModePassphrase {
		if err := v.open(f, now); err != nil {
			return err
		}
	} else if f.Mode != ModeNone {
		if err := v.access(f); err != nil { // which writes an old file anew
			return err
		}
	}
	return v.protect(p, false)
}

// protect gives the vault a new key and seals every entry again.
func (v *Vault) protect(p Protection, weak bool) error {
	key := random()
	defer clear(key)
	return v.swap(p, weak, key, func(f *file) (map[string][]byte, error) {
		if f.Mode == ModeNone {
			return map[string][]byte{}, nil
		}
		old, err := v.entries(f)
		if err != nil {
			return nil, err
		}
		list := map[string][]byte{}
		for name, data := range old {
			value, err := openEntry(v.key.bytes(), name, data)
			if err != nil {
				return nil, err
			}
			if list[name], err = sealEntry(key, name, value); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}

// swap writes a vault with a new key. The old one stays as it is when
// anything goes wrong.
func (v *Vault) swap(p Protection, weak bool, key []byte, entries func(f *file) (map[string][]byte, error)) error {
	if v.Profile != nil {
		if err := v.Profile.CheckDir(filepath.Dir(v.path)); err != nil {
			return err
		}
	}
	var before, after file
	err := v.update(func(f *file) error {
		list, err := entries(f)
		if err != nil {
			return err
		}
		before = *f
		switch {
		case v.Profile != nil:
			after = file{Version: profileVaultVersion, Mode: ModeProfile}
			after.Wrapped, err = v.Profile.encrypt(vaultKeyLabel, key)
			if err != nil {
				return err
			}
		case p.Passphrase == "":
			after = file{Version: version, Mode: ModeKeyring}
		default:
			after = file{Version: version, Mode: ModePassphrase, Bound: p.Bound, Time: costTime, Memory: costMemory, Threads: costThreads, Salt: random()}
		}
		if after.Bound || after.Mode == ModeKeyring {
			after.ID = rand.Text()
			secret := random()
			defer clear(secret)
			if err := v.ring.Set(service, "vault-"+after.ID, base64.StdEncoding.EncodeToString(secret)); err != nil {
				return fmt.Errorf("%w: %w", errNoStore, err)
			}
			// Read it back before anything depends on it.
			if got, err := v.fromStore(&after); err != nil || !bytes.Equal(got, secret) {
				return errNoStore
			}
		}
		if v.Profile == nil {
			if err := v.outer(&after, p.Passphrase, func(k []byte) (err error) {
				after.Wrapped, err = seal(k, key, after.header("key"))
				return err
			}); err != nil {
				return err
			}
		}
		if err := after.setList(key, list); err != nil {
			return err
		}
		*f = after
		return nil
	})
	if err != nil {
		if after.ID != "" {
			err = errors.Join(err, v.removeKey(after.ID))
		}
		return err
	}
	// Only drop the previous secret once the new file is safely in place.
	v.setKey(bytes.Clone(key))
	v.weak = weak
	if before.ID != "" {
		if err := v.removeKey(before.ID); err != nil {
			return fmt.Errorf("vault protection changed, but the old key remains: %w", err)
		}
	}
	return nil
}

func (v *Vault) removeKey(id string) error {
	err := v.ring.Delete(service, "vault-"+id)
	if err == nil || errors.Is(err, keyring.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return fmt.Errorf("remove GigaPuTTY entry vault-%s from the system credential store: %w", id, err)
}

// Reset deletes the vault with all stored passwords.
func (v *Vault) Reset() error {
	if v.memoryOnly {
		return v.forbidden
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return fmt.Errorf("repair or move the damaged vault before resetting it: %w", err)
	}
	if err := os.Remove(v.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	v.forget()
	if f != nil && f.ID != "" {
		if err := v.removeKey(f.ID); err != nil {
			return fmt.Errorf("vault removed, but cleanup failed: %w", err)
		}
	}
	return nil
}

// Get returns a secret.
func (v *Vault) Get(key string) (string, bool) {
	s, ok, _ := v.Lookup(key)
	return s, ok
}

// Lookup distinguishes an absent entry from locked or damaged storage.
func (v *Vault) Lookup(key string) (string, bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Profile.ScreenLocked() {
		return "", false, errScreenLocked
	}
	if data, ok := v.memory[key]; ok && v.once != nil {
		s, err := openEntry(v.once.bytes(), key, data)
		return s, err == nil, err
	}
	f, err := v.load()
	if err != nil || f.Mode == ModeNone {
		return "", false, err
	}
	m, err := v.entries(f)
	if err != nil || m[key] == nil {
		return "", false, err
	}
	s, err := openEntry(v.key.bytes(), key, m[key])
	return s, err == nil, err
}

// Has reports whether a secret is available, without decrypting it.
func (v *Vault) Has(key string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Profile.ScreenLocked() {
		return false
	}
	if v.memory[key] != nil {
		return true
	}
	f, err := v.load()
	if err != nil {
		return false
	}
	m, err := v.entries(f)
	return err == nil && m[key] != nil
}

// MemoryOnly is set before starting any workers. Existing saved entries
// stay untouched and cannot be used as a fallback in this mode.
func (v *Vault) MemoryOnly() {
	v.memoryOnly = true
	v.forbidden = errors.New("this security profile only allows temporary credentials")
}

// Forbid makes Set fail with this error, unless it is nil.
func (v *Vault) Forbid(err error) { v.forbidden = err }

// Set stores a secret.
func (v *Vault) Set(key, value string) error { return v.SetIf(key, value, nil) }

// SetIf stores a secret when check, if there is one, agrees. No edit of the
// vault by this program comes between the two.
func (v *Vault) SetIf(key, value string, check func() error) error {
	if v.forbidden != nil {
		return v.forbidden
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	err := v.change(func(m map[string][]byte) (err error) {
		if check != nil {
			if err := check(); err != nil {
				return err
			}
		}
		m[key], err = sealEntry(v.key.bytes(), key, value)
		return err
	})
	if err == nil {
		delete(v.memory, key)
	}
	return err
}

// SetNew stores a secret unless there is one, and returns what is there then.
func (v *Vault) SetNew(key, value string) (string, error) {
	if v.forbidden != nil {
		return "", v.forbidden
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	err := v.change(func(m map[string][]byte) (err error) {
		if m[key] != nil {
			value, err = openEntry(v.key.bytes(), key, m[key])
			return err
		}
		m[key], err = sealEntry(v.key.bytes(), key, value)
		return err
	})
	return value, err
}

func (v *Vault) change(fn func(m map[string][]byte) error) error {
	// An old file is written anew first, which cannot be done inside of update.
	if f, err := v.load(); err != nil {
		return err
	} else if _, err := v.entries(f); err != nil {
		return err
	}
	return v.update(func(f *file) error {
		m, err := v.entries(f)
		if err != nil {
			return err
		}
		if err := fn(m); err != nil {
			return err
		}
		return f.setList(v.key.bytes(), m)
	})
}

// Remember keeps a secret until the vault is locked or the program ends.
func (v *Vault) Remember(key, value string) { _ = v.RememberIf(key, value, nil) }

// RememberIf is to Remember what SetIf is to Set.
func (v *Vault) RememberIf(key, value string, check func() error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Profile.ScreenLocked() {
		return nil
	}
	if check != nil {
		if err := check(); err != nil {
			return err
		}
	}
	if v.once == nil {
		v.once = hide(random())
	}
	data, err := sealEntry(v.once.bytes(), key, value)
	if err == nil {
		v.memory[key] = data
	}
	return err
}

// Forget drops a secret that is only in memory, and tells whether there was one.
func (v *Vault) Forget(key string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	_, there := v.memory[key]
	delete(v.memory, key)
	return there
}

// Delete removes a secret.
func (v *Vault) Delete(key string) error {
	empty := ""
	return v.Edit(map[string]*string{key: &empty}, nil, false, func() error { return nil })
}
