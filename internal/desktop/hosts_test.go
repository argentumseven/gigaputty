package desktop

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

func TestKeyReview(t *testing.T) {
	p := sit(t)
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.a.AddAuthority("*.lab.example", string(ssh.MarshalAuthorizedKey(key))); err != nil {
		t.Fatal(err)
	}
	if err := p.a.AddAuthority("*.branch.example", string(ssh.MarshalAuthorizedKey(key))); err != nil {
		t.Fatal(err)
	}
	p.settings("Known hosts")
	p.wait("list", func() bool { return p.sees("Review") })
	p.click("Review")
	p.expect("Review SSH key")
	p.click("Copy fingerprint")
	if _, data, ok := p.router.WriteClipboard(); !ok || !strings.HasPrefix(string(data), "SHA256:") {
		t.Fatal("fingerprint not copied")
	}
	p.click("Revoke…")
	p.expect("Revoke this SSH key?")
	p.expect("2 matching trust entries")
	p.expect("*.lab.example")
	p.expect("*.branch.example")
	p.click("Cancel")
	p.click("Revoke…")
	p.click("Revoke key")
	p.wait("revocation", func() bool { return p.sees("Revoked") })
	p.click("Review")
	if p.sees("Forget…") {
		t.Fatal("ordinary deletion offered for a revoked key")
	}
	p.click("Remove block…")
	p.click("Cancel")
	p.click("Remove block…")
	p.click("Remove block")
	p.wait("refresh", func() bool { return p.reads("No keys in this profile") })
}

func TestBlockKeyAtFirstConnection(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	v.fit(120, 25)
	p.wait("host identity", func() bool { return p.sees("Block key…") })
	p.click("Block key…")
	p.expect("Block the presented key?")
	p.click("Cancel")
	if rows, err := p.a.KnownHosts(); err != nil || len(rows) > 0 {
		t.Fatal(rows, err)
	}
	p.click("Block key…")
	p.click("Block and disconnect")
	p.wait("block persisted", func() bool {
		rows, err := p.a.KnownHosts()
		return err == nil && len(rows) == 1 && rows[0].Revoked
	})
	p.wait("blocked attempt ended", func() bool { return v.info.State == "closed" })
	if v.online() || v.info.Block == nil || !v.info.Block.JustBlocked || p.sees("SSH connection blocked") {
		t.Fatal("unexpected result of deliberate block", v.info.Error)
	}
	fingerprint := v.info.Block.Fingerprint
	v.start()
	p.expect("SSH connection blocked")
	p.expect(fingerprint)
	p.click("Copy fingerprint")
	if _, data, ok := p.router.WriteClipboard(); !ok || string(data) != fingerprint {
		t.Fatal("incomplete fingerprint")
	}
	p.click("Close")
	if p.sees("SSH connection blocked") {
		t.Fatal("did not close the alert")
	}
	p.click("Block details")
	p.click("Review block")
	p.expect("Review SSH key")
	p.expect(fingerprint)
	p.click("Remove block…")
	p.click("Cancel")
	if rows, err := p.a.KnownHosts(); err != nil || len(rows) != 1 || !rows[0].Revoked {
		t.Fatal("cancel changed trust", rows, err)
	}
	p.click("Remove block…")
	p.click("Remove block")
	p.wait("removed", func() bool { rows, err := p.a.KnownHosts(); return err == nil && len(rows) == 0 })
	if v.info.State != "closed" {
		t.Fatal("automatically reconnected")
	}
	v.start()
	p.wait("verify key again", func() bool { return p.sees("Trust and connect") })
	p.click("Do not connect")
}

func TestExternalRevocationDialog(t *testing.T) {
	p := sit(t)
	p.blockedConnection(&transport.RevokedHostKey{Address: "lab:22", Fingerprint: "SHA256:test", External: true, Authority: true})
	p.expect("SSH connection blocked")
	p.expect("authority")
	p.expect("~/.ssh/known_hosts")
	if p.sees("Review block") || p.sees("Remove block…") {
		t.Fatal("offered to remove a system block")
	}
	p.click("Close")
}

