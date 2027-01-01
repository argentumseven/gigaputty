package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/importer"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/otp"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// SaveSettings stores the global settings and applies them to open tabs.
func (a *App) SaveSettings(s model.Settings) error {
	return a.ChangeSettings(a.settings(), s)
}

// ChangeSettings refuses to overwrite newer settings from another window.
func (a *App) ChangeSettings(previous, s model.Settings) error {
	if a.security.Strict() {
		stored, err := a.store.Settings()
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(previous, a.security.Settings(stored)) {
			return errors.New("settings changed. Review the refreshed settings")
		}
		previous = stored
		// The preset overrides personal preferences for its lifetime only.
		copyStrictFields(&s, stored)
	}
	days := previous.KeepLogDays
	err := a.changed("settings", a.store.ChangeSettings(previous, s))
	if err != nil {
		return err
	}
	a.refresh()
	if s.KeepLogDays > 0 && s.KeepLogDays != days {
		a.tidy(time.Now())
	}
	return err
}

// Passwords travel separately from the session, so that they never end up in
// sessions.json. nil leaves a password as it is, "" removes it.
type Passwords struct {
	Login  *string `json:"login,omitempty"`
	Enable *string `json:"enable,omitempty"`
	Proxy  *string `json:"proxy,omitempty"`
	Code   *string `json:"code,omitempty"` // secret for one-time codes
}

func passwordChanges(s *model.Session, p Passwords) map[string]*string {
	return map[string]*string{transport.PasswordKey(s): p.Login, transport.EnableKey(s): p.Enable, transport.ProxyKey(s): p.Proxy, transport.CodeKey(s): p.Code}
}

// SaveSession adds or replaces a session.
func (a *App) SaveSession(s model.Session, p Passwords) (model.Session, error) {
	if err := checkSession(&s); err != nil {
		return s, err
	}
	// The passwords come first. When they cannot be kept nothing is saved, and
	// the user can try again.
	a.configMu.Lock()
	defer a.configMu.Unlock()
	loose := s
	s.ID = or(s.ID, store.NewID())
	if p.Code != nil && *p.Code != "" {
		if _, err := otp.Parse(*p.Code); err != nil {
			return s, err
		}
	}
	changes := passwordChanges(&s, p)
	if s.CredentialID != "" {
		// A shared login supersedes any password and OTP owned by the session.
		changes["session:"+s.ID+":password"] = new(string)
		changes["session:"+s.ID+":totp"] = new(string)
	}
	var saved []model.Session
	err := a.editSecrets(changes, nil, func() error {
		var err error
		saved, err = a.store.SaveSessions(s)
		return err
	})
	if err != nil {
		return s, err
	}
	if loose.ID == "" {
		a.adopt(&loose, &saved[0])
	}
	a.changed("sessions", nil)
	a.refresh()
	return saved[0], nil
}

// adopt makes the open tabs of an address belong to the session that it is
// saved as.
func (a *App) adopt(loose, saved *model.Session) {
	if loose.Protocol == model.ProtoLocal || loose.Protocol == model.ProtoKube {
		return
	}
	a.mu.Lock()
	tabs := slices.Collect(maps.Values(a.tabs))
	a.mu.Unlock()
	for _, t := range tabs {
		t.mu.Lock()
		if !t.temporary && t.session.ID == "" && store.Covers(loose, &t.session) {
			// Adoption links history to the saved ID without changing a live identity.
			t.session.ID = saved.ID
		}
		t.mu.Unlock()
	}
	if err := a.store.Adopt(loose, saved); err != nil {
		a.shell.Emit("notice", map[string]any{"text": "Session saved, but recent connections could not be updated: " + err.Error()})
	}
}

// ForgetRecent takes connections off the list of those that were made last.
func (a *App) ForgetRecent(list []model.Session) error {
	for i := range list {
		if err := a.store.Forget(&list[i]); err != nil {
			return a.changed("recent", err)
		}
	}
	return a.changed("recent", nil)
}

