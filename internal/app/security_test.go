package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

const securePass = "Qr9%uZ6v3!B27xzH9s"

func securityApp(t *testing.T, dir string, p *vault.Profile, pol policy.Policy) *App {
	t.Helper()
	w := &window{t: t, tabs: map[string]TabInfo{}}
	a, err := New(w, Options{Dir: dir, Profile: p, Policy: &pol, Keyring: noKeyring{}})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	t.Cleanup(a.Shutdown)
	return a
}

func TestSecurityPresets(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	machine := policy.Policy{Off: []string{"python"}}
	first := securityApp(t, dir, p, machine)
	login, enable := "original login", "original enable"
	s, err := first.SaveSession(model.Session{Host: "example.test", Protocol: "ssh", Username: "stored user"}, Passwords{Login: &login, Enable: &enable})
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(dir, "vault.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := SaveSecurity(first, Security{Mode: StrictSecurity}); err != nil {
		t.Fatal(err)
	}
	first.Shutdown()
	strict := securityApp(t, dir, p, machine)
	if !strict.security.Strict() || !strict.security.Volatile {
		t.Fatal(strict.security)
	}
	if _, err := ExportUser(strict, t.TempDir(), securePass); err == nil {
		t.Fatal("export exposed restricted saved credentials")
	}
	for id := range policy.Names {
		if strict.allowed(id) == nil {
			t.Fatal("allowed", id)
		}
	}
	if strict.mayConnect(&model.Session{Protocol: model.ProtoLocal}) == nil || strict.mayConnect(&model.Session{Protocol: model.ProtoSSH}) != nil {
		t.Fatal("protocol enforcement")
	}
	for _, key := range []string{transport.PasswordKey(&s), transport.EnableKey(&s)} {
		if _, ok := strict.vault.Get(key); ok || strict.vault.Has(key) {
			t.Fatal("reused saved secret")
		}
	}
	if strict.VaultReset() == nil {
		t.Fatal("reset hidden credentials")
	}
	if _, err := strict.StartLog("missing", LogStart{}); err == nil {
		t.Fatal("logging started")
	}
	if err := strict.RunMacro(nil, "test", "literal", ""); err == nil {
		t.Fatal("macro accepted")
	}
	if err := strict.StartTunnel("test", model.PortForward{}, false); err == nil {
		t.Fatal("opened tunnel")
	}
	settings := strict.State().Settings
	if settings.VaultLockMin != 10 || settings.PasteGuard != "always" || settings.CopyOnSelect || settings.RestoreTabs || settings.Algorithms != "modern" {
		t.Fatal("weak preset")
	}
	settings.VaultLockMin = 0
	settings.PasteGuard = "never"
	settings.Terminal.FontSize = 19
	if err := strict.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if v := strict.settings(); v.VaultLockMin != 10 || v.PasteGuard != "always" || v.Terminal.FontSize != 19 {
		t.Fatal("settings escaped preset")
	}
	if err := SaveSecurity(strict, Security{Mode: CustomSecurity, Off: []string{"automation"}, Volatile: true}); err != nil {
		t.Fatal(err)
	}
	strict.Shutdown()
	custom := securityApp(t, dir, p, machine)
	if custom.allowed("localShells") != nil || custom.allowed("automation") == nil || custom.allowed("python") == nil || !slices.Contains(custom.State().Policy.Off, "savedPasswords") {
		t.Fatal(custom.State().Policy)
	}
	if _, ok := custom.vault.Get(transport.EnableKey(&s)); ok {
		t.Fatal("custom mode used stored enable password")
	}
	if err := SaveSecurity(custom, Security{Mode: DefaultSecurity}); err != nil {
		t.Fatal(err)
	}
	custom.Shutdown()
	normal := securityApp(t, dir, p, machine)
	if normal.allowed("python") == nil || normal.allowed("automation") != nil {
		t.Fatal("machine restrictions lost")
	}
	if got, ok := normal.vault.Get(transport.EnableKey(&s)); !ok || got != enable {
		t.Fatal("lost password")
	}
	after, err := os.ReadFile(filepath.Join(dir, "vault.json"))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("changed hidden vault")
	}
}

func TestSecureLockGatesCachedSecrets(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a := securityApp(t, dir, p, policy.Policy{})
	value := "temporary"
	info, err := a.ConnectOnce(model.Session{Host: "device", Protocol: "ssh"}, Passwords{Enable: &value}, true)
	if err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(info.ID)
	key := transport.EnableKey(&info.Session)
	tab.got.Store(key, value)
	cached := secrets{a.vault, a, tab.ID, &tab.got}
	if _, ok := tab.tabSecrets().Get(key); !ok {
		t.Fatal("test login missing")
	}
	p.LockScreen()
	for _, s := range []transport.Secrets{cached, tab.tabSecrets()} {
		if _, ok := s.Get(key); ok {
			t.Fatal("cache bypassed lock")
		}
	}
	if !errors.Is(a.Start(info.ID, 80, 20), errWorkspaceLocked) || !errors.Is(a.RunMacro([]string{info.ID}, "button", "secret", ""), errWorkspaceLocked) {
		t.Fatal("locked commands reached a tab")
	}
	LockWorkspace(a)
	if err := p.UnlockScreen(securePass); err != nil {
		t.Fatal(err)
	}
	if _, ok := tab.tabSecrets().Get(key); ok {
		t.Fatal("retained one-off credential")
	}
	if _, ok := cached.Get(key); ok {
		t.Fatal("retained cached credential")
	}
}

func TestStrictTimeoutWhileMinimized(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a := securityApp(t, dir, p, policy.Policy{})
	if err := SaveSecurity(a, Security{Mode: StrictSecurity}); err != nil {
		t.Fatal(err)
	}
	a.Shutdown()
	b := securityApp(t, dir, p, policy.Policy{})
	p.Activity(time.Now().Add(-11*time.Minute), 10)
	select {
	case <-b.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("backend stayed logged in")
	}
}

func TestLocalLabelsAndPlainSecurity(t *testing.T) {
	a, _ := open(t)
	if SaveSecurity(a, Security{Mode: StrictSecurity}) == nil {
		t.Fatal("STIG without a passphrase")
	}
	if SaveSecurity(a, Security{Mode: CustomSecurity, Off: []string{"bogus"}}) == nil {
		t.Fatal("unknown restriction")
	}
	local := model.Session{Name: "PowerShell", Protocol: model.ProtoLocal, Production: true, Criticality: 8}
	info, err := a.NewTab("", &local)
	if err != nil || info.Session.Production || info.Session.Criticality != 0 {
		t.Fatal("loose local shell")
	}
	s, err := a.SaveSession(local, Passwords{})
	if err != nil || s.Production || s.Criticality != 0 {
		t.Fatal("saved local shell", err)
	}
	device, err := a.SaveSession(model.Session{Protocol: model.ProtoSerial, Name: "Router"}, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.EditSessions([]string{s.ID, device.ID}, SessionPatch{Production: &local.Production, Criticality: &local.Criticality}); err != nil {
		t.Fatal(err)
	}
	l, _ := a.session(s.ID)
	dev, _ := a.session(device.ID)
	if l.Production || l.Criticality != 0 || !dev.Production || dev.Criticality != 8 {
		t.Fatal("bulk labels")
	}
}
