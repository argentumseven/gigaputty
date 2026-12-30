package transport

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ocsp"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// party has a key and a certificate for it.
type party struct {
	key  crypto.Signer
	cert *x509.Certificate
	by   *party
}

func newKey(t *testing.T, kind string) crypto.Signer {
	t.Helper()
	var k crypto.Signer
	var err error
	switch kind {
	case "p256":
		k, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "p384":
		k, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	case "p521":
		k, err = ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	case "ed25519":
		_, k, err = ed25519.GenerateKey(rand.Reader)
	case "rsa3072":
		k, err = rsa.GenerateKey(rand.Reader, 3072)
	default:
		k, err = rsa.GenerateKey(rand.Reader, 2048)
	}
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (p *party) issue(t *testing.T, name, kind string, change func(*x509.Certificate)) *party {
	t.Helper()
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	c := &x509.Certificate{
		SerialNumber: serial.Add(serial, big.NewInt(1)), Subject: pkix.Name{CommonName: name, Organization: []string{"Lab"}},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature,
	}
	if change != nil {
		change(c)
	}
	out := &party{key: newKey(t, kind), by: p}
	parent, key := c, out.key
	if p != nil {
		parent, key = p.cert, p.key
	}
	der, err := x509.CreateCertificate(rand.Reader, c, parent, out.key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	if out.cert, err = x509.ParseCertificate(der); err != nil {
		t.Fatal(err)
	}
	return out
}

func isCA(c *x509.Certificate) {
	c.IsCA, c.BasicConstraintsValid, c.KeyUsage = true, true, x509.KeyUsageCertSign|x509.KeyUsageCRLSign
}

func forServer(names ...string) func(*x509.Certificate) {
	return func(c *x509.Certificate) {
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		for _, n := range names {
			if ip := net.ParseIP(n); ip != nil {
				c.IPAddresses = append(c.IPAddresses, ip)
			} else {
				c.DNSNames = append(c.DNSNames, n)
			}
		}
	}
}

func forUser(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth} }

func certPEM(list ...*x509.Certificate) (out []byte) {
	for _, c := range list {
		out = append(out, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	return out
}

func (p *party) keyPEM(t *testing.T) []byte {
	der, err := x509.MarshalPKCS8PrivateKey(p.key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func (p *party) revoke(t *testing.T, until time.Duration, extra []pkix.Extension, list ...*party) []byte {
	t.Helper()
	l := &x509.RevocationList{Number: big.NewInt(1), ThisUpdate: time.Now().Add(-2 * time.Hour), NextUpdate: time.Now().Add(until), ExtraExtensions: extra}
	for _, x := range list {
		l.RevokedCertificateEntries = append(l.RevokedCertificateEntries, x509.RevocationListEntry{SerialNumber: x.cert.SerialNumber, RevocationTime: time.Now().Add(-time.Hour)})
	}
	der, err := x509.CreateRevocationList(rand.Reader, l, p.cert, p.key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func put(t *testing.T, path string, data []byte) string {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func hasX509(list []string) bool { return slices.ContainsFunc(list, ssh.IsX509) }

// What a certificate of a server has to be like before nobody is asked.
func TestServerCertificateRules(t *testing.T) {
	root := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	sub := root.issue(t, "Lab Sub", "p384", isCA)
	other := (*party)(nil).issue(t, "Somebody else", "p256", isCA)
	good := sub.issue(t, "r1", "p256", forServer("r1.lab", "10.1.2.3", "*.sw.lab"))
	with := func(more func(*x509.Certificate)) *party {
		return sub.issue(t, "r1", "p256", func(c *x509.Certificate) { forServer("r1.lab")(c); more(c) })
	}
	respond := func(status int, by *party, signer *party, until time.Duration) []byte {
		r := ocsp.Response{Status: status, SerialNumber: good.cert.SerialNumber, ThisUpdate: time.Now().Add(-time.Hour), NextUpdate: time.Now().Add(until), RevokedAt: time.Now().Add(-time.Hour)}
		if signer != by {
			r.Certificate = signer.cert
		}
		raw, err := ocsp.CreateResponse(by.cert, signer.cert, r, signer.key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	responder := sub.issue(t, "Status", "p256", func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageOCSPSigning} })
	scope := []pkix.Extension{{Id: oidCRLScope, Critical: true, Value: []byte{0x30, 0x03, 0x81, 0x01, 0xff}}}
	empty := [][]byte{sub.revoke(t, time.Hour, nil), root.revoke(t, time.Hour, nil)}

	for name, x := range map[string]struct {
		host    string
		who     *party
		chain   []*x509.Certificate // nil = the usual one
		lists   [][]byte
		stapled [][]byte
		need    bool
		want    string // "" = trusted
		revoked bool
	}{
		"by name":                 {host: "r1.lab"},
		"by address":              {host: "10.1.2.3"},
		"by pattern":              {host: "x.sw.lab"},
		"upper case":              {host: "R1.LAB"},
		"another name":            {host: "r2.lab", want: "It is for r1.lab, *.sw.lab, 10.1.2.3, not for r2.lab."},
		"another address":         {host: "10.1.2.4", want: "not for 10.1.2.4"},
		"pattern is one level":    {host: "a.b.sw.lab", want: "not for"},
		"no names":                {host: "r1", who: sub.issue(t, "r1", "p256", nil), want: "names no server"},
		"link in between missing": {host: "r1.lab", chain: []*x509.Certificate{good.cert}, want: "It names Lab Sub"},
		"unknown authority":       {host: "r1.lab", who: other.issue(t, "r1", "p256", forServer("r1.lab")), want: "No authority that you trust"},
		"signs itself":            {host: "r1.lab", who: (*party)(nil).issue(t, "r1", "p256", forServer("r1.lab")), want: "No authority that you trust"},
		"signed by a server":      {host: "r2.lab", who: good.issue(t, "r2", "p256", forServer("r2.lab")), chain: nil, want: "o"},
		"expired":                 {host: "r1.lab", who: with(func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) }), want: "expired on"},
		"too early":               {host: "r1.lab", who: with(func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Hour) }), want: "not valid before"},
		"for clients":             {host: "r1.lab", who: with(forClientsOnly), want: "not made for servers"},
		"for SSH servers": {host: "r1.lab", who: with(func(c *x509.Certificate) {
			c.ExtKeyUsage, c.UnknownExtKeyUsage = nil, []asn1.ObjectIdentifier{oidServerSSH}
		})},
		"for SSH clients": {host: "r1.lab", who: with(func(c *x509.Certificate) {
			c.ExtKeyUsage, c.UnknownExtKeyUsage = nil, []asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 21}}
		}), want: "not made for servers"},
		"for anything":     {host: "r1.lab", who: with(func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageAny} })},
		"no purpose given": {host: "r1.lab", who: with(func(c *x509.Certificate) { c.ExtKeyUsage = nil })},
		"no signatures":    {host: "r1.lab", who: with(func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageKeyEncipherment }), want: "not made for signatures"},
		"unknown critical rule": {host: "r1.lab", who: with(func(c *x509.Certificate) {
			c.ExtraExtensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{1, 2, 3, 4}, Critical: true, Value: []byte{5, 0}}}
		}), want: "cannot be verified"},
		"empty list":               {host: "r1.lab", lists: empty},
		"revoked":                  {host: "r1.lab", lists: [][]byte{sub.revoke(t, time.Hour, nil, good)}, want: "The certificate of r1 was revoked by Lab Sub.", revoked: true},
		"revoked, wrong name":      {host: "r2.lab", lists: [][]byte{sub.revoke(t, time.Hour, nil, good)}, want: "revoked", revoked: true},
		"revoked, list is old":     {host: "r1.lab", lists: [][]byte{sub.revoke(t, -time.Hour, nil, good)}, want: "revoked", revoked: true},
		"revoked, partial list":    {host: "r1.lab", lists: [][]byte{sub.revoke(t, time.Hour, scope, good)}, want: "revoked", revoked: true},
		"authority revoked":        {host: "r1.lab", lists: [][]byte{root.revoke(t, time.Hour, nil, sub)}, want: "The certificate of Lab Sub was revoked by Lab Root.", revoked: true},
		"list of somebody else":    {host: "r1.lab", lists: [][]byte{other.revoke(t, time.Hour, nil, good)}},
		"needs a list, has none":   {host: "r1.lab", need: true, want: "no current revocation list"},
		"needs a list, has it":     {host: "r1.lab", need: true, lists: empty},
		"needs a list, has half":   {host: "r1.lab", need: true, lists: empty[:1], want: "no current revocation list"},
		"needs a list, it is old":  {host: "r1.lab", need: true, lists: [][]byte{sub.revoke(t, -time.Minute, nil), empty[1]}, want: "no current revocation list"},
		"needs a list, has a part": {host: "r1.lab", need: true, lists: [][]byte{sub.revoke(t, time.Hour, scope), empty[1]}, want: "no current revocation list"},
		"statement":                {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Good, sub, sub, time.Hour)}},
		"statement of a deputy":    {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Good, sub, responder, time.Hour)}},
		"statement is old":         {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Good, sub, sub, -time.Minute)}, want: "no current revocation list"},
		"statement by itself":      {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Good, sub, good, time.Hour)}, want: "no current revocation list"},
		"statement of a stranger":  {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Good, sub, other, time.Hour)}, want: "no current revocation list"},
		"statement: unknown":       {host: "r1.lab", need: true, lists: empty[1:], stapled: [][]byte{respond(ocsp.Unknown, sub, sub, time.Hour)}, want: "no current revocation list"},
		"statement: revoked":       {host: "r1.lab", stapled: [][]byte{respond(ocsp.Revoked, sub, sub, time.Hour)}, want: "revoked", revoked: true},
		"revoked in one of two":    {host: "r1.lab", lists: [][]byte{sub.revoke(t, time.Hour, nil, good)}, stapled: [][]byte{respond(ocsp.Good, sub, sub, time.Hour)}, want: "revoked", revoked: true},
		"garbage instead":          {host: "r1.lab", stapled: [][]byte{[]byte("nothing")}},
	} {
		t.Run(name, func(t *testing.T) {
			if x.who == nil {
				x.who = good
			}
			if x.chain == nil {
				x.chain = []*x509.Certificate{x.who.cert, sub.cert}
				if x.who.by != nil && x.who.by != sub {
					x.chain = []*x509.Certificate{x.who.cert, x.who.by.cert, sub.cert}
				}
			}
			tr := &trust{roots: x509.NewCertPool(), needList: x.need}
			tr.roots.AddCert(root.cert)
			for _, l := range x.lists {
				r, err := parseRevocations(l)
				if err != nil {
					t.Fatal(err)
				}
				tr.lists = append(tr.lists, r)
			}
			err := tr.check(x.host, x.chain, x.stapled, time.Now())
			_, revoked := err.(errRevoked)
			if x.want == "" && err != nil || x.want != "" && (err == nil || !strings.Contains(err.Error(), x.want)) || revoked != x.revoked {
				t.Errorf("got %v, want %q", err, x.want)
			}
		})
	}
	// A certificate that this computer distrusts is refused, and so is all that
	// such an authority signed.
	for _, bad := range []*x509.Certificate{good.cert, sub.cert, root.cert} {
		tr := &trust{roots: x509.NewCertPool(), distrusted: map[string]bool{certID(bad): true}}
		tr.roots.AddCert(root.cert)
		if _, ok := tr.check("r1.lab", []*x509.Certificate{good.cert, sub.cert}, nil, time.Now()).(errRevoked); !ok {
			t.Errorf("%s is distrusted and did not matter", bad.Subject.CommonName)
		}
	}
}

