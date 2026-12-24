// Package vault stores passwords encrypted at rest.
//
// All secrets live in one XChaCha20-Poly1305 sealed blob. Its random key is
// kept in the operating system's credential store or wrapped with a key
// derived from a master passphrase by Argon2id.
package vault

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/zalando/go-keyring"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/argentumseven/gigaputty/internal/store"
)

// Modes.
const (
	ModeNone       = "" // nothing stored yet
	ModeKeyring    = "keyring"
	ModePassphrase = "passphrase"
)

var (
	// ErrLocked means the master passphrase is needed.
	ErrLocked = errors.New("the password vault is locked")
	// ErrSetup means no key protection could be chosen automatically.
	ErrSetup = errors.New("no system credential store is available, choose a master passphrase first")
	// ErrPassphrase is returned for a wrong passphrase.
	ErrPassphrase = errors.New("wrong master passphrase")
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

type file struct {
	Version int    `json:"version"`
	ID      string `json:"id"` // keyring entry
	Mode    string `json:"mode"`
	Time    uint32 `json:"time,omitempty"`
	Memory  uint32 `json:"memory,omitempty"`
	Threads uint8  `json:"threads,omitempty"`
	Salt    []byte `json:"salt,omitempty"`
	Wrapped []byte `json:"wrapped,omitempty"`
	Data    []byte `json:"data,omitempty"`
}

// Vault implements transport.Secrets.
type Vault struct {
	path string
	ring Keyring

	mu     sync.Mutex
	key    []byte
	memory map[string]string // for this run only
}

// Open returns the vault stored at path. A nil keyring uses the system's.
func Open(path string, ring Keyring) *Vault {
	if ring == nil {
		ring = osKeyring{}
	}
	return &Vault{path: path, ring: ring, memory: map[string]string{}}
}

// Status describes the vault for the UI.
type Status struct {
	Mode   string `json:"mode"`
	Locked bool   `json:"locked"`
	Items  int    `json:"items"`
	Error  string `json:"error,omitempty"`
}

func (v *Vault) load() (*file, error) {
	data, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return &file{Version: 1}, nil
	}
	if err != nil {
		return nil, err
	}
	return parse(data)
}

func parse(data []byte) (*file, error) {
	f := &file{Version: 1}
	if data == nil {
		return f, nil
	}
	if err := json.Unmarshal(data, f); err != nil {
		return nil, fmt.Errorf("vault.json is damaged: %w", err)
	}
	if f.Version != 1 {
		return nil, errors.New("vault.json was written by a newer version")
	}
	return f, nil
}

func seal(key, plain, aad []byte) ([]byte, error) {
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, c.NonceSize(), c.NonceSize()+len(plain)+c.Overhead())
	rand.Read(nonce)
	return c.Seal(nonce, nonce, plain, aad), nil
}

func unseal(key, data, aad []byte) ([]byte, error) {
	c, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, err
	}
	if len(data) < c.NonceSize() {
		return nil, errors.New("truncated data")
	}
	return c.Open(nil, data[:c.NonceSize()], data[c.NonceSize():], aad)
}

// unlock makes the data key available without asking the user.
func (v *Vault) unlock(f *file) error {
	if v.key != nil {
		return nil
	}
	switch f.Mode {
	case ModePassphrase:
		return ErrLocked
	case ModeKeyring:
		s, err := v.ring.Get(service, "vault-"+f.ID)
		if err != nil {
			return fmt.Errorf("cannot read the vault key from the system credential store: %w", err)
		}
		if v.key, err = base64.StdEncoding.DecodeString(s); err != nil || len(v.key) != 32 {
			v.key = nil
			return errors.New("the vault key in the system credential store is damaged")
		}
	}
	return nil
}

func (v *Vault) items(f *file) (map[string]string, error) {
	m := map[string]string{}
	if len(f.Data) == 0 {
		return m, nil
	}
	if err := v.unlock(f); err != nil {
		return nil, err
	}
	plain, err := unseal(v.key, f.Data, []byte("items"))
	if err != nil {
		v.key = nil // the vault was re-keyed by another window
		return nil, ErrLocked
	}
	return m, json.Unmarshal(plain, &m)
}

// Status reports whether the vault can be used.
func (v *Vault) Status() Status {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return Status{Error: err.Error(), Locked: true}
	}
	s := Status{Mode: f.Mode}
	m, err := v.items(f)
	s.Items = len(m)
	if errors.Is(err, ErrLocked) {
		s.Locked = true
	} else if err != nil {
		s.Locked, s.Error = true, err.Error()
	}
	if f.Mode == ModePassphrase && v.key == nil {
		s.Locked = true
	}
	return s
}

func derive(f *file, pass string) []byte {
	return argon2.IDKey([]byte(pass), f.Salt, f.Time, f.Memory, f.Threads, 32)
}