func checkSession(s *model.Session) error {
	s.NormalizeDeviceLabels()
	s.Host, s.Name = strings.TrimSpace(s.Host), strings.TrimSpace(s.Name)
	if s.Name == "" {
		s.Name = or(s.Host, or(s.Serial.Device, or(s.Local.Command, "Local shell")))
	}
	if err := model.CheckCriticality(s.Criticality); err != nil {
		return err
	}
	if err := s.CheckPorts(); err != nil {
		return err
	}
	for i, l := range s.LoginSteps {
		if _, err := rx.Compile(l.Expect, false); err != nil {
			return errors.New("sign-in step " + itoa(i+1) + ": " + err.Error())
		}
		if _, err := macro.ParseLogin(l.Send, func(string) (string, bool) { return "", true }); err != nil {
			return errors.New("sign-in step " + itoa(i+1) + ": " + err.Error())
		}
	}
	return nil
}

// HasPassword reports which passwords of a session are stored.
func (a *App) HasPassword(s model.Session) map[string]bool {
	return map[string]bool{"login": a.vault.Has(transport.PasswordKey(&s)), "enable": a.vault.Has(transport.EnableKey(&s)), "proxy": a.vault.Has(transport.ProxyKey(&s)), "code": a.vault.Has(transport.CodeKey(&s))}
}

// CodePreview shows what a secret for one-time codes makes, to compare it with
// another device.
type CodePreview struct {
	Code   string `json:"code"`
	Until  int64  `json:"until"` // Unix seconds
	Name   string `json:"name,omitempty"`
	Issuer string `json:"issuer,omitempty"`
}

// TryCode reads a secret, or a whole otpauth:// address, before it is saved.
func (a *App) TryCode(secret string) (CodePreview, error) {
	k, err := otp.Parse(secret)
	if err != nil {
		return CodePreview{}, err
	}
	c := k.At(time.Now())
	return CodePreview{Code: c.Text, Until: c.Until.Unix(), Name: k.User, Issuer: k.Issuer}, nil
}

// Certificates lists those of the Windows store that can sign in.
func (a *App) Certificates() ([]transport.StoreCertificate, error) {
	return transport.StoreCertificates()
}

// SessionPatch changes several sessions at once; nil fields stay.
type SessionPatch struct {
	Folder       *string                 `json:"folder,omitempty"`
	Username     *string                 `json:"username,omitempty"`
	CredentialID *string                 `json:"credentialId,omitempty"`
	Production   *bool                   `json:"production,omitempty"`
	Color        *string                 `json:"color,omitempty"`
	Criticality  *int                    `json:"criticality,omitempty"`
	ButtonBar    *string                 `json:"buttonBar,omitempty"`
	Algorithms   *string                 `json:"algorithms,omitempty"`
	Highlight    *model.HighlightOptions `json:"highlight,omitempty"`
	AutoLog      *string                 `json:"autoLog,omitempty"`
}

// EditSessions applies a patch to sessions.
func (a *App) EditSessions(ids []string, p SessionPatch) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	set := func(dst, v *string) {
		if v != nil {
			*dst = *v
		}
	}
	if p.Criticality != nil {
		if err := model.CheckCriticality(*p.Criticality); err != nil {
			return err
		}
	}
	changes := map[string]*string{}
	if p.CredentialID != nil && *p.CredentialID != "" {
		for _, id := range ids {
			changes["session:"+id+":password"] = new(string)
			changes["session:"+id+":totp"] = new(string)
		}
	}
	err := a.editSecrets(changes, nil, func() error {
		return a.store.EditSessions(ids, func(s *model.Session) {
			set(&s.Folder, p.Folder)
			set(&s.Username, p.Username)
			set(&s.CredentialID, p.CredentialID)
			set(&s.ButtonBar, p.ButtonBar)
			set(&s.Color, p.Color)
			set(&s.SSH.Algorithms, p.Algorithms)
			set(&s.Logging.Auto, p.AutoLog)
			if p.Production != nil && s.HasDevice() {
				s.Production = *p.Production
			}
			if p.Criticality != nil && s.HasDevice() {
				s.Criticality = *p.Criticality
			}
			if p.Highlight != nil {
				s.Highlight = *p.Highlight
			}
		})
	})
	a.changed("sessions", err)
	a.refresh()
	return err
}

// DuplicateSession copies a session including its passwords.
func (a *App) DuplicateSession(id string) (model.Session, error) {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	s, err := a.session(id)
	if err != nil {
		return model.Session{}, err
	}
	old := *s
	s.ID, s.Source, s.Name = store.NewID(), "", s.Name+" copy"
	copies := map[string]string{}
	for _, key := range []func(*model.Session) string{transport.PasswordKey, transport.EnableKey, transport.ProxyKey, transport.CodeKey} {
		if key(s) != key(&old) {
			copies[key(s)] = key(&old)
		}
	}
	err = a.editSecrets(nil, copies, func() error { _, err := a.store.SaveSessions(*s); return err })
	return *s, a.changed("sessions", err)
}

