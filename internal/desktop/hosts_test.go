package desktop

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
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