func forClientsOnly(c *x509.Certificate) {
	c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
}

// The connection as a whole: who is asked what, and what is remembered.
func TestServerWithCertificate(t *testing.T) {
	root := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	sub := root.issue(t, "Lab Sub", "p256", isCA)
	srv := sub.issue(t, "r1", "p256", forServer("127.0.0.1"))
	inner, _ := ssh.NewSignerFromSigner(srv.key)
	host, err := ssh.NewX509Signer(ssh.X509AlgoECDSA256, []*x509.Certificate{srv.cert, sub.cert}, inner, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := ssh.ServerConfig{}
	cfg.AddHostKey(host)
	d := startDevice(t, cfg, "pw")
	dir := t.TempDir()
	ca := put(t, filepath.Join(dir, "root.crt"), certPEM(root.cert))
	list := put(t, filepath.Join(dir, "lists", "sub.crl"), sub.revoke(t, time.Hour, nil))

	open := func(change func(*Options)) (*fakePrompter, *Options, Info, error) {
		o, p := quick(t, d, "admin")
		p.secret = "pw"
		o.Hosts.Authorities = filepath.Join(filepath.Dir(o.Hosts.Path), "authorities")
		if change != nil {
			change(o)
		}
		c, err := Open(context.Background(), o)
		if err != nil {
			return p, o, Info{}, err
		}
		defer c.Close()
		return p, o, c.Info(), nil
	}
	trusted := func(o *Options) {
		if n, err := o.Hosts.AddX509(ca); err != nil || n != 1 {
			t.Fatal(n, err)
		}
	}
	// Nobody vouches for it: the user sees the certificate, and only the key is
	// remembered.
	only := func(o *Options) {
		o.Session.SSH.Algorithms, o.Session.SSH.Custom = "custom", model.AlgorithmSet{HostKeys: []string{ssh.X509AlgoECDSA256}}
	}
	p, o, pin, err := open(only)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.hostKeys) != 1 || p.hostKeys[0].Certificate == nil || p.hostKeys[0].KeyType != ssh.KeyAlgoECDSA256 ||
		p.hostKeys[0].Certificate.Subject != "r1" || p.hostKeys[0].Certificate.Issuer != "Lab Sub" || !strings.Contains(p.hostKeys[0].Certificate.Problem, "No authority") {
		t.Errorf("%+v", p.hostKeys)
	}
	want := ssh.FingerprintSHA256(inner.PublicKey())
	if rows, err := o.Hosts.List(); err != nil || len(rows) != 1 || rows[0].SHA256 != want ||
		pin.SSHHost.Source != HostProfile || pin.SSHHost.SHA256 != want || pin.HostKeySHA256 == want {
		t.Fatalf("certificate and saved host key identities: %v %v %v", pin, rows, err)
	}
	c, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if len(p.hostKeys) != 1 {
		t.Error("asked again for a key that is known")
	}
	// Its authority is trusted: no question, although the server has a plain key
	// too, and nothing is written down.
	p, o, info, err := open(trusted)
	if err != nil || len(p.hostKeys) != 0 || info.HostKeyAlgo != ssh.X509AlgoECDSA256 {
		t.Errorf("%v, asked %+v, used %s", err, p.hostKeys, info.HostKeyAlgo)
	}
	if info.SSHHost.Source != HostX509 || info.SSHHost.SHA256 != want {
		t.Fatalf("X.509 server identity: %v", info)
	}
	if known, _ := o.Hosts.List(); len(known) != 0 {
		t.Errorf("remembered %+v", known)
	}
	// Without any authority the plain key is used, as before.
	if p, _, info, err = open(nil); err != nil || info.HostKeyAlgo != ssh.KeyAlgoED25519 || p.hostKeys[0].Certificate != nil {
		t.Errorf("%v, used %s", err, info.HostKeyAlgo)
	}
	// Revoked: nobody is asked.
	put(t, list, sub.revoke(t, time.Hour, nil, srv))
	if p, _, _, err = open(func(o *Options) { trusted(o); o.Settings.Authorities.Lists = filepath.Dir(list) }); err == nil || !strings.Contains(err.Error(), "revoked by Lab Sub") || len(p.hostKeys) != 0 {
		t.Errorf("%v, asked %+v", err, p.hostKeys)
	}
	// The list is read again when it changes.
	put(t, list, append(sub.revoke(t, 2*time.Hour, nil), []byte{}...))
	if _, _, _, err = open(func(o *Options) { trusted(o); o.Settings.Authorities.Lists = filepath.Dir(list) }); err != nil {
		t.Error(err)
	}
	// A list that is broken or gone does not pass for an empty one.
	put(t, list, []byte("broken"))
	for _, path := range []string{list, filepath.Dir(list), filepath.Join(dir, "gone")} {
		if p, _, _, err = open(func(o *Options) { trusted(o); o.Settings.Authorities.Lists = path }); err == nil || !strings.Contains(err.Error(), "cannot be checked") || len(p.hostKeys) != 0 {
			t.Errorf("%s: %v, asked %+v", path, err, p.hostKeys)
		}
	}
	// A key that the user marked as revoked stays refused.
	if _, _, _, err = open(func(o *Options) {
		trusted(o)
		put(t, o.Hosts.Path, []byte("@revoked * "+string(ssh.MarshalAuthorizedKey(inner.PublicKey()))))
	}); err == nil || !strings.Contains(err.Error(), "marked as revoked") {
		t.Error(err)
	}
}