func (a *App) DeleteSessions(ids []string) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	return a.removeSessions(ids, func() error { return a.store.DeleteSessions(ids) })
}

func (a *App) removeSessions(ids []string, commit func() error, keys ...string) error {
	for _, id := range ids {
		if id == "" {
			return errors.New("a session ID is required")
		}
		for _, k := range []string{"password", "enable", "proxy", "totp"} {
			keys = append(keys, "session:"+id+":"+k)
		}
	}
	if err := a.editSecrets(removeSecrets(keys...), nil, commit); err != nil {
		return err
	}
	a.memory.mu.Lock()
	for _, t := range a.allTabs() {
		t.mu.Lock()
		if slices.Contains(ids, t.session.ID) {
			t.deleted = true
			t.pending = nil
			t.purge()
			t.got.Clear()
		}
		t.mu.Unlock()
	}
	var cleanup error
	for _, id := range ids {
		cleanup = errors.Join(cleanup, a.memory.saved.Delete(id))
	}
	a.memory.mu.Unlock()
	if len(ids) > 0 {
		cleanup = errors.Join(cleanup, a.store.ForgetIDs(ids))
	}
	a.refresh()
	a.changed("sessions", nil)
	if cleanup != nil {
		return fmt.Errorf("removed sessions, but history cleanup failed: %w", cleanup)
	}
	return nil
}

func (a *App) AddFolder(path string) error { return a.changed("sessions", a.store.AddFolder(path)) }
func (a *App) RenameFolder(from, to string) error {
	return a.changed("sessions", a.store.RenameFolder(from, to))
}

// DeleteFolder removes a folder with everything in it.
func (a *App) DeleteFolder(path string) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	path = store.CleanFolder(path)
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	var ids []string
	for _, s := range tree.Sessions {
		if s.Folder == path || strings.HasPrefix(s.Folder, path+"/") {
			ids = append(ids, s.ID)
		}
	}
	return a.removeSessions(ids, func() error { return a.store.DeleteFolder(path) })
}

func (a *App) SaveCredential(c model.Credential, password *string) (model.Credential, error) {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	c.ID = or(c.ID, store.NewID())
	err := a.editSecrets(map[string]*string{"cred:" + c.ID + ":password": password}, nil, func() error { var err error; c, err = a.store.SaveCredential(c); return err })
	return c, a.changed("credentials", err)
}

func (a *App) DeleteCredential(id string) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	for _, s := range tree.Sessions {
		if s.CredentialID == id {
			return errors.New("change the shared login on " + s.Name + " before deleting it")
		}
	}
	cfg, err := a.store.Automation()
	if err != nil {
		return err
	}
	for _, c := range cfg.Connections {
		for _, f := range c.Fills {
			if f.CredentialID == id {
				return errors.New("change the shared login on " + c.Name + " before deleting it")
			}
		}
	}
	return a.changed("credentials", a.editSecrets(removeSecrets("cred:"+id+":password", "cred:"+id+":totp"), nil, func() error { return a.store.DeleteCredential(id) }))
}

// SaveBar stores a button bar after checking its macros.
func (a *App) SaveBar(b model.ButtonBar) (model.ButtonBar, error) {
	for i := range b.Buttons {
		x := &b.Buttons[i]
		if x.ID == "" {
			x.ID = store.NewID()
		}
		if x.Action == "" {
			x.Action = "send"
		}
		if x.Action == "insert" && !x.ValidInsert() {
			return b, errors.New(x.Label + ": enter one line of text without control characters")
		}
		if x.Action == "send" {
			if _, err := macro.Parse(x.Value, a.snippet); err != nil {
				return b, errors.New(x.Label + ": " + err.Error())
			}
		}
		if err := noPassword(WrittenPassword(a, *x)); err != nil {
			return b, errors.New(x.Label + ": " + err.Error())
		}
	}
	b, err := a.store.SaveButtonBar(b)
	return b, a.changed("bars", err)
}

// DeleteBar removes a bar, or restores a built-in one.
func (a *App) DeleteBar(id string) error { return a.changed("bars", a.store.DeleteButtonBar(id)) }

