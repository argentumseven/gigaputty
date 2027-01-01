package vault

import (
	"bytes"
	"errors"
	"fmt"
)

// Edit changes related entries together. Empty values delete, nil leaves an
// entry alone. Copies keep temporary entries temporary. commit must only
// update configuration and must never call the vault or prompt the user.
func (v *Vault) Edit(values map[string]*string, copies map[string]string, temporary bool, commit func() error) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	f, err := v.load()
	if err != nil {
		return err
	}
	diskValues := map[string][]byte{}
	if f.Mode != ModeNone {
		diskValues, err = v.entries(f)
		if err != nil {
			return err
		}
	}
	mem, changes := map[string][]byte{}, map[string][]byte{}
	stage := func(k, val string, once bool) error {
		if once {
			if v.once == nil {
				v.once = hide(random())
			}
			encrypted, err := sealEntry(v.once.bytes(), k, val)
			if err != nil {
				return err
			}
			mem[k] = encrypted
			return nil
		}
		if v.forbidden != nil {
			return v.forbidden
		}
		if f.Mode == ModeNone {
			return ErrSetup
		}
		encrypted, err := sealEntry(v.key.bytes(), k, val)
		if err != nil {
			return err
		}
		changes[k] = encrypted
		mem[k] = nil
		return nil
	}
	for dest, src := range copies {
		if src == dest {
			continue
		}
		data, once := v.memory[src]
		var value string
		if once {
			value, err = openEntry(v.once.bytes(), src, data)
		} else if diskValues[src] != nil {
			value, err = openEntry(v.key.bytes(), src, diskValues[src])
		} else {
			continue
		}
		if err != nil {
			return err
		}
		if err := stage(dest, value, once); err != nil {
			return err
		}
	}
	for k, p := range values {
		if p == nil {
			continue
		}
		if *p == "" {
			mem[k] = nil
			if diskValues[k] != nil {
				changes[k] = nil
			}
			continue
		}
		if err := stage(k, *p, temporary); err != nil {
			return err
		}
	}
	// Compare only the sealed entries being changed so another window's
	// unrelated updates survive a failed configuration write.
	apply := func(before, after map[string][]byte, ours bool) error {
		if len(changes) == 0 {
			return nil
		}
		return v.change(func(m map[string][]byte) error {
			for k := range changes {
				if !ours && !bytes.Equal(m[k], before[k]) {
					return errors.New("vault changed in another window, reload before retrying")
				}
				if after[k] == nil {
					delete(m, k)
				} else {
					m[k] = after[k]
				}
			}
			return nil
		})
	}
	// commit can give a session another address. Another window must never see
	// a secret next to an address that it is not for, so what changes is out of
	// the vault until both are written.
	if err := apply(diskValues, nil, false); err != nil {
		return err
	}
	if err := commit(); err != nil {
		if undo := apply(nil, diskValues, false); undo != nil {
			return errors.Join(err, fmt.Errorf("vault rollback failed, review saved secrets: %w", undo))
		}
		return err
	}
	if err := apply(nil, changes, true); err != nil {
		return fmt.Errorf("the change is saved without its secrets, enter them again: %w", err)
	}
	for k, b := range mem {
		if b == nil {
			delete(v.memory, k)
		} else {
			v.memory[k] = b
		}
	}
	return nil
}
