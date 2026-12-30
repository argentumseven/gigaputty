package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Security is local to a profile. Keep it out of settings sync, desktop
// presets, session imports and the RPC surface. The backend snapshots it
// before starting workers, so no old listener can survive a policy change.
type Security struct {
	Mode     string   `json:"mode"`
	Off      []string `json:"off,omitempty"`
	Volatile bool     `json:"volatile,omitempty"`
}

const (
	DefaultSecurity    = "default"
	CustomSecurity     = "custom"
	StrictSecurity     = "stig"
	StrictRequirements = "STIG hardening needs an encrypted profile and a master passphrase of at least 15 characters with uppercase, lowercase, a number and a symbol."
)

func (s Security) Strict() bool { return s.Mode == StrictSecurity }

func (s Security) keyPassphrase(passphrase string) error {
	if s.Strict() && !vault.StrongEnough(passphrase) {
		return errors.New("STIG hardening requires a key passphrase of at least 15 characters with uppercase, lowercase, a number and a symbol")
	}
	return nil
}

func (s Security) normalized(profile *vault.Profile) (Security, error) {
	switch s.Mode {
	case DefaultSecurity:
		return Security{Mode: DefaultSecurity}, nil
	case StrictSecurity:
		if !profile.StrongPassphrase() {
			return Security{}, errors.New(StrictRequirements)
		}
		s = Security{Mode: StrictSecurity, Volatile: true}
		for id := range policy.Names {
			s.Off = append(s.Off, id)
		}
	case CustomSecurity:
		s.Off = slices.Clone(s.Off)
		for _, id := range s.Off {
			if _, ok := policy.Names[id]; !ok {
				return Security{}, fmt.Errorf("unknown security restriction %q", id)
			}
		}
		if s.Volatile {
			s.Off = append(s.Off, "savedPasswords", "commandHistory")
		}
	default:
		return Security{}, errors.New("unknown security profile")
	}
	slices.Sort(s.Off)
	s.Off = slices.Compact(s.Off)
	return s, nil
}

