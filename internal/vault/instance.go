package vault

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/zalando/go-keyring"
)

// One random OS credential per profile instance. The public key identifier
// never selects a credential in another directory. Both the header and the
// canonical location are authenticated when opening the outer envelope.
// Portable (U) profiles use the random ID as a salt instead, and require
// a passphrase every time. The mode itself is authenticated in both cases.
const instanceMagic = "GigaPuTTY instance key 1\n"
const instanceHeader = len(instanceMagic) + 1 + 32

type instance struct {
	ring   Keyring
	header []byte
	label  string
	key    []byte
	name   string
	preset string // of security, for the sign-in list
}

func (p *Profile) Automatic() bool     { return p != nil && p.automatic.Load() }
func (p *Profile) HasPassphrase() bool { return p != nil && !p.automatic.Load() }

func IsAutomaticProfile(dir string) bool {
	raw, err := disk.Read(filepath.Join(dir, profileFile))
	return err == nil && instanceFormat(raw) && raw[len(instanceMagic)] == 'A'
}
func LegacyProfile(dir string) bool {
	raw, err := disk.Read(filepath.Join(dir, profileFile))
	return err == nil && bytes.HasPrefix(raw, []byte(keyMagic))
}

// OpenInstance never creates a replacement for an unavailable key. A legacy
// passphrase key is bound only after authenticating its existing passphrase.
func OpenInstance(dir, pass string, create bool, ring Keyring) (*Profile, error) {
	return OpenWithVault(dir, pass, create, ring, "")
}

// OpenWithVault accepts a separate password only for importing a standalone
// vault made by older builds. It is never saved or used for the new profile.
func OpenWithVault(dir, pass string, create bool, ring Keyring, vaultPass string) (*Profile, error) {
	if ring == nil {
		ring = osKeyring{}
	}
	return openProfile(dir, pass, create, ring, vaultPass, "", false)
}

func instanceFormat(raw []byte) bool {
	return len(raw) >= instanceHeader && bytes.HasPrefix(raw, []byte(instanceMagic)) && (raw[len(instanceMagic)] == 'A' || raw[len(instanceMagic)] == 'P' || raw[len(instanceMagic)] == 'U')
}

func instanceRef(dir string, raw []byte, ring Keyring) (*instance, error) {
	if !instanceFormat(raw) {
		return nil, errProfile
	}
	if portableFormat(raw) {
		return &instance{header: raw[:instanceHeader], label: "portable"}, nil
	}
	resolved, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	resolved, err = filepath.EvalSymlinks(resolved)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		resolved = strings.ToLower(resolved)
	}
	id := raw[len(instanceMagic)+1 : instanceHeader]
	scope := sha256.Sum256(append(bytes.Clone(id), []byte(resolved)...))
	return &instance{ring: ring, header: raw[:instanceHeader], label: "profile-" + hex.EncodeToString(scope[:])}, nil
}

func (b *instance) remove() error {
	if b.portable() {
		return nil
	}
	err := b.ring.Delete(service, b.label)
	if errors.Is(err, keyring.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not remove the profile key from local key storage: %w", err)
	}
	return nil
}

func portableFormat(raw []byte) bool {
	return instanceFormat(raw) && raw[len(instanceMagic)] == 'U'
}

func (b *instance) portable() bool { return b != nil && portableFormat(b.header) }

func portableID(header []byte) string {
	return strings.ToUpper(hex.EncodeToString(header[instanceHeader-32 : instanceHeader-28]))
}

func createPortable(name string, key, salt []byte) *instance {
	header := append(append([]byte(instanceMagic), 'U'), salt...)
	return &instance{header: header, name: name, label: "portable", key: key}
}

