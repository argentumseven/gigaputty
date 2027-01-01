package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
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
	if s.a.requireOpen() != nil {
		return "", false
	}
	if s.got != nil {
		if v, ok := s.got.Load(key); ok {
			return v.(string), true
		}
	}
	v, ok, err := s.Vault.Lookup(key)
	if errors.Is(err, vault.ErrLocked) {
		if s.a.noUnlock.Load() {
			return "", false
		}
		if err = s.a.openVault(s.a.ctx, s.tab); err != nil {
			s.a.noUnlock.Store(true)
		} else {
			v, ok, err = s.Vault.Lookup(key)
		}
	}
	if err != nil && !errors.Is(err, transport.ErrCanceled) {
		(&prompter{a: s.a, tab: s.tab}).note(fmt.Errorf("cannot read a saved credential: %w", err))
	}
	return v, ok
}

var (
	errSessionMoved = errors.New("This session or its jump host was changed while it was connecting. Connect again to use the new settings")
	errOtherServer  = errors.New("the address or sign-in of this session has changed since it connected")
)

// origin is what the saved sessions of a connection were when it began. The
// passwords of a session follow it to another address. A connection to the
// former one must not read them any more, and must not save its own there.
type origin struct {
	a    *App
	stop func(error) // ends the attempt, nil when there is none

	mu   sync.Mutex
	list map[string]model.Session
}

func (a *App) origin(stop func(error), sessions ...*model.Session) *origin {
	o := &origin{a: a, stop: stop, list: map[string]model.Session{}}
	for _, s := range sessions {
		o.add(s)
	}
	return o
}

// add has to come before a shared login is filled in. One that is not saved
// has its passwords under its address, so it needs no check.
func (o *origin) add(s *model.Session) {
	if s.ID == "" {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, ok := o.list[s.ID]; !ok {
		o.list[s.ID] = *s
	}
}

// moved tells whether one of them leads to another server or account by now.
func (o *origin) moved(now []model.Session) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.ContainsFunc(now, func(s model.Session) bool {
		was, ok := o.list[s.ID]
		return ok && !sameTarget(&was, &s)
	})
}

// check compares with what is saved now. Without that nothing is safe to send.
func (o *origin) check() error {
	tree, err := o.a.store.Sessions()
	if err == nil && o.moved(tree.Sessions) {
		if err = errOtherServer; o.stop != nil {
			err = errSessionMoved
		}
	}
	if err != nil && o.stop != nil {
		o.stop(err)
	}
	return err
}

// sameTarget tells whether two states of a session sign in to the same account
// of the same server on the same way. The same address behind another jump host
// can be another server.
func sameTarget(was, now *model.Session) bool {
	x := *was
	if x.Username == "" { // given while connecting, and perhaps saved by that
		x.Username = now.Username
	}
	return store.Covers(now, &x) && was.CredentialID == now.CredentialID && was.Proxy == now.Proxy && slices.Equal(was.SSH.Jump, now.SSH.Jump)
}

// boundSecrets are those of the servers that a connection was made for.
type boundSecrets struct {
	secrets
	from *origin
}

// Get reads first and checks then. An edit holds the vault until the session is
// saved as well, so whoever reads a new password also sees the new address.
// Without a saved one the user would be asked, and not for the former server.
func (s boundSecrets) Get(key string) (string, bool) {
	v, ok := s.secrets.Get(key)
	if s.from.check() != nil {
		return "", false
	}
	return v, ok
}

func (s boundSecrets) Set(key, value string) error {
	return s.a.keepIf(s.a.ctx, s.tab, key, value, s.from.check)
}

func (s boundSecrets) Remember(key, value string) { _ = s.a.vault.RememberIf(key, value, s.from.check) }

func (s boundSecrets) Delete(key string) error {
	return s.a.vault.Edit(removeSecrets(key), nil, false, s.from.check)
}

// keep stores a password. A vault that is locked, or that needs a passphrase
// because the system has no place for its key, asks for it. When the user does
// not want to save it after all, or must not, it is good until the program ends.
func (a *App) keep(ctx context.Context, tab, key, value string) error {
	return a.keepIf(ctx, tab, key, value, nil)
}

// keepIf lets check, if there is one, refuse it at the last moment.
func (a *App) keepIf(ctx context.Context, tab, key, value string, check func() error) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	forNow := func(why string) error {
		if err := a.vault.RememberIf(key, value, check); err != nil {
			return err
		}
		a.shell.Emit("notice", map[string]any{"tab": tab, "text": why + ". It is used until the program ends"})
		return nil
	}
	if a.allowed("savedPasswords") != nil {
		return forNow("Saving passwords is disabled by policy")
	}
	for {
		err := a.vault.SetIf(key, value, check)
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
		if s.Mode == vault.ModeNone && a.vault.Profile != nil {
			if err := a.vault.InitProfile(); err != nil {
				return err
			}
		} else if s.Mode == vault.ModeNone {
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
	a.exchange.clear()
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
		t.typedIn.Clear()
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
	// The desktop locks the workspace and saved passwords together.
	if a.vault.Profile != nil {
		return
	}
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

// editSecrets never infers absence from Has on a locked vault.
func (a *App) editSecrets(values map[string]*string, copies map[string]string, commit func() error) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	for k, v := range values {
		if v == nil {
			delete(values, k)
		}
	}
	if len(values)+len(copies) == 0 {
		return commit()
	}
	once := a.allowed("savedPasswords") != nil
	for {
		err := a.vault.Edit(values, copies, once, commit)
		if !errors.Is(err, vault.ErrLocked) && !errors.Is(err, vault.ErrSetup) {
			if err == nil && once {
				for _, v := range values {
					if *v != "" {
						a.shell.Emit("notice", map[string]any{"text": "The password is only kept in memory until the vault locks or the program closes."})
						break
					}
				}
			}
			return err
		}
		if err := a.openVaultFor(a.ctx, "", "Unlock the vault to update the associated credentials."); err != nil {
			if errors.Is(err, errNotSaved) && a.vault.Status().Mode == vault.ModeNone {
				once = true
				continue
			}
			return err
		}
	}
}

func removeSecrets(keys ...string) map[string]*string {
	m := map[string]*string{}
	for _, k := range keys {
		m[k] = new(string)
	}
	return m
}

// A one-off login cannot overwrite even a remembered credential shared by
// another tab. Explicit values take precedence over a named shared login.
type temporarySecrets struct {
	t        *Tab
	fallback secrets
}

func (t *Tab) tabSecrets() transport.Secrets {
	s := secrets{t.app.vault, t.app, t.ID, &t.got}
	if t.temporary {
		return temporarySecrets{t, s}
	}
	t.mu.Lock()
	now := t.session
	t.mu.Unlock()
	return boundSecrets{s, t.app.origin(nil, &now)}
}
func (s temporarySecrets) Get(k string) (string, bool) {
	if s.t.app.requireOpen() != nil {
		return "", false
	}
	if v, ok := s.t.supplied.Load(k); ok {
		return v.(string), v != ""
	}
	if strings.HasPrefix(k, "cred:") || strings.HasPrefix(k, "key:") {
		return s.fallback.Get(k)
	}
	return "", false
}
func (s temporarySecrets) Set(k, v string) error { s.Remember(k, v); return nil }
func (s temporarySecrets) Remember(k, v string) {
	if s.t.app.requireOpen() != nil {
		return
	}
	s.t.mu.Lock()
	defer s.t.mu.Unlock()
	if !s.t.closed {
		s.t.supplied.Store(k, v)
	}
}
func (s temporarySecrets) Delete(k string) error { s.Remember(k, ""); return nil }