// Unlock opens a passphrase protected vault.
func (v *Vault) Unlock(pass string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return err
	}
	if f.Mode != ModePassphrase {
		return v.unlock(f)
	}
	if f.Memory > 4<<20 || f.Time > 100 || f.Time == 0 || f.Threads == 0 {
		return errors.New("vault.json has invalid parameters")
	}
	key, err := unseal(derive(f, pass), f.Wrapped, []byte("key"))
	if err != nil {
		return ErrPassphrase
	}
	v.key = key
	return nil
}

// Lock forgets the key and everything remembered for this run.
func (v *Vault) Lock() {
	v.mu.Lock()
	defer v.mu.Unlock()
	clear(v.key)
	v.key = nil
	clear(v.memory)
}

func (v *Vault) update(fn func(f *file) error) error {
	return store.UpdateFile(v.path, func(old []byte) ([]byte, error) {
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

func (v *Vault) reseal(f *file, m map[string]string) error {
	plain, err := json.Marshal(m)
	if err != nil {
		return err
	}
	f.Data, err = seal(v.key, plain, []byte("items"))
	return err
}

func (v *Vault) useKeyring(f *file) error {
	key := make([]byte, 32)
	rand.Read(key)
	id := store.NewID()
	if err := v.ring.Set(service, "vault-"+id, base64.StdEncoding.EncodeToString(key)); err != nil {
		return ErrSetup
	}
	*f = file{Version: 1, ID: id, Mode: ModeKeyring}
	v.key = key
	return nil
}

// SetPassphrase protects the vault with a master passphrase. The vault must be
// unlocked if it holds anything.
func (v *Vault) SetPassphrase(pass string) error {
	if len(pass) < 8 {
		return errors.New("use at least 8 characters")
	}
	return v.rekey(func(f *file) error {
		key := make([]byte, 32)
		rand.Read(key)
		*f = file{Version: 1, Mode: ModePassphrase, Time: 3, Memory: 64 << 10, Threads: 4, Salt: make([]byte, 16)}
		rand.Read(f.Salt)
		var err error
		if f.Wrapped, err = seal(derive(f, pass), key, []byte("key")); err != nil {
			return err
		}
		v.key = key
		return nil
	})
}

// UseKeyring protects the vault with the system credential store.
func (v *Vault) UseKeyring() error { return v.rekey(v.useKeyring) }

func (v *Vault) rekey(fn func(f *file) error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	var old file
	oldKey := v.key
	err := v.update(func(f *file) error {
		if err := v.unlock(f); err != nil {
			return err
		}
		m, err := v.items(f)
		if err != nil {
			return err
		}
		old, oldKey = *f, v.key
		if err := fn(f); err != nil {
			return err
		}
		return v.reseal(f, m)
	})
	if err != nil {
		v.key = oldKey
		return err
	}
	// Only drop the previous key once the new file is safely in place.
	if old.Mode == ModeKeyring {
		v.ring.Delete(service, "vault-"+old.ID)
	}
	return nil
}

// Reset deletes the vault with all stored passwords.
func (v *Vault) Reset() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if f, err := v.load(); err == nil && f.Mode == ModeKeyring {
		v.ring.Delete(service, "vault-"+f.ID)
	}
	v.key = nil
	clear(v.memory)
	if err := os.Remove(v.path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Get returns a secret.
func (v *Vault) Get(key string) (string, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if s, ok := v.memory[key]; ok {
		return s, true
	}
	f, err := v.load()
	if err != nil {
		return "", false
	}
	m, err := v.items(f)
	if err != nil {
		return "", false
	}
	s, ok := m[key]
	return s, ok
}

// Set stores a secret. On first use the system credential store is tried.
func (v *Vault) Set(key, value string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.update(func(f *file) error {
		if f.Mode == ModeNone {
			if err := v.useKeyring(f); err != nil {
				return err
			}
		}
		if err := v.unlock(f); err != nil {
			return err
		}
		m, err := v.items(f)
		if err != nil {
			return err
		}
		m[key] = value
		delete(v.memory, key)
		return v.reseal(f, m)
	})
}

// Remember keeps a secret until the program exits.
func (v *Vault) Remember(key, value string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.memory[key] = value
}

// Delete removes a secret.
func (v *Vault) Delete(key string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	delete(v.memory, key)
	f, err := v.load()
	if err != nil {
		return err
	}
	if len(f.Data) == 0 {
		return nil
	}
	m, err := v.items(f)
	if err != nil {
		return err
	}
	if _, ok := m[key]; !ok {
		return nil
	}
	return v.update(func(f *file) error {
		m, err := v.items(f)
		if err != nil {
			return err
		}
		delete(m, key)
		return v.reseal(f, m)
	})
}

// Has reports whether a secret is available without revealing it.
func (v *Vault) Has(key string) bool { _, ok := v.Get(key); return ok }