func (a *App) SaveSnippet(s model.Snippet) (model.Snippet, error) {
	m, err := macro.Parse(s.Body, a.snippet)
	if refused := macro.Refused(""); errors.As(err, &refused) {
		return s, err
	} else if err == nil {
		if err := noPassword(m.Written()); err != nil {
			return s, err
		}
	}
	s, err = a.store.SaveSnippet(s)
	return s, a.changed("snippets", err)
}
func (a *App) DeleteSnippet(id string) error {
	return a.changed("snippets", a.store.DeleteSnippet(id))
}

// SaveTrigger stores a trigger after checking its pattern and macro.
func (a *App) SaveTrigger(t model.Trigger) (model.Trigger, error) {
	if t.Pattern == "" {
		return t, errors.New("a trigger needs a pattern")
	}
	if _, err := rx.Compile(t.Pattern, t.MatchCase); err != nil {
		return t, err
	}
	if t.Action == "send" {
		m, err := macro.Parse(t.Value, a.snippet)
		if err == nil {
			err = noPassword(m.Written())
		}
		if err != nil {
			return t, err
		}
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	t, err := a.store.SaveTrigger(t)
	a.loadTriggers()
	return t, a.changed("triggers", err)
}

func (a *App) DeleteTrigger(id string) error {
	a.configMu.Lock()
	defer a.configMu.Unlock()
	err := a.store.DeleteTrigger(id)
	a.loadTriggers()
	return a.changed("triggers", err)
}

// Vault.

func (a *App) VaultStatus() vault.Status { return a.vault.Status() }
func (a *App) VaultUnlock(pass string) error {
	a.touch()
	return a.changed("vault", a.vault.Unlock(pass))
}
func (a *App) VaultLock() error {
	a.lockVault()
	return a.changed("vault", nil)
}

// VaultProtect chooses what protects saved passwords. When a passphrase
// protects them now, that one is needed.
func (a *App) VaultProtect(now string, p vault.Protection) error {
	a.touch()
	return a.changed("vault", a.vault.Protect(now, p))
}

// CredentialStore is where the system keeps secrets of programs.
type CredentialStore struct {
	Name    string `json:"name"`
	Works   bool   `json:"works"`
	Problem string `json:"problem,omitempty"`
}

var storeNames = map[string]string{"windows": "Windows Credential Manager", "darwin": "macOS Keychain"}

// StoreName is the name of the credential store of the system.
func StoreName() string {
	return or(storeNames[runtime.GOOS], "keyring of the desktop, Secret Service")
}

// VaultStore tries the credential store of the system. That writes, reads and
// deletes a test entry, and a locked keyring asks for its password: only call
// it when someone chose the store or wants to test it.
func (a *App) VaultStore() CredentialStore {
	s := CredentialStore{Name: StoreName()}
	if err := a.vault.CheckStore(); err != nil {
		s.Problem = err.Error()
	}
	s.Works = s.Problem == ""
	return s
}

// SavedSecret is an entry of the vault, without what it holds.
type SavedSecret struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
	For  string `json:"for"`
	Gone bool   `json:"gone"` // what it was for does not exist any more
}

