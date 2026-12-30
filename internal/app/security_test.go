package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/serve"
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
	if err := strict.RunMacro(nil, "test", `username bob secret Hunter2!\r`, ""); err == nil || !strings.Contains(err.Error(), "there is a password in the text") {
		t.Fatal("macro with a password accepted", err)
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
	settings.PasteEnter = true
	settings.Terminal.FontSize = 19
	if err := strict.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	if v := strict.settings(); v.VaultLockMin != 10 || v.PasteGuard != "always" || v.PasteEnter || v.Terminal.FontSize != 19 {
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

func TestStrictTransfersAndMaintenance(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	setup := securityApp(t, dir, p, policy.Policy{})
	ssh := model.Session{Protocol: model.ProtoSSH, Host: "device.test"}
	if _, err := MaintenanceSSH(setup, ssh); err == nil {
		t.Fatal("the maintenance action must be scoped to the hardening preset")
	}
	if err := SaveSecurity(setup, Security{Mode: StrictSecurity}); err != nil {
		t.Fatal(err)
	}
	setup.Shutdown()
	a := securityApp(t, dir, p, policy.Policy{})
	blocked := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "stig") {
			t.Fatalf("expected refusal by STIG before doing work, got %v", err)
		}
	}
	for _, proto := range []string{"local", "telnet", "telnets", "rlogin", "raw", "ssh1", "ftp", "ftps", "tftp"} {
		_, err := a.NewTab("", &model.Session{Protocol: proto})
		blocked(err)
	}
	for _, proto := range []string{"ssh", "scp", "sftp", "serial"} {
		if err := a.mayConnect(&model.Session{Protocol: proto}); err != nil {
			t.Errorf("blocked %s: %v", proto, err)
		}
	}
	proxy, jump := ssh, ssh
	proxy.Proxy.Kind = "socks5"
	jump.SSH.Jump = []string{"hop"}
	blocked(a.mayConnect(&proxy))
	blocked(a.mayConnect(&jump))
	path := filepath.Join(dir, "off")
	blocked(a.TFTPGet("127.0.0.1", "download", path))
	blocked(a.TFTPPut("127.0.0.1", path, "upload"))
	for _, kind := range []string{serve.TFTP, serve.FTP, serve.Syslog, serve.SCP, serve.HTTPS, serve.HTTP} {
		blocked(a.StartServer(serve.Options{Kind: kind}))
	}
	for _, proto := range []string{"xmodem", "ymodem", "zmodem"} {
		blocked(a.SendFiles("", proto, []string{path}))
		blocked(a.ReceiveFiles("", proto, path))
	}
	blocked(a.SaveText(path, "test"))
	blocked(a.ExportCSV(path, nil, true))
	blocked(a.InstallKey("", path))
	_, err = a.GenerateKey(path, "ed25519", "", "")
	blocked(err)
	_, err = a.PreviewExchange(path, "", true, true)
	blocked(err)
	blocked(a.ApplyExchange("", false))
	_, err = a.AskHistory("", "show history", true)
	blocked(err)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote a blocked file")
	}
	for _, s := range []model.Session{proxy, jump, {Protocol: "sftp", Host: "device.test"}, {Protocol: "ssh1", Host: "device.test"}} {
		if _, err := MaintenanceSSH(a, s); err == nil {
			t.Fatal("maintenance allowed an indirect or non-terminal connection")
		}
	}
	ssh.ID, ssh.SSH.Algorithms, ssh.SSH.Allow = "device", "legacy", []string{"saved"}
	info, err := MaintenanceSSH(a, ssh)
	if err != nil || !info.Temporary || !info.Private || info.Session.ID != "" {
		t.Fatal("maintenance was not a private one-off", err)
	}
	tab, err := a.tab(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	blocked(tab.transfer(a.ctx, "ZMODEM", nil, nil))
	o := tab.options(a.ctx)
	if o.Session.SSH.Algorithms != "modern" || len(o.Session.SSH.Allow) != 0 || !o.Session.SSH.NoAgent || !o.StrongOnly || o.Maintenance {
		t.Fatal("ordinary tab options must remain hardened")
	}
	tab.mu.Lock()
	tab.connInfo.Weak = []string{"obsolete"}
	tab.mu.Unlock()
	blockedFile := func(err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "terminal only") {
			t.Fatal(err)
		}
	}
	_, err = a.ListRemote(info.ID, "/")
	blockedFile(err)
	blockedFile(a.ScpUpload(info.ID, path, "image"))
	a.Shutdown()
	locked := securityApp(t, dir, p, policy.Policy{Off: []string{"oldEncryption"}})
	if _, err := MaintenanceSSH(locked, ssh); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Fatal("did not enforce administrator policy", err)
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

// A new profile has its preset from its first workspace on.
func TestPresetBeforeFirstWorkspace(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := StartSecurity(p, Security{Mode: "bogus"}); err == nil {
		t.Fatal("unknown preset")
	}
	if _, err := os.Stat(filepath.Join(dir, "security.json")); !os.IsNotExist(err) {
		t.Fatal("stored a preset that was refused")
	}
	if err := StartSecurity(p, Security{Mode: StrictSecurity}); err != nil {
		t.Fatal(err)
	}
	a := securityApp(t, dir, p, policy.Policy{})
	if v := SecurityProfile(a); !v.Strict() || !v.Volatile || a.allowed("scripts") == nil {
		t.Fatalf("not hardened: %+v", v)
	}
	// Nobody can accept a key there, so it has to say what to do.
	ask := &prompter{a: a}
	if _, err := ask.HostKey(t.Context(), transport.HostKeyQuestion{}); err == nil || !strings.Contains(err.Error(), "known_hosts") {
		t.Fatal(err)
	}
	if _, err := ask.HostKey(t.Context(), transport.HostKeyQuestion{Changed: true}); err == nil || !strings.Contains(err.Error(), "why it changed") {
		t.Fatal(err)
	}
}

type memoryKeyring map[string]string

func (r memoryKeyring) Get(_, id string) (string, error) {
	if v, ok := r[id]; ok {
		return v, nil
	}
	return "", os.ErrNotExist
}
func (r memoryKeyring) Set(_, id, v string) error { r[id] = v; return nil }
func (r memoryKeyring) Delete(_, id string) error { delete(r, id); return nil }

// The sign-in list gets the preset of a profile that did not have it there yet.
func TestOpeningShowsPreset(t *testing.T) {
	root, r := t.TempDir(), memoryKeyring{}
	p, err := vault.CreateUser(root, "NOC", securePass, r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	preset := func() string {
		t.Helper()
		users, err := vault.Users(root, r)
		if err != nil || len(users) != 1 {
			t.Fatal(users, err)
		}
		return users[0].Preset
	}
	if got := preset(); got != "" {
		t.Fatal("known too early: ", got)
	}
	if err := p.Write(filepath.Join(p.Directory(), "security.json"), []byte(`{"mode":"stig"}`)); err != nil {
		t.Fatal(err)
	}
	a := securityApp(t, p.Directory(), p, policy.Policy{})
	if got := preset(); got != StrictSecurity {
		t.Fatalf("the list says %q", got)
	}
	if err := SaveSecurity(a, Security{Mode: DefaultSecurity}); err != nil {
		t.Fatal(err)
	}
	if got := preset(); got != DefaultSecurity {
		t.Fatalf("the list still says %q", got)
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
