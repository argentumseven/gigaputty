package app

import (
	"context"
	"errors"
	"sync"

	"github.com/argentumseven/gigaputty/internal/vault"
)

// secrets is the vault as a connection sees it. It asks for the passphrase when
// that is needed.
type secrets struct {
	*vault.Vault
	a   *App
	tab string
	got *sync.Map // passwords that are not kept, by key
}

func (s secrets) Set(key, value string) error { return s.a.keep(s.a.ctx, s.tab, key, value) }

func (s secrets) Get(key string) (string, bool) {
	if s.got != nil {
		if v, ok := s.got.Load(key); ok {
			return v.(string), true
		}
	}
	v, ok := s.Vault.Get(key)
	if ok || s.a.noUnlock.Load() {
		return v, ok
	}
	if st := s.Status(); st.Mode != vault.ModePassphrase || !st.Locked {
		return v, ok
	}
	if s.a.openVault(s.a.ctx, s.tab) != nil {
		s.a.noUnlock.Store(true) // once is enough until it is locked again
		return "", false
	}
	return s.Vault.Get(key)
}

// keep stores a password. A vault that is locked, or that needs a passphrase
// because the system has no place for its key, asks for it.
func (a *App) keep(ctx context.Context, tab, key, value string) error {
	for {
		err := a.vault.Set(key, value)
		if !errors.Is(err, vault.ErrSetup) && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		if a.openVault(ctx, tab) != nil {
			return errors.New("the password was not saved")
		}
	}
}

func (a *App) openVault(ctx context.Context, tab string) error {
	a.vaultAsk.Lock()
	defer a.vaultAsk.Unlock()
	problem := ""
	for {
		s := a.vault.Status()
		if s.Mode == vault.ModePassphrase && !s.Locked {
			return nil // answered in the meantime
		}
		first := s.Mode != vault.ModePassphrase
		var pass string
		if err := a.ask(ctx, tab, "vault", map[string]any{"new": first, "problem": problem}, &pass); err != nil {
			return err
		}
		open := a.vault.Unlock
		if first {
			open = a.vault.SetPassphrase
		}
		err := open(pass)
		if err == nil {
			a.noUnlock.Store(false)
			return a.changed("vault", nil)
		}
		problem = err.Error()
	}
}