// SavedSecrets lists what is in the vault. A locked vault has to be opened first.
func (a *App) SavedSecrets() ([]SavedSecret, error) {
	names, err := a.vault.Names()
	if err != nil {
		return nil, err
	}
	of := map[string]string{}
	if t, err := a.store.Sessions(); err == nil {
		for _, s := range t.Sessions {
			of["session:"+s.ID] = s.Name
		}
	}
	if cs, err := a.store.Credentials(); err == nil {
		for _, c := range cs {
			of["cred:"+c.ID] = c.Name
		}
	}
	if x, err := a.store.Automation(); err == nil {
		for _, c := range x.Connections {
			of["connection:"+c.ID] = c.Name
		}
		for _, r := range x.Requests {
			of["request:"+r.ID] = r.Name
		}
	}
	kinds := map[string]string{"password": "Password", "enable": "Enable password", "proxy": "Password of the proxy", "totp": "Secret for one-time codes", "secret": "Token or password"}
	out := []SavedSecret{}
	for _, key := range names {
		x := SavedSecret{Key: key, Kind: "Something else", For: key}
		if path, ok := strings.CutPrefix(key, "key:"); ok {
			x.Kind, x.For = "Passphrase of a key", path
		} else if key == commandKey {
			x.Kind, x.For = "Key of saved commands", "Command history between sessions"
		} else if i := strings.LastIndex(key, ":"); i > 0 {
			x.Kind = or(kinds[key[i+1:]], x.Kind)
			x.For = key[:i]
			if name, ok := of[x.For]; ok {
				x.For = name
			} else if s, ok := strings.CutPrefix(x.For, "server:"); ok {
				x.For = s
			} else if s, ok := strings.CutPrefix(x.For, "session:jump:"); ok {
				x.For = s
			} else {
				x.For, x.Gone = "Deleted", true
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// DeleteSecrets removes entries of the vault.
func (a *App) DeleteSecrets(keys []string) error {
	if err := a.editSecrets(removeSecrets(keys...), nil, func() error { return nil }); err != nil {
		return err
	}
	if slices.Contains(keys, commandKey) {
		a.memory.mu.Lock()
		defer a.memory.mu.Unlock()
		if err := a.dropSaved(); err != nil {
			return err
		}
	}
	return a.changed("vault", nil)
}

// RatePassphrase tells how well a passphrase withstands guessing.
func (a *App) RatePassphrase(pass string) vault.Rating { return vault.Rate(pass) }

// SuggestPassphrase makes a random one.
func (a *App) SuggestPassphrase() string { return vault.Suggest() }

// VaultReset deletes all stored passwords.
func (a *App) VaultReset() error {
	a.lockVault()
	a.memory.mu.Lock()
	defer a.memory.mu.Unlock()
	if err := a.vault.Reset(); err != nil {
		return a.changed("vault", err)
	}
	return a.changed("vault", a.dropSaved()) // without the key nobody can read them
}

// Keys and hosts.

func (a *App) KnownHosts() ([]transport.KnownHost, error) {
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	return a.hosts.List()
}

// EditHostKeys applies a single reviewed change from the native window.
func EditHostKeys(a *App, reviewed []transport.KnownHost, edit transport.HostEdit) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.Edit(reviewed, edit))
}

// BlockPublicKey is a native, user-initiated action with a reviewed fingerprint.
func BlockPublicKey(a *App, text, fingerprint, reason string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.RevokePublic(text, fingerprint, reason))
}

func (a *App) RevokeHost(row transport.KnownHost, reason string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.Revoke(row, reason))
}

func (a *App) UnblockHost(row transport.KnownHost) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.Unblock(row))
}

func (a *App) ForgetHost(row transport.KnownHost) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.Forget(row))
}

// ForgetHosts forgets every known server, and returns how many there were. The
// authorities that vouch for servers stay unless they are included.
func (a *App) ForgetHosts(authorities bool) (int, error) {
	if err := a.requireOpen(); err != nil {
		return 0, err
	}
	n, err := a.hosts.ClearSSH(authorities)
	return n, a.changed("hosts", err)
}

// AddAuthority trusts servers whose keys are signed by this one.
func (a *App) AddAuthority(patterns, key string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	return a.changed("hosts", a.hosts.AddAuthority(patterns, key))
}

// X509Authorities may vouch for servers with X.509 certificates.
func (a *App) X509Authorities() ([]transport.X509Authority, error) { return a.hosts.ListX509() }

// AddX509Authority trusts the authorities in a file, and returns how many were
// new.
func (a *App) AddX509Authority(path string) (int, error) {
	n, err := a.hosts.AddX509(path)
	return n, a.changed("hosts", err)
}

func (a *App) ForgetX509Authority(id string) error {
	return a.changed("hosts", a.hosts.RemoveX509(id))
}

// RevocationLists tells what a file or folder with such lists holds.
func (a *App) RevocationLists(path string) ([]transport.RevocationList, error) {
	return transport.RevocationLists(path)
}

func (a *App) Algorithms() transport.AlgorithmCatalog       { return transport.Algorithms() }
func (a *App) SerialPorts() ([]transport.SerialPort, error) { return transport.SerialPorts() }
func (a *App) PublicKey(path string) (string, error)        { return transport.PublicKeyOf(path) }
func (a *App) GenerateKey(path, kind, comment, passphrase string) (*transport.GeneratedKey, error) {
	if err := a.security.keyPassphrase(passphrase); err != nil {
		return nil, err
	}
	return transport.GenerateKey(path, kind, comment, passphrase)
}

