package transport

import (
	"context"
	"crypto/rand"
	"crypto/x509"
	"encoding/hex"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func powershell(command string) (string, error) {
	c := exec.Command("powershell", "-NoProfile", "-Command", command)
	// PowerShell 7 leaves a path to its own modules behind, which version 5 cannot load.
	c.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "PSMODULEPATH=") })
	out, err := c.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// Each run has its own subjects. Collect thumbprints as soon as PowerShell
// creates each certificate, even if a later step fails.
func testCertificates(t *testing.T, script string, count int) string {
	t.Helper()
	prefix := "gp " + rand.Text() + " "
	out, err := powershell("$ErrorActionPreference='Stop'\n" + strings.ReplaceAll(script, "CN=gp ", "CN="+prefix))
	created := 0
	for line := range strings.Lines(out) {
		thumb := strings.TrimSpace(line)
		if raw, e := hex.DecodeString(thumb); e == nil && len(raw) == 20 {
			t.Cleanup(func() { dropCertificate(t, prefix, thumb) })
			created++
		}
	}
	if err != nil || created != count {
		t.Fatalf("test certificate setup: %v %s", err, out)
	}
	return prefix
}

// Remove-Item -DeleteKey is unavailable on some PowerShell versions.
func dropCertificate(t *testing.T, prefix, thumb string) {
	t.Helper()
	out, err := powershell(`$ErrorActionPreference='Stop'
$c=Get-Item 'Cert:\CurrentUser\My\` + thumb + `'
if (!$c.Subject.StartsWith('CN=` + prefix + `')) { throw 'Unexpected test certificate subject' }
$k=[System.Security.Cryptography.X509Certificates.RSACertificateExtensions]::GetRSAPrivateKey($c)
if (!$k) { $k=[System.Security.Cryptography.X509Certificates.ECDsaCertificateExtensions]::GetECDsaPrivateKey($c) }
if (!$k) { throw 'Test key not found' }
try { $k.Key.Delete() } finally { $k.Dispose() }
Remove-Item 'Cert:\CurrentUser\My\` + thumb + `'
if (Test-Path 'Cert:\CurrentUser\CA\` + thumb + `') { Remove-Item 'Cert:\CurrentUser\CA\` + thumb + `' }`)

	if err != nil {
		t.Errorf("clean up test certificate %s: %v %s", thumb, err, out)
	}
}

// The keys cannot be exported, like those on a card.
func TestStoreCertificates(t *testing.T) {
	for _, kind := range []string{"RSA", "ECDSA_nistP256"} {
		prefix := testCertificates(t, "(New-SelfSignedCertificate -Subject 'CN=gp test "+kind+"' -CertStoreLocation Cert:\\CurrentUser\\My -KeyAlgorithm "+kind+" -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1)).Thumbprint", 1)
		list, err := StoreCertificates()
		if err != nil {
			t.Fatal(err)
		}
		var c *StoreCertificate
		for i := range list {
			if list[i].Subject == prefix+"test "+kind {
				c = &list[i]
			}
		}
		if c == nil {
			t.Fatalf("not listed: %+v", list)
		}
		if c.Card || c.Expired || c.Issuer != prefix+"test "+kind {
			t.Errorf("%+v", *c)
		}
		want, _, _, _, err := ssh.ParseAuthorizedKey([]byte(c.PublicKey))
		if err != nil {
			t.Fatal(err)
		}
		good := ""
		d := startDevice(t, ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if string(k.Marshal()) != string(want.Marshal()) {
				return nil, ErrCanceled
			}
			good = m.User()
			return nil, nil
		}}, "never")
		o, _ := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: d.port, Username: "admin", SSH: model.SSHOptions{StoreKey: c.ID}})
		conn, err := Open(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if good != "admin" {
			t.Error("signed in some other way")
		}
	}
	if _, _, _, err := storeSigner(strings.Repeat("0", 64)); err == nil {
		t.Error("an unknown certificate was found")
	}
}

// A certificate of the store signs in as such, with the authorities above it
// that Windows knows.
func TestStoreCertificateX509(t *testing.T) {
	prefix := testCertificates(t, `$end=(Get-Date).AddDays(2)
$root=New-SelfSignedCertificate -Subject 'CN=gp root' -CertStoreLocation Cert:\CurrentUser\My -KeyUsage CertSign,CRLSign,DigitalSignature -KeyExportPolicy Exportable -NotAfter $end -TextExtension @('2.5.29.19={critical}{text}ca=1&pathlength=3')
$root.Thumbprint
$ca=New-SelfSignedCertificate -Subject 'CN=gp issuing' -CertStoreLocation Cert:\CurrentUser\My -Signer $root -KeyUsage CertSign,CRLSign,DigitalSignature -KeyExportPolicy Exportable -NotAfter $end -TextExtension @('2.5.29.19={critical}{text}ca=1&pathlength=0')
$ca.Thumbprint
$a=New-SelfSignedCertificate -Subject 'CN=gp RSA' -CertStoreLocation Cert:\CurrentUser\My -Signer $ca -KeyUsage DigitalSignature -KeyExportPolicy NonExportable -NotAfter $end
$a.Thumbprint
$b=New-SelfSignedCertificate -Subject 'CN=gp ECDSA' -CertStoreLocation Cert:\CurrentUser\My -Signer $ca -KeyAlgorithm ECDSA_nistP256 -KeyUsage DigitalSignature -KeyExportPolicy NonExportable -NotAfter $end
$b.Thumbprint
$s=New-Object System.Security.Cryptography.X509Certificates.X509Store('CA','CurrentUser')
$s.Open('ReadWrite'); $s.Add([System.Security.Cryptography.X509Certificates.X509Certificate2]::new($ca.RawData)); $s.Close()`, 4)
	list, err := StoreCertificates()
	if err != nil {
		t.Fatal(err)
	}
	for name, algo := range map[string]string{prefix + "RSA": ssh.X509AlgoRSA2048, prefix + "ECDSA": ssh.X509AlgoECDSA256} {
		at := slices.IndexFunc(list, func(c StoreCertificate) bool { return c.Subject == name })
		if at < 0 || !list[at].X509 || list[at].Issuer != prefix+"issuing" {
			t.Fatalf("%+v", list)
		}
		o, _ := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Username: "admin", SSH: model.SSHOptions{StoreKey: list[at].ID, X509: "only", NoAgent: true}})
		a := &authenticator{o: o, ctx: context.Background()}
		signers, err := a.signers()
		if err != nil || len(signers) == 0 {
			t.Fatal(err, a.notes)
		}
		key, ok := signers[0].PublicKey().(*ssh.X509Key)
		if !ok || key.Type() != algo || len(key.Chain) != 2 || subjectOf(key.Chain[0]) != name || subjectOf(key.Chain[1]) != prefix+"issuing" {
			t.Fatalf("%s: %+v", name, signers[0].PublicKey())
		}
		sig, err := signers[0].Sign(rand.Reader, []byte("hello"))
		if err != nil {
			t.Fatal(err)
		}
		if err := key.Verify([]byte("hello"), sig); err != nil {
			t.Error(name, err)
		}
		a.close()
		if algo != ssh.X509AlgoECDSA256 {
			continue // the server of the test knows no signatures of this name
		}
		good := false
		d := startDevice(t, ssh.ServerConfig{PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if _, good = k.(*ssh.X509Key); !good {
				return nil, ErrCanceled
			}
			return nil, nil
		}}, "never")
		o.Session.Port = d.port
		conn, err := Open(context.Background(), o)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if !good {
			t.Error("signed in some other way")
		}
	}
	// The authorities of the computer, among them the one from above.
	roots, between, _, err := systemTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots.Subjects()) < 5 || !slices.ContainsFunc(between, func(c *x509.Certificate) bool { return subjectOf(c) == prefix+"issuing" }) { //nolint:staticcheck // the pool is our own
		t.Errorf("%d roots, %d between", len(roots.Subjects()), len(between))
	}
}