func TestAuthorityFiles(t *testing.T) {
	root := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	sub := root.issue(t, "Lab Sub", "p256", isCA)
	srv := sub.issue(t, "r1", "p256", forServer("r1"))
	dir := t.TempDir()
	h := &HostStore{Path: filepath.Join(dir, "known_hosts"), Authorities: filepath.Join(dir, "authorities")}
	if n, err := h.AddX509(put(t, filepath.Join(dir, "both.pem"), certPEM(root.cert, sub.cert))); n != 2 || err != nil {
		t.Error(n, err)
	}
	if n, err := h.AddX509(put(t, filepath.Join(dir, "root.der"), root.cert.Raw)); n != 0 || err != nil {
		t.Error("the same one again:", n, err)
	}
	for name, data := range map[string][]byte{
		"not an authority": certPEM(srv.cert), "no certificate": []byte("hello"), "PFX": {0x30, 0x03, 0x02, 0x01, 0x03}, "no certificate ": srv.keyPEM(t),
	} {
		if _, err := h.AddX509(put(t, filepath.Join(dir, "bad"), data)); err == nil || !strings.Contains(err.Error(), strings.TrimSpace(name)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	list, err := h.ListX509()
	if err != nil || len(list) != 2 || list[0].Subject != "Lab Root" || list[1].Issuer != "Lab Root" {
		t.Errorf("%+v %v", list, err)
	}
	for _, id := range []string{"", "..", "../known_hosts", strings.Repeat("a", 64)} {
		if h.RemoveX509(id) == nil {
			t.Errorf("removed %q", id)
		}
	}
	if err := h.RemoveX509(list[0].ID); err != nil {
		t.Error(err)
	}
	if list, _ = h.ListX509(); len(list) != 1 {
		t.Errorf("%+v", list)
	}
	// Forgetting the servers leaves the authorities alone, unless they are meant.
	if n, err := h.Clear(false); n != 0 || err != nil {
		t.Error(n, err)
	}
	if n, err := h.Clear(true); n != 1 || err != nil {
		t.Error(n, err)
	}
	if list, _ = h.ListX509(); len(list) != 0 {
		t.Errorf("%+v", list)
	}
	// The bundles that authorities hand out, made by somebody else's program.
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl is not installed")
	}
	for _, form := range []string{"PEM", "DER"} {
		out := filepath.Join(dir, "all.p7b")
		if msg, err := exec.Command("openssl", "crl2pkcs7", "-nocrl", "-certfile", filepath.Join(dir, "both.pem"), "-outform", form, "-out", out).CombinedOutput(); err != nil {
			t.Fatal(string(msg))
		}
		h := &HostStore{Authorities: filepath.Join(dir, "from "+form)}
		if n, err := h.AddX509(out); n != 2 || err != nil {
			t.Errorf("%s: %d %v", form, n, err)
		}
	}
}

// Lists as OpenSSL makes them, of version 1 and 2 and as PEM and DER.
func TestListsOfOpenSSL(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("openssl is not installed")
	}
	root := (*party)(nil).issue(t, "Lab Root", "rsa2048", isCA)
	bad, good := root.issue(t, "r1", "p256", forServer("r1")), root.issue(t, "r2", "p256", forServer("r2"))
	other := (*party)(nil).issue(t, "Lab Root", "rsa2048", isCA)
	silent := *root.cert
	silent.KeyUsage = x509.KeyUsageCertSign
	dir := t.TempDir()
	put(t, filepath.Join(dir, "ca.crt"), certPEM(root.cert))
	put(t, filepath.Join(dir, "ca.key"), root.keyPEM(t))
	put(t, filepath.Join(dir, "bad.crt"), certPEM(bad.cert))
	put(t, filepath.Join(dir, "index.txt"), nil)
	put(t, filepath.Join(dir, "number"), []byte("01\n"))
	put(t, filepath.Join(dir, "conf"), []byte("[ca]\ndefault_ca=c\n[c]\ndatabase=index.txt\ndefault_md=sha256\ncrlnumber=number\n[ext]\nauthorityKeyIdentifier=keyid\n"))
	do := func(args ...string) {
		t.Helper()
		c := exec.Command("openssl", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatal(string(out))
		}
	}
	ca := []string{"ca", "-config", "conf", "-keyfile", "ca.key", "-cert", "ca.crt"}
	do(append(ca, "-revoke", "bad.crt", "-crl_reason", "keyCompromise")...)
	do(append(ca, "-gencrl", "-crldays", "3", "-crlexts", "ext", "-out", "two.crl")...)
	os.WriteFile(filepath.Join(dir, "conf"), []byte("[ca]\ndefault_ca=c\n[c]\ndatabase=index.txt\ndefault_md=sha256\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "index.txt"), []byte(strings.ReplaceAll(string(must(os.ReadFile(filepath.Join(dir, "index.txt")))), ",keyCompromise", "")), 0o600)
	do(append(ca, "-gencrl", "-crldays", "3", "-out", "one.crl")...)
	do("crl", "-in", "one.crl", "-outform", "DER", "-out", "one.der")
	for name, version1 := range map[string]bool{"one.crl": true, "one.der": true, "two.crl": false} {
		r, err := parseRevocations(must(os.ReadFile(filepath.Join(dir, name))))
		if err != nil {
			t.Fatal(name, err)
		}
		if (r.old != nil) != version1 || !r.whole || len(r.serials) != 1 {
			t.Errorf("%s: %+v", name, r)
		}
		tr := &trust{lists: []*revocations{r}}
		if revoked, sure := tr.revoked(bad.cert, root.cert, nil, time.Now()); !revoked || !sure {
			t.Errorf("%s: the revoked one passes", name)
		}
		if revoked, sure := tr.revoked(good.cert, root.cert, nil, time.Now()); revoked || !sure {
			t.Errorf("%s: %v %v for the good one", name, revoked, sure)
		}
		// The same name, but another key, or no permission to publish lists.
		for _, by := range []*x509.Certificate{other.cert, &silent} {
			if revoked, sure := tr.revoked(good.cert, by, nil, time.Now()); revoked || sure {
				t.Errorf("%s: a list counts that its authority did not sign", name)
			}
		}
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// startX509SSHD runs an SSH server that was written by somebody else and knows
// X.509 certificates. GP_X509SSHD names its sshd.
func startX509SSHD(t *testing.T, ca *party, host []byte, extra string) (int, func() string) {
	t.Helper()
	sshd := os.Getenv("GP_X509SSHD")
	if sshd == "" {
		t.Skip("GP_X509SSHD is not set")
	}
	dir := t.TempDir()
	port := freePort(t)
	conf := fmt.Sprintf("HostKey %s\nCACertificateFile %s\nStrictModes no\nPidFile none\nListenAddress 127.0.0.1\nPasswordAuthentication no\nKbdInteractiveAuthentication no\nLogLevel DEBUG2\n%s\n",
		put(t, filepath.Join(dir, "host"), host), put(t, filepath.Join(dir, "ca.crt"), certPEM(ca.cert)), extra)
	cmd := exec.Command(sshd, "-D", "-e", "-f", put(t, filepath.Join(dir, "conf"), []byte(conf)), "-p", fmt.Sprint(port))
	log := &bytes.Buffer{}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		if t.Failed() {
			lines := strings.Split(log.String(), "\n")
			t.Logf("server:\n%s", strings.Join(lines[max(0, len(lines)-60):], "\n"))
		}
	})
	waitPort(t, port)
	return port, log.String
}

// Both directions against that server, with every kind of key.
func TestX509AgainstAnotherImplementation(t *testing.T) {
	me, err := user.Current()
	if err != nil {
		t.Skip(err)
	}
	if name := os.Getenv("GP_X509USER"); name != "" { // that server refuses root when it has no password
		me.Username = name
	}
	root := (*party)(nil).issue(t, "Lab Root", "rsa2048", isCA)
	sub := root.issue(t, "Lab Sub", "p256", isCA)
	for _, x := range []struct{ kind, algo, extra string }{
		{"rsa2048", ssh.X509AlgoRSA2048, ""},
		{"rsa3072", ssh.X509AlgoRSA2048, ""},
		{"rsa2048", ssh.InsecureX509AlgoRSA, "X509KeyAlgorithm x509v3-ssh-rsa,rsa-sha1,ssh-rsa\nPubkeyAlgorithms x509v3-ssh-rsa\nHostKeyAlgorithms x509v3-ssh-rsa"},
		{"p256", ssh.X509AlgoECDSA256, ""},
		{"p384", ssh.X509AlgoECDSA384, ""},
		{"p521", ssh.X509AlgoECDSA521, ""},
	} {
		t.Run(x.kind+" "+x.algo, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			mine := sub.issue(t, "Jo Doe", x.kind, forUser)
			srv := sub.issue(t, "r1", x.kind, forServer("127.0.0.1"))
			allowed := put(t, filepath.Join(dir, "allowed"), []byte(x.algo+" Subject: O=Lab,CN=Jo Doe\n"))
			for _, p := range []string{allowed, dir, filepath.Dir(dir)} { // the server reads it as the user
				os.Chmod(p, 0o755)
			}
			port, log := startX509SSHD(t, root, slices.Concat(srv.keyPEM(t), certPEM(srv.cert, sub.cert)), "AuthorizedKeysFile "+allowed+"\n"+x.extra)
			key := put(t, filepath.Join(dir, "id.key"), mine.keyPEM(t))
			crt := put(t, filepath.Join(dir, "id.crt"), certPEM(mine.cert, sub.cert))

			session := model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: port, Username: me.Username}
			session.SSH = model.SSHOptions{IdentityFiles: []string{key}, Certificates: []string{crt}, NoAgent: true}
			if x.algo == ssh.InsecureX509AlgoRSA {
				session.SSH.Algorithms = "legacy"
			}
			o, p := options(t, session)
			o.Hosts.Authorities = filepath.Join(dir, "authorities")
			if _, err := o.Hosts.AddX509(put(t, filepath.Join(dir, "root.pem"), certPEM(root.cert))); err != nil {
				t.Fatal(err)
			}
			c, err := Open(context.Background(), o)
			if err != nil {
				t.Fatal(err, p.status)
			}
			c.Write([]byte("echo in$((40+2))\n"))
			readUntil(t, c, "in42")
			c.Close()
			if len(p.hostKeys) != 0 || c.Info().HostKeyAlgo != x.algo {
				t.Errorf("asked %+v, used %s", p.hostKeys, c.Info().HostKeyAlgo)
			}
			if !strings.Contains(log(), "Accepted publickey for "+me.Username) {
				t.Error("signed in some other way")
			}
			// The same from one file with the key and its certificates.
			o, p = options(t, session)
			o.Session.SSH.IdentityFiles, o.Session.SSH.Certificates = []string{put(t, filepath.Join(dir, "one.pem"), slices.Concat(certPEM(mine.cert, sub.cert), mine.keyPEM(t)))}, nil
			if c, err = Open(context.Background(), o); err != nil {
				t.Fatal(err, p.status)
			}
			c.Close()
			// The key alone does not do here, so the certificate really counted.
			o, _ = options(t, session)
			o.Session.SSH.X509 = "never"
			if c, err = Open(context.Background(), o); err == nil {
				c.Close()
				t.Error("signed in without the certificate")
			}
			// Without the authority in between the server cannot check it.
			o, _ = options(t, session)
			o.Session.SSH.Certificates = []string{put(t, filepath.Join(dir, "alone.crt"), certPEM(mine.cert))}
			if c, err = Open(context.Background(), o); err == nil {
				c.Close()
				t.Error("signed in with half a chain")
			}
			// It can also come from the authorities of this program.
			o.Hosts.Authorities = filepath.Join(dir, "more")
			o.Hosts.AddX509(put(t, filepath.Join(dir, "sub.pem"), certPEM(sub.cert)))
			if c, err = Open(context.Background(), o); err != nil {
				t.Error(err)
			} else {
				c.Close()
			}
			// Somebody whom another authority vouches for stays out.
			stranger := (*party)(nil).issue(t, "Lab Root", "rsa2048", isCA).issue(t, "Jo Doe", x.kind, forUser)
			o, _ = options(t, session)
			o.Session.SSH.IdentityFiles = []string{put(t, filepath.Join(dir, "s.pem"), slices.Concat(stranger.keyPEM(t), certPEM(stranger.cert)))}
			o.Session.SSH.Certificates = nil
			if c, err = Open(context.Background(), o); err == nil {
				c.Close()
				t.Error("a stranger got in")
			}
		})
	}
}

