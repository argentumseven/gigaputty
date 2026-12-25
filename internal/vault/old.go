package vault

import (
	"encoding/json"

	"golang.org/x/crypto/argon2"
)

// upgrade reads a vault of the first format, which had one block for all
// passwords and did not seal its parameters, and writes it anew.
func (v *Vault) upgrade(f *file, pass string) error {
	var key []byte
	var err error
	if f.Mode == ModePassphrase {
		var k []byte
		apart(func() { k = argon2.IDKey([]byte(pass), f.Salt, f.Time, f.Memory, f.Threads, 32) })
		defer clear(k)
		if key, err = unseal(k, f.Wrapped, []byte("key")); err != nil {
			return ErrPassphrase
		}
	} else if key, err = v.fromStore(f); err != nil {
		return err
	}
	defer clear(key)
	next := random()
	defer clear(next)
	return v.swap(Protection{Passphrase: pass}, f.Mode == ModePassphrase && !Rate(pass).OK, next, func(f *file) (map[string][]byte, error) {
		list := map[string][]byte{}
		if len(f.Data) == 0 {
			return list, nil
		}
		plain, err := unseal(key, f.Data, []byte("items"))
		if err != nil {
			return nil, errDamaged
		}
		defer clear(plain)
		var old map[string]string
		if err := json.Unmarshal(plain, &old); err != nil {
			return nil, err
		}
		for name, value := range old {
			if list[name], err = sealEntry(next, name, value); err != nil {
				return nil, err
			}
		}
		return list, nil
	})
}
