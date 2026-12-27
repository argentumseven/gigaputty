package vault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// During upgrades verify the old vault before writing profile.key. Preserve
// encrypted entries, replace only their key wrapper and authenticate the
// list against its new header. Never stage a readable copy on disk.
type previousVault struct {
	v    *Vault
	raw  []byte
	f    *file
	list map[string][]byte
}

func PreviousVault(dir string) (needsPass bool) {
	v := Open(filepath.Join(dir, "vault.json"), nil)
	f, err := v.load()
	return err == nil && f.Mode == ModePassphrase
}

func readPreviousVault(dir, pass string, ring Keyring) (*previousVault, error) {
	path := filepath.Join(dir, "vault.json")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("vault.json must be a regular file")
	}
	raw, err := disk.Read(path)
	if err != nil {
		return nil, err
	}
	if sealedData(raw) {
		return nil, nil
	}
	f, err := parse(raw)
	if err != nil {
		return nil, err
	}
	if f.Mode == ModeNone {
		return nil, nil
	}
	if f.Version != version || f.Mode == ModeProfile {
		return nil, errSeparate
	}
	v := Open(path, ring)
	if err := v.open(f, pass); err != nil {
		return nil, fmt.Errorf("cannot unlock the previous password vault: %w", err)
	}
	list, err := f.list(v.key.bytes())
	if err != nil {
		v.Lock()
		return nil, err
	}
	return &previousVault{v, raw, f, list}, nil
}

func (old *previousVault) bind(p *Profile) error {
	key := old.v.key.bytes()
	next := file{Version: profileVaultVersion, Mode: ModeProfile}
	var err error
	next.Wrapped, err = p.encrypt(vaultKeyLabel, key)
	if err != nil {
		return err
	}
	if err := next.setList(key, old.list); err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	defer clear(raw)
	err = disk.Update(old.v.path, func(before []byte) ([]byte, error) {
		if !bytes.Equal(before, old.raw) {
			return nil, errors.New("password vault changed. Retry setup")
		}
		return p.encrypt(p.label(old.v.path), raw)
	})
	if err != nil {
		return err
	}
	if old.f.Mode == ModeKeyring || old.f.Bound {
		return old.v.removeKey(old.f.ID)
	}
	return nil
}