// GenerateSecurityKey makes a key on a security key. What to do with that comes
// as "hint" events, and StopSecurityKey gives up.
func (a *App) GenerateSecurityKey(path, kind, comment, passphrase string, pin bool) (*transport.GeneratedKey, error) {
	if err := a.security.keyPassphrase(passphrase); err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(a.ctx)
	defer stop()
	a.mu.Lock()
	if a.stopKey != nil {
		a.mu.Unlock()
		return nil, errors.New("another key is being made")
	}
	a.stopKey = stop
	a.mu.Unlock()
	p := &prompter{a: a, status: func(text string, _ bool) { a.shell.Emit("hint", text) }}
	k, err := transport.GenerateSecurityKey(ctx, p, path, kind, comment, passphrase, pin)
	a.mu.Lock()
	a.stopKey = nil
	a.mu.Unlock()
	a.shell.Emit("hint", "")
	if errors.Is(err, context.Canceled) || errors.Is(err, transport.ErrCanceled) {
		return nil, nil // the user knows
	}
	return k, err
}

func (a *App) StopSecurityKey() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.stopKey != nil {
		a.stopKey()
	}
}

func (a *App) ConvertKey(src, dst, passphrase, comment string) (*transport.GeneratedKey, error) {
	if err := a.security.keyPassphrase(passphrase); err != nil {
		return nil, err
	}
	return transport.ConvertKey(src, dst, passphrase, comment)
}

// A file that was edited by hand may lack the last line break. The key would
// then become part of the key before it.
const installKey = `umask 077; mkdir -p ~/.ssh && IFS= read -r k && { grep -qxF "$k" ~/.ssh/authorized_keys 2>/dev/null || { [ ! -s ~/.ssh/authorized_keys ] || [ -z "$(tail -c 1 ~/.ssh/authorized_keys)" ] || echo >> ~/.ssh/authorized_keys; printf '%s\n' "$k" >> ~/.ssh/authorized_keys; }; }`

// InstallKey adds a public key to authorized_keys of a connected server.
func (a *App) InstallKey(tab, path string) error {
	if a.security.Strict() {
		return errors.New("STIG hardening blocks automatic installation of SSH keys")
	}
	pub, err := transport.PublicKeyOf(path)
	if err != nil {
		return err
	}
	c, err := a.ssh(tab)
	if err != nil {
		return err
	}
	out, err := c.Run(installKey, strings.NewReader(strings.TrimSpace(pub)+"\n"))
	if err != nil {
		return errors.New(or(strings.TrimSpace(out), err.Error()))
	}
	return nil
}

func (a *App) ssh(tab string) (*transport.SSHClient, error) {
	t, err := a.tab(tab)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.security.Strict() && len(t.connInfo.Weak) > 0 {
		return nil, errors.New("maintenance exceptions are terminal only. Use a modern SSH connection for file transfers")
	}
	if c, ok := t.conn.(*transport.SSHConn); ok {
		return c.Client, nil
	}
	if f, ok := t.conn.(*fileConn); ok && f.client != nil {
		return f.client, nil
	}
	if t.conn == nil {
		return nil, errNotConnected
	}
	return nil, errors.New("this needs an SSH connection")
}

// Tunnels.

func (a *App) Tunnels(tab string) ([]transport.ForwardStatus, error) {
	c, err := a.ssh(tab)
	if err != nil {
		return nil, err
	}
	return c.Forwards.List(), nil
}

// StartTunnel opens a port forward. With save it is added to the session.
func (a *App) StartTunnel(tab string, f model.PortForward, save bool) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if a.security.Strict() {
		return errors.New("SSH tunneling is disabled by STIG hardening")
	}
	c, err := a.ssh(tab)
	if err != nil {
		return err
	}
	if f.ID == "" {
		f.ID = store.NewID()
	}
	if err := c.Forwards.Start(f); err != nil {
		return err
	}
	if save {
		t, err := a.tab(tab)
		if err != nil {
			return err
		}
		t.mu.Lock()
		id := t.session.ID
		t.mu.Unlock()
		if id == "" {
			return errors.New("save the session first to keep its tunnels")
		}
		err = a.store.EditSessions([]string{id}, func(s *model.Session) {
			s.SSH.Forwards = slices.DeleteFunc(s.SSH.Forwards, func(x model.PortForward) bool { return x.ID == f.ID })
			s.SSH.Forwards = append(s.SSH.Forwards, f)
		})
		a.changed("sessions", err)
		a.refresh()
		return err
	}
	return nil
}

func (a *App) StopTunnel(tab, id string) error {
	c, err := a.ssh(tab)
	if err != nil {
		return err
	}
	return c.Forwards.Stop(id)
}