func (a *App) loadSecurity() error {
	s := Security{Mode: DefaultSecurity}
	raw, err := a.store.Profile.Read(filepath.Join(a.store.Dir, "security.json"))
	if err == nil {
		defer clear(raw)
		s = Security{}
		if err = json.Unmarshal(raw, &s); err != nil {
			return fmt.Errorf("cannot read the security profile: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if a.security, err = s.normalized(a.store.Profile); err != nil {
		return err
	}
	// Only the list goes by this copy. It is put right here if it is missing.
	_ = a.store.Profile.ShowPreset(a.security.Mode)
	return nil
}

// ExportUser is a local desktop action. Never expose whole-profile transfers
// to scripts, the terminal or the RPC API.
func ExportUser(a *App, parent, pass string) (string, error) {
	if err := a.requireOpen(); err != nil {
		return "", err
	}
	for _, feature := range []string{"savedPasswords", "commandHistory"} {
		if err := a.allowed(feature); err != nil {
			return "", err
		}
	}
	return a.store.Profile.ExportUser(parent, pass, history.Transfer)
}

func SecurityProfile(a *App) Security {
	if a == nil {
		return Security{Mode: DefaultSecurity}
	}
	s := a.security
	s.Off = slices.Clone(s.Off)
	return s
}

func SaveSecurity(a *App, s Security) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return s.save(a.store.Profile, a.store.Dir)
}

// StartSecurity gives a new profile its preset, before anything uses it.
func StartSecurity(p *vault.Profile, s Security) error { return s.save(p, p.Directory()) }

func (s Security) save(p *vault.Profile, dir string) error {
	s, err := s.normalized(p)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if err := p.Write(filepath.Join(dir, "security.json"), raw); err != nil {
		return err
	}
	return p.ShowPreset(s.Mode)
}

func (s Security) check(id string) error {
	if slices.Contains(s.Off, id) {
		return fmt.Errorf("%s is disabled by the %s security profile", policy.Names[id], s.Mode)
	}
	return nil
}

func (a *App) effectivePolicy() policy.Policy {
	p := a.admin
	if len(a.security.Off) > 0 {
		p.Off = append(slices.Clone(p.Off), a.security.Off...)
		slices.Sort(p.Off)
		p.Off = slices.Compact(p.Off)
	}
	return p
}

// MachineRestrictions also answers before a profile is open.
func MachineRestrictions(a *App) []string {
	if a == nil {
		return policy.Load().Off
	}
	return slices.Clone(a.admin.Off)
}

func copyStrictFields(to *model.Settings, from model.Settings) {
	to.VaultLockMin, to.RestoreTabs, to.PasteGuard = from.VaultLockMin, from.RestoreTabs, from.PasteGuard
	to.CopyOnSelect, to.RightClick, to.MiddleClick = from.CopyOnSelect, from.RightClick, from.MiddleClick
	to.PasteEnter = from.PasteEnter
	to.Terminal.Commands, to.Logging.Auto = from.Terminal.Commands, from.Logging.Auto
	to.ConfirmClose, to.Algorithms, to.Authorities.NeedList = from.ConfirmClose, from.Algorithms, from.Authorities.NeedList
}

func (s Security) Settings(v model.Settings) model.Settings {
	if s.Strict() {
		v.VaultLockMin, v.RestoreTabs, v.PasteGuard = 10, false, "always"
		v.CopyOnSelect, v.RightClick, v.MiddleClick = false, "menu", "none"
		v.PasteEnter = false
		v.Terminal.Commands, v.Logging.Auto = keepOff, "off"
		v.ConfirmClose, v.Algorithms, v.Authorities.NeedList = true, "modern", true
	}
	return v
}

var errWorkspaceLocked = errors.New("unlock GigaPuTTY before using this workspace")

func (a *App) requireOpen() error {
	if a != nil && a.vault != nil && a.vault.Profile.ScreenLocked() {
		return errWorkspaceLocked
	}
	return nil
}

// LockWorkspace is called on the first locked frame and independently
// when the window is minimized. Defer reconnection until the user returns.
func LockWorkspace(a *App) {
	if a == nil {
		return
	}
	a.purge.Lock()
	defer a.purge.Unlock()
	epoch := a.vault.Profile.LockEpoch()
	if epoch == 0 || a.purged == epoch {
		return
	}
	a.purged = epoch
	a.lockVault()
	a.names.Clear()
	a.mu.Lock()
	for _, t := range a.tabs {
		t.supplied.Clear()
	}
	for _, j := range a.jobs {
		if j.cancel != nil && j.Kind != "transfer" {
			j.cancel()
		}
	}
	a.mu.Unlock()
	a.shell.Emit("workspaceLocked", nil)
}

// idleEnd is when the idle timer ended the profile, with how many connections.
type idleEnd struct {
	once sync.Once
	at   time.Time
	open int
}

// IdleEnd is asked before anything is closed. The window and the watcher below
// both notice the end, in any order, and a minimized window much later.
func IdleEnd(a *App) (at time.Time, open int) {
	a.idle.once.Do(func() { a.idle.at, a.idle.open = time.Now(), OpenCount(a) })
	return a.idle.at, a.idle.open
}

// Minimized windows may receive no frames for hours. Enforce hardening
// independently of drawing and close the old backend before a fresh login.
func (a *App) watchWorkspace() {
	timer := time.NewTicker(time.Second)
	defer timer.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-timer.C:
			if a.vault.Profile.ScreenLocked() {
				ends := a.security.Strict() || a.vault.Profile.IdleSignOut()
				if ends {
					IdleEnd(a)
					// Cancel the backend immediately. Clearing the credential
					// caches and scrubbing memory can take several seconds.
					a.stop()
				}
				LockWorkspace(a)
				if ends {
					a.Shutdown()
					a.vault.Profile.Close()
					return
				}
			}
		}
	}
}