func TestTrustAndForgetAfterLogin(t *testing.T) {
	p := protectedWindow(t, t.TempDir(), vault.Suggest(), true)
	first, _ := simulatedSwitch(t, switchConfig{signer: deviceRSA(t)})
	second, _ := simulatedSwitch(t, switchConfig{})
	a := p.launch(first, false)
	p.signIn(a)
	b := p.launch(second, false)
	p.signIn(b)
	rows, err := p.a.KnownHosts()
	if err != nil || len(rows) != 2 || rows[0].SHA256 != a.info.Info.HostKeySHA256 || rows[1].SHA256 != b.info.Info.HostKeySHA256 {
		t.Fatalf("expected both saved host fingerprints, got %+v, %v", rows, err)
	}
	p.securityDetails(b)
	p.expect("Known hosts")
	p.click("Known hosts")
	p.wait("both devices", func() bool { return p.sees(rows[0].Hosts) && p.sees(rows[1].Hosts) && p.sees("Review") })
	if p.find(rows[1].Hosts).at.Min.Y >= p.find(rows[0].Hosts).at.Min.Y {
		t.Fatal("the inspected device should be first")
	}
	p.click(rows[0].Hosts)
	p.expect("Review SSH key")
	p.expect(rows[0].SHA256)
	p.click("Forget…")
	p.expect("Forget this host key?")
	p.click("Cancel")
	p.click("Close")
	// The last drawn Forget button belongs to the second row.
	p.click("Forget…")
	p.expect("Forget this host key?")
	p.expect(rows[0].SHA256)
	p.click("Forget")
	p.wait("only the other device is still trusted", func() bool {
		list, err := p.a.KnownHosts()
		return err == nil && len(list) == 1 && !list[0].Revoked && list[0].SHA256 == rows[1].SHA256 &&
			p.sees(rows[1].Hosts) && !p.sees(rows[0].Hosts)
	})
	p.click("Done")
	p.click("Done")
	p.a.Disconnect(a.info.ID)
	p.wait("disconnected", func() bool { return a.info.State == "closed" })
	a.start()
	p.expect("Trust and connect")
	p.expect(rows[0].SHA256)
	p.click("Do not connect")
}

// Some devices share a host key. The inspected address must stay first
// after re-opening the profile, even when both fingerprints are identical.
func TestKnownHostsAfterProfileRestart(t *testing.T) {
	dir, ring := t.TempDir(), profileRing{}
	key := deviceRSA(t)
	first, _ := simulatedSwitch(t, switchConfig{signer: key})
	second, _ := simulatedSwitch(t, switchConfig{signer: key})
	p := atStart(t, dir, ring)
	p.expect("Create a local user")
	p.fill("Profile name", "Lab")
	p.click("Create user")
	p.click("Create without passphrase")
	attachUser(t, p)
	p.signIn(p.launch(first, false))
	p.signIn(p.launch(second, false))
	p.a.Shutdown()
	p.ProfileKey().Close()

	p = atStart(t, dir, ring)
	attachUser(t, p)
	rows, err := p.a.KnownHosts()
	if err != nil || len(rows) != 2 || rows[0].Hosts == rows[1].Hosts || rows[0].SHA256 != rows[1].SHA256 {
		t.Fatal("expected two saved addresses for the same key", rows, err)
	}
	device, other := first, second
	if first.Port < second.Port {
		device, other = second, first
	}
	v := p.launch(device, false)
	v.fit(120, 25)
	p.wait("reconnect without a trust prompt", func() bool { return v.info.State == "open" })
	p.securityDetails(v)
	p.expect("Known hosts")
	p.click("Known hosts")
	p.expect("Forget…")
	here := p.find(knownhosts.Normalize(fmt.Sprintf("%s:%d", device.Host, device.Port)))
	there := p.find(knownhosts.Normalize(fmt.Sprintf("%s:%d", other.Host, other.Port)))
	if here == nil || there == nil || here.at.Min.Y >= there.at.Min.Y {
		t.Fatal("wrong address selected for a shared device key")
	}
	p.size, p.scale = image.Pt(720, 480), 1.25
	p.look()
	if !p.sees("Review") || !p.sees("Forget…") || !p.sees("SHA-256") {
		t.Fatal("missing host controls in a small window", p.all())
	}
}

