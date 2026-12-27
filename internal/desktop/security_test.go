package desktop

import (
	"image"
	"strings"
	"testing"

	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func TestConnectionSecurityBadge(t *testing.T) {
	s, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(s, false)
	p.signIn(v)
	p.look()
	i := v.info.Info
	if !i.PostQuantum || i.HostKeySHA256 == "" || i.CipherOut == "" || hybridName(i.KeyExchange) == "" {
		t.Fatalf("incomplete negotiation: %+v", i)
	}
	p.click("Post-quantum key exchange · " + hybridName(i.KeyExchange))
	if _, _, ok := p.router.WriteClipboard(); ok || p.clipWrite != "" {
		t.Fatal("opening the security dialog wrote to the clipboard")
	}
	for _, field := range []string{i.HostKeySHA256, i.HostKeyAlgo, i.CipherOut, i.KeyExchange, "Copy fingerprint", "Copy details"} {
		if !p.sees(field) {
			t.Fatalf("missing %s in %s", field, p.all())
		}
	}
	p.click("Copy details")
	_, data, ok := p.router.WriteClipboard()
	report := string(data)
	if !ok || !strings.Contains(report, i.HostKeySHA256) || !strings.Contains(report, i.KeyExchange) ||
		!strings.Contains(report, i.CipherOut) || strings.Contains(report, s.Host) || strings.Contains(report, s.Username+"@") {
		t.Fatalf("security details: %q", report)
	}
	p.click("Copy fingerprint")
	if _, data, ok = p.router.WriteClipboard(); !ok || string(data) != i.HostKeySHA256 {
		t.Fatalf("fingerprint: %q", data)
	}
	p.click("Done")
	if _, _, ok := p.router.WriteClipboard(); ok || p.top() != nil {
		t.Fatal("Done must dismiss without copying")
	}

	// The header falls back to a lock when even the shorter label won't fit.
	p.size = image.Pt(600, 620)
	p.look()
	if p.reads("Post-quantum key exchange") {
		t.Fatal("wide label still visible on a narrow tile")
	}
	p.press(p.stage.Max.X-72, p.stage.Min.Y+16, pointer.ButtonPrimary, 0)
	p.expect("Copy fingerprint")
	p.click("Done")
	p.command("connection-security")
	p.expect("Copy details")
	p.a.Disconnect(v.info.ID)
	p.expect("This connection has ended")
	p.click("Copy fingerprint")
	if _, data, ok = p.router.WriteClipboard(); !ok || string(data) != i.HostKeySHA256 {
		t.Fatalf("connection changed while inspecting fingerprint: %q", data)
	}
}

func TestConnectionSecurityVariants(t *testing.T) {
	for _, tc := range []struct {
		info  transport.Info
		title string
	}{
		{transport.Info{Protocol: "serial"}, ""},
		{transport.Info{Protocol: "local"}, ""},
		{transport.Info{Protocol: "telnet"}, "Unencrypted connection"},
		{transport.Info{Protocol: "ftps", Encrypted: true}, "Encrypted connection"},
		{transport.Info{Protocol: "ssh", Encrypted: true, KeyExchange: "curve25519-sha256"}, "Encrypted connection"},
		{transport.Info{Protocol: "ssh", Encrypted: true, PostQuantum: true, Weak: []string{"ssh-rsa"}}, "Weak algorithms in use"},
	} {
		v := &tab{info: app.TabInfo{State: "open", Info: tc.info}}
		label := ""
		if v.hasSecurity() {
			label = securityTitle(v.info.Info)
		}
		if label != tc.title {
			t.Fatalf("%+v gave %q", tc.info, label)
		}
		v.info.State = "closed"
		if v.hasSecurity() {
			t.Fatal("closed connection offered security details")
		}
	}
	i := transport.Info{CipherIn: ssh.CipherAES128GCM, CipherOut: ssh.CipherAES128CTR, MACOut: "hmac-sha2-256"}
	got := map[string]string{}
	securityRows(i, func(k, v string) { got[k] = v })
	if got["Incoming cipher"] != i.CipherIn || got["Outgoing cipher"] != i.CipherOut ||
		!strings.Contains(got["Incoming integrity"], "AEAD") || got["Outgoing integrity"] != i.MACOut {
		t.Fatalf("directional algorithms: %v", got)
	}
}