// Which keys a server is shown, and in which order.
func TestWhatIsOffered(t *testing.T) {
	ca := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	dir := t.TempDir()
	mine := ca.issue(t, "Jo", "rsa2048", forUser)
	key := put(t, filepath.Join(dir, "id"), mine.keyPEM(t))
	crt := put(t, filepath.Join(dir, "id.crt"), certPEM(mine.cert))
	offered := func(change func(*Options)) (out, status []string) {
		var seen []string
		d := startDevice(t, ssh.ServerConfig{PublicKeyAuthAlgorithms: []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA}, PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			seen = append(seen, k.Type())
			return nil, ErrCanceled
		}}, "pw")
		o, p := quick(t, d, "admin")
		p.secret = "pw"
		o.Session.SSH = model.SSHOptions{IdentityFiles: []string{key}, Certificates: []string{crt}, NoAgent: true}
		if change != nil {
			change(o)
		}
		c, err := Open(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		c.Close()
		return seen, p.status
	}
	// This server says what it knows, and that is no certificates.
	if got, _ := offered(nil); hasX509(got) || !slices.Equal(got, []string{ssh.KeyAlgoRSA}) {
		t.Errorf("offered %q", got)
	}
	// The user knows better, and strong only means no SHA-1.
	for _, x := range []struct {
		use    string
		strong bool
		want   []string
	}{
		{"", false, []string{ssh.X509AlgoRSA2048, ssh.InsecureX509AlgoRSA, ssh.KeyAlgoRSA}},
		{"only", false, []string{ssh.X509AlgoRSA2048, ssh.InsecureX509AlgoRSA}},
		{"only", true, []string{ssh.X509AlgoRSA2048}},
		{"never", false, []string{ssh.KeyAlgoRSA}},
	} {
		o, _ := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Username: "admin", SSH: model.SSHOptions{IdentityFiles: []string{key}, Certificates: []string{crt}, NoAgent: true, X509: x.use}})
		list, err := (&authenticator{o: o, ctx: context.Background(), strong: x.strong}).signers()
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range list {
			got = append(got, s.PublicKey().Type())
			if m, ok := s.(ssh.MultiAlgorithmSigner); x.strong && (!ok || slices.Contains(m.Algorithms(), ssh.KeyAlgoRSA)) {
				t.Errorf("%s may sign with SHA-1", s.PublicKey().Type())
			}
		}
		if !slices.Equal(got, x.want) {
			t.Errorf("%+v: offered %q", x, got)
		}
	}
	// A plain RSA key signs with SHA-2 for a server that says nothing about it.
	d := startDevice(t, ssh.ServerConfig{PublicKeyAuthAlgorithms: []string{ssh.KeyAlgoRSASHA256}, PublicKeyCallback: func(ssh.ConnMetadata, ssh.PublicKey) (*ssh.Permissions, error) { return nil, nil }}, "never")
	o, _ := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: d.port, Username: "admin", SSH: model.SSHOptions{IdentityFiles: []string{key}, NoAgent: true, Algorithms: "modern"}})
	if c, err := Open(context.Background(), o); err != nil {
		t.Error(err)
	} else {
		c.Close()
	}
	// Certificates that cannot do, and why.
	for want, c := range map[string]*party{
		"it expired on":             ca.issue(t, "Jo", "p256", func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) }),
		"it is not valid before":    ca.issue(t, "Jo", "p256", func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Hour) }),
		"not made for signatures":   ca.issue(t, "Jo", "p256", func(c *x509.Certificate) { c.KeyUsage = x509.KeyUsageKeyEncipherment }),
		"no certificates for this":  ca.issue(t, "Jo", "ed25519", nil),
		"its private key is not am": nil,
	} {
		got, status := offered(func(o *Options) {
			o.Session.SSH.X509 = "only"
			if c == nil {
				o.Session.SSH.Certificates = []string{put(t, filepath.Join(dir, "other.crt"), certPEM(ca.issue(t, "Jo", "p256", nil).cert))}
				return
			}
			o.Session.SSH.IdentityFiles, o.Session.SSH.Certificates = []string{put(t, filepath.Join(dir, "bad.pem"), slices.Concat(c.keyPEM(t), certPEM(c.cert)))}, nil
		})
		if hasX509(got) || !slices.ContainsFunc(status, func(s string) bool { return strings.Contains(s, want) }) {
			t.Errorf("%s: offered %q, said %q", want, got, status)
		}
	}
}