func createInstance(dir string, auto bool, ring Keyring, name string) (*instance, error) {
	mode := byte('P')
	if auto {
		mode = 'A'
	}
	header := append(append([]byte(instanceMagic), mode), random()...)
	b, err := instanceRef(dir, header, ring)
	if err != nil {
		return nil, err
	}
	b.name = name
	b.key = random()
	value := base64.RawStdEncoding.EncodeToString(b.key)
	if err := ring.Set(service, b.label, value); err != nil {
		clear(b.key)
		return nil, fmt.Errorf("cannot protect the instance key. Unlock local key storage, choose a portable profile or use a temporary workspace: %w", err)
	}
	got, err := ring.Get(service, b.label)
	if err != nil || got != value {
		clear(b.key)
		return nil, errors.Join(errors.New("could not verify the new instance key. No profile files were converted"), b.remove())
	}
	return b, nil
}

func (b *instance) ad() []byte { return append(bytes.Clone(b.header), b.label...) }

// The chooser can authenticate the display name and the security preset without
// unwrapping the data key. Fixed padding hides the name's length even for
// one-letter names.
const nameSize, presetSize = 152, 8
const nameEnd = instanceHeader + nameSize + presetSize + 24 + 16

func (b *instance) wrap(inner []byte) ([]byte, error) {
	var padded [nameSize + presetSize]byte
	if len(b.name) > nameSize || len(b.preset) > presetSize {
		return nil, errProfile
	}
	copy(padded[:], b.name)
	copy(padded[nameSize:], b.preset)
	defer clear(padded[:])
	name, err := seal(b.key, padded[:], append(b.ad(), "/name"...))
	if err != nil {
		return nil, err
	}
	data, err := seal(b.key, inner, append(b.ad(), name...))
	if err != nil {
		return nil, err
	}
	return append(append(bytes.Clone(b.header), name...), data...), nil
}

func identify(dir string, raw []byte, ring Keyring, pass string) (*instance, error) {
	if len(raw) < nameEnd {
		return nil, errProfile
	}
	b, err := instanceRef(dir, raw, ring)
	if err != nil {
		return nil, err
	}
	if b.portable() {
		if pass == "" {
			return nil, errProfile
		}
		b.key = profileWrap(pass, b.header[instanceHeader-32:])
	} else {
		if ring == nil {
			return nil, errProfile
		}
		value, err := ring.Get(service, b.label)
		if err != nil {
			return nil, errors.New("instance key unavailable. Use the original folder and sign-in on the computer where this profile was created. Check that local key storage is unlocked")
		}
		b.key, err = base64.RawStdEncoding.DecodeString(value)
		if err != nil || len(b.key) != 32 {
			clear(b.key)
			return nil, errNoStore
		}
	}
	name, err := unseal(b.key, raw[instanceHeader:nameEnd], append(b.ad(), "/name"...))
	if err != nil {
		clear(b.key)
		return nil, errProfile
	}
	defer clear(name)
	b.name = string(bytes.TrimRight(name[:nameSize], "\x00"))
	b.preset = string(bytes.TrimRight(name[nameSize:], "\x00"))
	return b, nil
}

func openInstanceKey(dir string, raw []byte, ring Keyring, pass string) (*instance, []byte, error) {
	b, err := identify(dir, raw, ring, pass)
	if err != nil {
		return nil, nil, err
	}
	inner, err := unseal(b.key, raw[nameEnd:], append(b.ad(), raw[instanceHeader:nameEnd]...))
	if err != nil || len(inner) < 2 || len(inner) > 8192 {
		clear(b.key)
		clear(inner)
		return nil, nil, errors.New("profile.key is damaged or does not belong to this instance")
	}
	return b, inner, nil
}

// Automatic mode stores the private key inside the instance envelope. The optional app passphrase adds the original Argon2id envelope.
func (b *instance) automatic() bool { return b != nil && b.header[len(instanceMagic)] == 'A' }

func encodedProfile(b *instance, secret, key, salt []byte, state byte) ([]byte, error) {
	if b == nil {
		return wrapProfile(secret, key, salt, state)
	}
	var inner []byte
	if b.automatic() || b.portable() {
		inner = append([]byte{state}, secret...)
	} else {
		var err error
		inner, err = wrapProfile(secret, key, salt, state)
		if err != nil {
			return nil, err
		}
	}
	defer clear(inner)
	return b.wrap(inner)
}
