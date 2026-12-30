package desktop

import (
	"strings"

	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Only the negotiated key exchange is described as post-quantum. The host
// signature and traffic cipher are negotiated separately.
func hybridName(kex string) string {
	switch kex {
	case ssh.KeyExchangeMLKEM768X25519:
		return "ML-KEM-768 + X25519"
	case ssh.KeyExchangeMLKEM768P256:
		return "ML-KEM-768 + P-256"
	case ssh.KeyExchangeMLKEM1024P384:
		return "ML-KEM-1024 + P-384"
	case ssh.KeyExchangeSNTRUP761X25519, ssh.KeyExchangeSNTRUP761X25519OpenSSH:
		return "sntrup761 + X25519"
	}
	return ""
}

func (t *tab) hasSecurity() bool {
	if t == nil || t.info.State != "open" {
		return false
	}
	switch t.info.Info.Protocol {
	case "", "local", "serial":
		return false
	}
	return true
}

func securityTitle(i transport.Info) string {
	switch {
	case !i.Encrypted:
		return "Unencrypted connection"
	case len(i.Weak) > 0:
		return "Weak algorithms in use"
	case i.PostQuantum:
		return "Post-quantum key exchange"
	default:
		return "Encrypted connection"
	}
}

func securityDescription(i transport.Info) string {
	switch {
	case !i.Encrypted:
		return "Anyone who can see the network traffic can read the data you send and receive, including passwords."
	case len(i.Weak) > 0:
		return "This connection uses obsolete algorithms. Update the server or choose stronger algorithms before sending sensitive data."
	case i.PostQuantum:
		method := "a post-quantum algorithm"
		if name := hybridName(i.KeyExchange); name != "" {
			method = name
		}
		return "SSH uses " + method + " to establish session keys. This helps protect recorded traffic from future quantum attacks. The cipher encrypts traffic and the host key identifies the server."
	case i.KeyExchange != "":
		return "SSH uses a classical key exchange to establish session keys. The cipher encrypts traffic and the host key identifies the server."
	default:
		return "Traffic between this computer and the server is encrypted."
	}
}

func integrity(cipher, mac string) string {
	if mac == "" {
		switch cipher {
		case ssh.CipherAES128GCM, ssh.CipherAES256GCM, ssh.CipherChaCha20Poly1305:
			return "Built into the cipher (AEAD)"
		}
	}
	return mac
}

// Use the same wire names and directions in both connection dialogs and
// their clipboard output. A missing algorithm is not a negotiated value.
func securityRows(i transport.Info, row func(string, string)) {
	row("Key exchange", i.KeyExchange)
	pair := func(name, out, in string) {
		if out == in {
			row(name, out)
			return
		}
		row("Outgoing "+strings.ToLower(name), out)
		row("Incoming "+strings.ToLower(name), in)
	}
	pair("Cipher", i.CipherOut, i.CipherIn)
	pair("Integrity", integrity(i.CipherOut, i.MACOut), integrity(i.CipherIn, i.MACIn))
	row("Host key", i.HostKeyAlgo)
	row("Fingerprint", first(i.SSHHost.SHA256, i.HostKeySHA256))
	row("Trust at login", string(i.SSHHost.Source))
	if i.SSHHost.SHA256 != "" && i.HostKeySHA256 != i.SSHHost.SHA256 {
		row("Certificate", i.HostKeySHA256)
	}
}

func (f *form) detailRow(name, value string) {
	y := f.next(0)
	f.text1(f.x, y, 150, 18, f.sub, name)
	f.y = y + max(18, f.para(f.x+154, y, f.w-154, 13, f.fg, value, name == "Fingerprint"))
}

func (u *UI) securityDetails(t *tab) {
	if !t.hasSecurity() {
		return
	}
	// Keep the displayed fingerprint and both copy actions bound to the
	// connection the user inspected, even if the same tab reconnects.
	valid := u.guard(t)
	i := t.info.Info
	title, description := securityTitle(i), securityDescription(i)
	if u.security.Strict() && len(i.Weak) != 0 {
		title = "SSH maintenance exception"
		description = "This terminal uses obsolete algorithms. Complete the maintenance task and disconnect. File transfers are disabled. Reconnecting requires modern SSH."
	}
	var rows [][2]string
	var report strings.Builder
	report.WriteString(title + "\n")
	add := func(name, value string) {
		if value != "" {
			rows = append(rows, [2]string{name, value})
			report.WriteString(name + ": " + value + "\n")
		}
	}
	add("Protocol", protocolName(i.Protocol))
	add("Server software", i.ServerVersion)
	securityRows(i, add)
	add("Weak algorithms", strings.Join(i.Weak, ", "))

	d := u.show("Connection security · " + t.title())
	d.width = 640
	d.accept = "Done"
	d.body = func(f *form) {
		if !valid() {
			f.warns("This connection has ended. These details belong to the previous connection.")
		}
		f.state(title, func(f *form) {
			if !i.Encrypted || len(i.Weak) > 0 {
				f.warns(description)
			} else {
				f.plain(description)
			}
		})
		for _, row := range rows {
			f.detailRow(row[0], row[1])
			f.gap = 8
		}
	}
	d.left = []btn{{name: "Copy details", icon: "copy", fn: func() { u.copy(report.String()) }}}
	if fingerprint := first(i.SSHHost.SHA256, i.HostKeySHA256); fingerprint != "" {
		device := hostRef{i.SSHHost.Address, fingerprint}
		d.left = append(d.left, btn{name: "Copy fingerprint", icon: "key", fn: func() { u.copy(fingerprint) }}, btn{name: "Known hosts", fn: func() { u.showSettings("Known hosts", device) }})
	}
}