// Keys from the network that make no sense must not get anywhere.
func TestBrokenX509Keys(t *testing.T) {
	ca := (*party)(nil).issue(t, "Lab Root", "p256", isCA)
	ec, small := ca.issue(t, "a", "p256", nil), ca.issue(t, "b", "rsa2048", nil)
	k, err := ssh.NewX509Key(ssh.X509AlgoECDSA256, []*x509.Certificate{ec.cert, ca.cert})
	if err != nil {
		t.Fatal(err)
	}
	raw := k.Marshal()
	again, err := ssh.ParsePublicKey(raw)
	if err != nil || !bytes.Equal(again.Marshal(), raw) {
		t.Fatal("does not survive the way there and back:", err)
	}
	for i := range len(raw) {
		if _, err := ssh.ParsePublicKey(raw[:i]); err == nil {
			t.Fatalf("accepted the first %d of %d bytes", i, len(raw))
		}
	}
	if _, err := ssh.ParsePublicKey(append(slices.Clone(raw), 0)); err == nil {
		t.Error("accepted extra bytes")
	}
	pack := func(algo string, count, statements uint32, certs ...[]byte) []byte {
		b := ssh.Marshal(struct {
			Name  string
			Count uint32
		}{algo, count})
		for _, c := range certs {
			b = append(b, ssh.Marshal(struct{ B []byte }{c})...)
		}
		return append(b, ssh.Marshal(struct{ N uint32 }{statements})...)
	}
	for name, b := range map[string][]byte{
		"no certificate":       pack(ssh.X509AlgoECDSA256, 0, 0),
		"a billion":            pack(ssh.X509AlgoECDSA256, 1<<30, 0, ec.cert.Raw),
		"too many statements":  pack(ssh.X509AlgoECDSA256, 1, 2, ec.cert.Raw),
		"another curve":        pack(ssh.X509AlgoECDSA384, 1, 0, ec.cert.Raw),
		"RSA with a curve":     pack(ssh.X509AlgoECDSA256, 1, 0, small.cert.Raw),
		"a curve with RSA":     pack(ssh.X509AlgoRSA2048, 1, 0, ec.cert.Raw),
		"garbage":              pack(ssh.X509AlgoECDSA256, 1, 0, []byte("x")),
		"a key we do not have": pack(ssh.X509AlgoECDSA256, 1, 0, ca.issue(t, "c", "ed25519", nil).cert.Raw),
	} {
		if _, err := ssh.ParsePublicKey(b); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	// A signature counts only under the right name.
	s, _ := ssh.NewSignerFromSigner(small.key)
	x, err := ssh.NewX509Signer(ssh.X509AlgoRSA2048, []*x509.Certificate{small.cert}, s, false)
	if err != nil {
		t.Fatal(err)
	}
	sig, err := x.Sign(rand.Reader, []byte("data"))
	if err != nil || sig.Format != "rsa2048-sha256" || x.PublicKey().Verify([]byte("data"), sig) != nil {
		t.Fatal(sig, err)
	}
	if x.PublicKey().Verify([]byte("other"), sig) == nil {
		t.Error("the signature fits other data")
	}
	for _, f := range []string{ssh.KeyAlgoRSA, ssh.KeyAlgoRSASHA256, ssh.X509AlgoRSA2048} {
		if x.PublicKey().Verify([]byte("data"), &ssh.Signature{Format: f, Blob: sig.Blob}) == nil {
			t.Errorf("accepted a signature named %s", f)
		}
	}
	if _, err := ssh.NewX509Signer(ssh.X509AlgoECDSA256, []*x509.Certificate{ec.cert}, s, false); err == nil {
		t.Error("a certificate for another key")
	}
}
