package desktop

import (
	"fmt"
	"image"
	"testing"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// changed connects to a switch that shows another key than the trusted one.
func changed(t *testing.T) (p *person, v *tab, before, after string) {
	t.Helper()
	old, next := deviceRSA(t), deviceRSA(t)
	s, _ := simulatedSwitch(t, switchConfig{signer: old, rotateTo: next})
	p = sit(t)
	v = p.launch(s, false)
	p.signIn(v)
	p.a.Disconnect(v.info.ID)
	p.wait("disconnected", func() bool { return v.info.State == "closed" })
	v.start()
	p.expect("has changed")
	return p, v, ssh.FingerprintSHA256(old.PublicKey()), ssh.FingerprintSHA256(next.PublicKey())
}

const knowsWhy = "I know why this key changed"

func (p *person) trusts(want string) {
	p.t.Helper()
	rows, err := p.a.KnownHosts()
	if err != nil || len(rows) != 1 || rows[0].SHA256 != want || rows[0].Revoked {
		p.t.Fatalf("trusted now: %+v, %v", rows, err)
	}
}

func TestChangedKeyIsConfirmed(t *testing.T) {
	p, v, before, after := changed(t)
	p.expect("No password was sent")
	// Nobody has to copy, type or compare anything to see which is which.
	old, now := p.find(before), p.find(after)
	if old == nil || now == nil || p.find("OLD KEY") == nil || p.find("NEW KEY") == nil {
		t.Fatal("does not show the old and the new key")
	}
	for _, s := range []string{"Copy fingerprint", "Copy command", "Trust the new key", "Just this once"} {
		if p.sees(s) {
			t.Fatalf("offers %q", s)
		}
	}
	press := func() {
		t.Helper()
		for _, s := range []string{"Replace old key", "Connect once"} {
			p.click(s)
			if d := p.top(); d == nil || d.askID == "" || v.online() {
				t.Fatalf("%q works without a confirmation", s)
			}
		}
		p.trusts(before)
	}
	// Keys that were meant for the terminal answer nothing.
	for _, k := range []key.Name{key.NameReturn, key.NameSpace, "Y"} {
		p.key(k, 0)
	}
	p.expect("has changed")
	press()
	p.click(knowsWhy)
	p.click(knowsWhy) // and off again
	press()
	p.click(knowsWhy)
	p.expect("deletes the old one")
	p.click("Replace old key")
	p.wait("connected", func() bool { return v.info.State == "open" })
	p.trusts(after)
}

func TestChangedKeyOnce(t *testing.T) {
	p, v, before, _ := changed(t)
	p.click(knowsWhy)
	p.click("Connect once")
	p.wait("connected", func() bool { return v.info.State == "open" })
	p.trusts(before)
}

func TestChangedKeyRefused(t *testing.T) {
	for _, sure := range []bool{false, true} {
		t.Run(fmt.Sprint("confirmed=", sure), func(t *testing.T) {
			p, v, before, _ := changed(t)
			if sure {
				p.click(knowsWhy)
			}
			p.click("Do not connect")
			p.wait("closed", func() bool { return v.info.State == "closed" })
			p.trusts(before)
		})
	}
}

func TestChangedKeyBlocked(t *testing.T) {
	p, v, _, after := changed(t)
	p.click("Block new key…")
	p.expect("Block the presented key?")
	p.click("Block and disconnect")
	p.wait("blocked", func() bool { return v.info.State == "closed" })
	rows, err := p.a.KnownHosts()
	blocked := false
	for _, r := range rows {
		blocked = blocked || r.Revoked && r.SHA256 == after
	}
	if err != nil || !blocked {
		t.Fatal(rows, err)
	}
}

// Everything can be reached in a small window with large letters.
func TestChangedKeySmallWindow(t *testing.T) {
	p, _, _, _ := changed(t)
	p.size, p.scale = image.Pt(720, 480), 1.25
	p.look()
	for _, s := range []string{"Do not connect", "Connect once", "Replace old key", "Block new key…", "OLD KEY", "NEW KEY"} {
		if w := p.find(s); w == nil || w.need > w.room {
			t.Errorf("%q is cut off", s)
		}
	}
	p.click(knowsWhy)
	p.expect("deletes the old one")
}

// The old key can stand in the file of OpenSSH, which stays as it is.
func TestChangedKeyOfOpenSSH(t *testing.T) {
	const old, older = "ssh-ed25519 SHA256:n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg", "ssh-ed25519 SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU"
	for _, c := range []struct {
		host           string
		known, outside []string
		button, shows  string
	}{
		{"192.0.2.7:2222", []string{old}, []string{old}, "Trust new key", `ssh-keygen -R "[192.0.2.7]:2222"`},
		{"sw1.test:22", []string{old, older}, []string{older}, "Replace old key", `ssh-keygen -R "sw1.test"`},
		{"[2001:db8::7]:22", []string{old}, []string{old}, "Trust new key", `ssh-keygen -R "2001:db8::7"`},
		{"$(id):22", []string{old}, []string{old}, "Trust new key", ""},
	} {
		p := sit(t)
		p.ask(map[string]any{"id": "x", "tab": "", "kind": "hostkey", "question": transport.HostKeyQuestion{
			Host: c.host, KeyType: "ssh-ed25519", SHA256: "SHA256:uU0nuZNNPgilLlLX2n2r+sSE7+N6U4DukIj3rOLvzek", Changed: true, Known: c.known, Outside: c.outside,
		}})
		p.look()
		p.click(knowsWhy)
		p.expect("in ~/.ssh/known_hosts")
		p.expect("The old key stays trusted until you remove it there")
		if !p.sees(c.button) || c.shows != "" && !p.reads(c.shows) || p.reads("ssh-keygen -R") != (c.shows != "") || p.reads("deletes the old one") {
			t.Errorf("%s: shows\n%s", c.host, p.all())
		}
	}
}

// A key of another type stands beside the old one. A certificate of a web
// service has no command that shows its key.
func TestChangedKeyOfAnotherType(t *testing.T) {
	p := sit(t)
	p.ask(map[string]any{"id": "x", "tab": "", "kind": "hostkey", "question": transport.HostKeyQuestion{
		Host: "netbox.test:443", KeyType: "ssh-rsa", SHA256: "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU", Changed: true, Known: []string{"ssh-ed25519 SHA256:n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg"},
	}})
	p.look()
	if p.sees("Replace old key") || !p.sees("Trust new key") {
		t.Error("says that the old key is replaced")
	}
	p.click(knowsWhy)
	p.expect("is of another type and stays")
	p.click("How to check the new key")
	p.expect("ask its owner over another channel")
	if p.reads("ssh-keygen") {
		t.Error("shows a command of OpenSSH")
	}
}