func deviceRSA(t *testing.T) ssh.Signer {
	t.Helper()
	priv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestConnectedHostSources(t *testing.T) {
	for _, source := range []string{"One-time", "OpenSSH"} {
		t.Run(source, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			key := deviceRSA(t)
			session, _ := simulatedSwitch(t, switchConfig{signer: key})
			addr := fmt.Sprintf("%s:%d", session.Host, session.Port)
			path := filepath.Join(home, ".ssh", "known_hosts")
			line := knownhosts.Line([]string{addr}, key.PublicKey()) + "\n"
			if source == "OpenSSH" {
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(line), 0600); err != nil {
					t.Fatal(err)
				}
			}
			p := sit(t)
			v := p.launch(session, false)
			v.fit(120, 25)
			if source == "One-time" {
				p.expect("Just this once")
				p.click("Just this once")
			}
			p.wait("connected", func() bool { return v.info.State == "open" })
			if rows, err := p.a.KnownHosts(); err != nil || len(rows) != 0 {
				t.Fatal("implicit trust saved", rows, err)
			}
			p.securityDetails(v)
			p.expect("Known hosts")
			p.click("Known hosts")
			p.wait("active host and source", func() bool { return p.sees(knownhosts.Normalize(addr)) && p.sees(source) })
			p.click("Review")
			p.expect(v.info.Info.HostKeySHA256)
			if p.sees("Forget…") {
				t.Fatal("cannot forget a key that was never saved here")
			}
			p.click("Revoke…")
			p.expect("Revoke this SSH key?")
			p.click("Revoke key")
			p.wait("revoked", func() bool { return p.sees("Revoked") })
			if rows, err := p.a.KnownHosts(); err != nil || len(rows) != 1 || !rows[0].Revoked || rows[0].SHA256 != v.info.Info.HostKeySHA256 {
				t.Fatal(rows, err)
			}
			p.click("Done")
			p.click("Done")
			p.a.Disconnect(v.info.ID)
			p.wait("disconnected", func() bool { return v.info.State == "closed" })
			v.start()
			p.expect("SSH connection blocked")
			p.expect(ssh.FingerprintSHA256(key.PublicKey()))
			if source == "OpenSSH" {
				if b, err := os.ReadFile(path); err != nil || string(b) != line {
					t.Fatal("external trust file changed", err)
				}
			}
		})
	}
}

func TestKnownHostsWhileSettingsOpen(t *testing.T) {
	p := sit(t)
	p.settings("Known hosts")
	p.expect("No keys in this profile")
	session, _ := simulatedSwitch(t, switchConfig{})
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("saved key while settings open", func() bool { return p.sees("Review") && p.sees("Trusted") })
	p.click("Review")
	p.expect(v.info.Info.HostKeySHA256)
	p.click("Revoke…")
	p.click("Revoke key")
	p.wait("revoked with no duplicate", func() bool { return p.sees("Revoked") && !p.sees("Trusted") && !p.sees("Forget…") })
}

func TestOneTimeHostDisconnect(t *testing.T) {
	p := sit(t)
	session, _ := simulatedSwitch(t, switchConfig{})
	v := p.launch(session, false)
	v.fit(120, 25)
	p.expect("Just this once")
	p.click("Just this once")
	p.wait("connected", func() bool { return v.info.State == "open" })
	p.settings("Known hosts")
	p.expect("One-time")
	p.click("Review")
	p.click("Revoke…")
	p.a.Disconnect(v.info.ID)
	p.wait("disconnected", func() bool { return v.info.State == "closed" })
	p.click("Revoke key")
	p.expect("This connection has ended")
	p.click("Cancel")
	p.click("Close")
	p.expect("No keys in this profile")
	if rows, err := p.a.KnownHosts(); err != nil || len(rows) != 0 {
		t.Fatal("an expired review changed the profile", rows, err)
	}
}