// Highlighting.

// RuleSets is the content of the highlighting editor.
type RuleSets struct {
	Sets     []keywords.Set          `json:"sets"`
	Palette  []keywords.PaletteColor `json:"palette"`
	Problems []string                `json:"problems"`
	Dir      string                  `json:"dir"`
}

func (a *App) RuleSets() RuleSets {
	sets, bad := a.rules.List()
	return RuleSets{Sets: sets, Palette: a.rules.Palette(), Problems: bad, Dir: a.rules.Dir()}
}

// Rules resolves active sets into one ordered list.
func (a *App) Rules(refs []keywords.Ref) []keywords.Rule { return a.rules.Resolve(refs) }

func (a *App) SaveRuleSet(s keywords.Set) (string, error) {
	id, err := a.rules.Save(s)
	return id, a.changed("rules", err)
}
func (a *App) DeleteRuleSet(id string) error { return a.changed("rules", a.rules.Delete(id)) }
func (a *App) DuplicateRuleSet(id, name string) (string, error) {
	id, err := a.rules.Duplicate(id, name)
	return id, a.changed("rules", err)
}

// SaveRule changes a rule or adds one. Changes to built-in sets are kept apart
// from them.
func (a *App) SaveRule(set string, r keywords.Rule) (string, error) {
	id, err := a.rules.SaveRule(set, r)
	return id, a.changed("rules", err)
}

// DeleteRule removes a rule of the user and restores a built-in one.
func (a *App) DeleteRule(set, rule string) error {
	return a.changed("rules", a.rules.DeleteRule(set, rule))
}
func (a *App) ResetRuleSet(id string) error { return a.changed("rules", a.rules.ResetSet(id)) }
func (a *App) SetPaletteColor(name, dark, light string) error {
	return a.changed("rules", a.rules.SetPalette(name, dark, light))
}

// ImportRuleSets adds .ini files. With a name they are also combined into a
// collection of that name.
func (a *App) ImportRuleSets(paths []string, collection string) ([]string, error) {
	var ids []string
	var errs []error
	for _, p := range paths {
		id, err := a.rules.Import(p)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ids = append(ids, id)
	}
	if collection != "" && len(ids) > 0 {
		s := keywords.Set{Name: collection}
		for _, id := range ids {
			s.Include = append(s.Include, keywords.Include{ID: id})
		}
		id, err := a.rules.Save(s)
		if err != nil {
			errs = append(errs, err)
		} else {
			ids = append([]string{id}, ids...)
		}
	}
	a.changed("rules", nil)
	return ids, errors.Join(errs...)
}

func (a *App) ExportRuleSet(id, path, format string) error {
	if err := a.store.Profile.CheckOutput(path); err != nil {
		return err
	}
	return a.rules.Export(id, path, format)
}

// Import and export of sessions.

// ImportSessions reads what other programs have stored, without saving it.
// source is putty, openssh, reg, csv, ini or xml; path is a file or folder and
// may be empty for the first two.
func (a *App) ImportSessions(source, path string) (r importer.Result, err error) {
	switch source {
	case "putty":
		r, err = importer.PuTTY()
	case "openssh":
		if path == "" {
			home, herr := os.UserHomeDir()
			if herr != nil {
				return r, herr
			}
			path = home + "/.ssh/config"
		}
		r, err = importer.OpenSSH(path)
	case "ini":
		r, err = importer.INIFolder(path)
	case "reg", "csv", "xml":
		var data []byte
		if data, err = os.ReadFile(path); err != nil {
			return r, err
		}
		switch source {
		case "reg":
			r, err = importer.PuTTYReg(data)
		case "xml":
			r, err = importer.Settings(data)
		default:
			r, err = importer.CSV(data)
		}
	default:
		err = errors.New("unknown source " + source)
	}
	for i := range r.Sessions {
		if s := &r.Sessions[i]; s.DropPorts() {
			r.Warnings = append(r.Warnings, s.Name+": a port outside of 1 to 65535 was left out")
		}
		if r.Sessions[i].ID == "" {
			r.Sessions[i].ID = store.NewID()
		}
	}
	if err == nil {
		err = a.known(&r)
	}
	return r, err
}

// ImportFolders finds folders for the source ini on this computer.
func (a *App) ImportFolders() []string { return importer.Folders() }

