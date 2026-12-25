package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/transport"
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
// because the system has no place for its key, asks for it. When the user does
// not want to save it after all, or must not, it is good until the program ends.
func (a *App) keep(ctx context.Context, tab, key, value string) error {
	forNow := func(why string) error {
		a.vault.Remember(key, value)
		a.shell.Emit("notice", map[string]any{"tab": tab, "text": why + ". It is used until the program ends"})
		return nil
	}
	if a.allowed("savedPasswords") != nil {
		return forNow("The password is not saved, because the administrator of this computer has turned that off")
	}
	for {
		err := a.vault.Set(key, value)
		if !errors.Is(err, vault.ErrSetup) && !errors.Is(err, vault.ErrLocked) {
			return err
		}
		switch err := a.openVault(ctx, tab); {
		case errors.Is(err, errNotSaved):
			return forNow("The password is not saved")
		case errors.Is(err, transport.ErrCanceled):
			return err
		case err != nil:
			return fmt.Errorf("the password was not saved: %w", err)
		}
	}
}

var errNotSaved = errors.New("not saved")

func (a *App) openVault(ctx context.Context, tab string) error { return a.openVaultFor(ctx, tab, "") }

// openVaultFor says what it is for, when that is not a password.
func (a *App) openVaultFor(ctx context.Context, tab, why string) error {
	a.vaultAsk.Lock()
	defer a.vaultAsk.Unlock()
	problem := ""
	for {
		s := a.vault.Status()
		if s.Mode != vault.ModeNone && !s.Locked {
			return nil // answered in the meantime
		}
		if s.Error != "" {
			return errors.New(s.Error)
		}
		var err error
		if s.Mode == vault.ModeNone {
			var p struct {
				vault.Protection
				No bool `json:"no"` // do not save it
			}
			if err := a.ask(ctx, tab, "vault-new", map[string]any{"problem": problem, "why": why}, &p); err != nil {
				return err
			}
			if p.No {
				return errNotSaved
			}
			err = a.vault.Protect("", p.Protection)
		} else {
			var pass string
			if err := a.ask(ctx, tab, "vault", map[string]any{"problem": problem, "why": why}, &pass); err != nil {
				return err
			}
			err = a.vault.Unlock(pass)
		}
		if err == nil {
			a.touch()
			a.noUnlock.Store(false)
			return a.changed("vault", nil)
		}
		problem = err.Error()
	}
}

// lockVault locks the vault and forgets every password and token that was
// read from it or fetched with it. Open connections stay.
func (a *App) lockVault() {
	a.locks.Add(1)
	a.vault.Lock()
	a.noUnlock.Store(false)
	a.links.got.Clear()
	a.links.mu.Lock()
	clear(a.links.open)
	clear(a.links.logins)
	a.links.mu.Unlock()
	a.mu.Lock()
	for _, t := range a.tabs {
		t.got.Clear()
	}
	a.mu.Unlock()
	vault.Scrub()
}

// Active tells that the user is doing something here, so that the vault stays
// open. When the computer has slept in between it is locked first.
func (a *App) Active() {
	a.lockIfIdle(wallClock())
	a.touch()
}

func (a *App) touch() { a.active.Store(wallClock()) }

// wallClock goes on while the computer sleeps, which the clock for durations
// may not.
func wallClock() int64 { return time.Now().Unix() }

// lockWhenIdle locks the vault when nobody has used the program for a while.
func (a *App) lockWhenIdle() {
	t := time.NewTicker(idleCheck)
	defer t.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-t.C:
			a.lockIfIdle(wallClock())
		}
	}
}

const idleCheck = 5 * time.Second

func (a *App) lockIfIdle(now int64) {
	idle := now - a.active.Load()
	if idle >= 0 && idle < 60 {
		return
	}
	// A clock that was set back must not keep the vault open.
	minutes := a.settings().VaultLockMin
	if minutes <= 0 || idle >= 0 && idle < int64(minutes)*60 {
		return
	}
	if s := a.vault.Status(); s.Mode == vault.ModePassphrase && !s.Locked {
		a.lockVault()
		a.changed("vault", nil)
	}
	a.touch()
}