// known marks what an earlier import has brought.
func (a *App) known(r *importer.Result) error {
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	type key struct {
		name, protocol, host, user, device string
		port                               int
	}
	of := func(s model.Session) key {
		return key{s.Name, s.Protocol, strings.ToLower(s.Host), s.Username, s.Serial.Device, s.Port}
	}
	have := map[key]string{}
	for _, s := range tree.Sessions {
		have[of(s)] = s.ID
		// A user name can have been added since.
		if s.Username = ""; have[of(s)] == "" {
			have[of(s)] = s.ID
		}
	}
	for _, s := range r.Sessions {
		if id := have[of(s)]; id != "" {
			r.Known[s.ID] = id
		}
	}
	sets, _ := a.rules.List()
	for _, f := range r.Rules {
		for _, s := range sets {
			if !s.Builtin && s.Name == f.Name {
				r.Known[importer.RulePrefix+f.Path] = s.ID
			}
		}
	}
	return nil
}

// Themes reads window themes and terminal colors from a file. SaveTheme writes one.
func (a *App) Themes(path string) ([]importer.Look, error)  { return importer.Looks(path) }
func (a *App) SaveTheme(path string, l importer.Look) error { return importer.WriteLook(path, l) }

// AddImport saves what ImportSessions found, except for the sessions in skip.
// Their folders go below folder.
func (a *App) AddImport(r importer.Result, skip []string, folder string) error {
	var errs []error
	rules := map[string]string{}
	for ref, id := range r.Known {
		if strings.HasPrefix(ref, importer.RulePrefix) {
			rules[ref] = id
		}
	}
	for _, f := range r.Rules {
		id, err := a.rules.Import(f.Path)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		rules[importer.RulePrefix+f.Path] = id
	}
	if len(r.Rules) > 0 {
		a.changed("rules", nil)
	}

	left := map[string]model.Session{}
	var list []model.Session
	for _, s := range r.Sessions {
		if slices.Contains(skip, s.ID) {
			left[s.ID] = s
			continue
		}
		list = append(list, s)
	}
	for i := range list {
		s := &list[i]
		s.Folder = strings.Trim(folder+"/"+s.Folder, "/")
		// Jump hosts that are not taken over are the ones that are here already,
		// or are used by their address.
		for j, ref := range s.SSH.Jump {
			if x, ok := left[ref]; ok && r.Known[ref] != "" {
				s.SSH.Jump[j] = r.Known[ref]
			} else if ok {
				s.SSH.Jump[j] = importer.Address(x.Username, x.Host, x.Port)
			}
		}
		var sets []model.RuleSet
		for _, x := range s.Highlight.Sets {
			if strings.HasPrefix(x.ID, importer.RulePrefix) {
				if x.ID = rules[x.ID]; x.ID == "" {
					continue
				}
			}
			sets = append(sets, x)
		}
		if len(sets) == 0 && s.Highlight.Mode == "sets" {
			s.Highlight.Mode = ""
		}
		s.Highlight.Sets = sets
	}
	if len(list) > 0 {
		_, err := a.store.SaveSessions(list...)
		errs = append(errs, a.changed("sessions", err))
	}
	for _, b := range r.Bars {
		b.ID = ""
		_, err := a.SaveBar(b)
		errs = append(errs, err)
	}
	for _, h := range r.Hosts {
		if err := a.hosts.Add(h.Line); err != nil {
			errs = append(errs, fmt.Errorf("host key of %s: %w", h.Host, err))
		}
	}
	return errors.Join(errs...)
}

// ExportSessions writes sessions, without passwords, as CSV.
func (a *App) ExportSessions(path string, ids []string) error {
	return a.ExportCSV(path, ids, false)
}

func (a *App) ExportCSV(path string, ids []string, notes bool) error {
	if a.security.Strict() {
		return errors.New("STIG hardening blocks exporting sessions to CSV")
	}
	if err := a.requireOpen(); err != nil {
		return err
	}
	if err := a.store.Profile.CheckOutput(path); err != nil {
		return err
	}
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	list := tree.Sessions
	if len(ids) > 0 {
		selected := map[string]bool{}
		for _, id := range ids {
			selected[id] = true
		}
		list = slices.DeleteFunc(list, func(s model.Session) bool { return !selected[s.ID] })
	}
	if !notes {
		for i := range list {
			list[i].Notes = ""
		}
	}
	var buf bytes.Buffer
	if err := importer.Export(&buf, list); err != nil {
		return err
	}
	return disk.Write(path, buf.Bytes())
}
