package transport

import (
	"context"
	"crypto/x509"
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

// The keys cannot be exported, like those on a card.
func TestStoreCertificates(t *testing.T) {
	for _, kind := range []string{"RSA", "ECDSA_nistP256"} {
		thumb, err := powershell("(New-SelfSignedCertificate -Subject 'CN=gp test " + kind + "' -CertStoreLocation Cert:\\CurrentUser\\My -KeyAlgorithm " + kind + " -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1)).Thumbprint")
		if err != nil {
			t.Fatal(err, thumb)
		}
		t.Cleanup(func() { powershell("Remove-Item -DeleteKey Cert:\\CurrentUser\\My\\" + thumb) })
		list, err := StoreCertificates()
		if err != nil {
			t.Fatal(err)
		}
		var c *StoreCertificate
		for i := range list {
			if list[i].Subject == "gp test "+kind {
				c = &list[i]
			}
		}
		if c == nil {
			t.Fatalf("not listed: %+v", list)
		}
		if c.Card || c.Expired || c.Issuer != "gp test "+kind {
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
	out, err := powershell(`$ErrorActionPreference='Stop'
$end=(Get-Date).AddDays(2)
$root=New-SelfSignedCertificate -Subject 'CN=gp root' -CertStoreLocation Cert:\CurrentUser\My -KeyUsage CertSign,CRLSign,DigitalSignature -KeyExportPolicy Exportable -NotAfter $end -TextExtension @('2.5.29.19={critical}{text}ca=1&pathlength=3')
$ca=New-SelfSignedCertificate -Subject 'CN=gp issuing' -CertStoreLocation Cert:\CurrentUser\My -Signer $root -KeyUsage CertSign,CRLSign,DigitalSignature -KeyExportPolicy Exportable -NotAfter $end -TextExtension @('2.5.29.19={critical}{text}ca=1&pathlength=0')
$me=New-SelfSignedCertificate -Subject 'CN=gp person' -CertStoreLocation Cert:\CurrentUser\My -Signer $ca -KeyUsage DigitalSignature -KeyExportPolicy NonExportable -NotAfter $end
$s=New-Object System.Security.Cryptography.X509Certificates.X509Store('CA','CurrentUser')
$s.Open('ReadWrite'); $s.Add([System.Security.Cryptography.X509Certificates.X509Certificate2]::new($ca.RawData)); $s.Close()
"$($root.Thumbprint) $($ca.Thumbprint) $($me.Thumbprint)"`)
	thumbs := strings.Fields(out)
	if err != nil || len(thumbs) != 3 {
		t.Fatal(err, out)
	}
	t.Cleanup(func() {
		for _, x := range thumbs {
			powershell("Remove-Item -DeleteKey -ErrorAction SilentlyContinue Cert:\\CurrentUser\\My\\" + x + "; Remove-Item -ErrorAction SilentlyContinue Cert:\\CurrentUser\\CA\\" + x)
		}
	})
	list, err := StoreCertificates()
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(list, func(c StoreCertificate) bool { return c.Subject == "gp person" })
	if at < 0 || !list[at].X509 || list[at].Issuer != "gp issuing" {
		t.Fatalf("%+v", list)
	}
	var shown []string
	d := startDevice(t, ssh.ServerConfig{PublicKeyAuthAlgorithms: []string{ssh.X509AlgoRSA2048}, PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		c, ok := k.(*ssh.X509Key)
		if !ok {
			return nil, ErrCanceled
		}
		shown = nil
		for _, x := range c.Chain {
			shown = append(shown, subjectOf(x))
		}
		return nil, nil
	}}, "never")
	o, _ := options(t, model.Session{Protocol: "ssh", Host: "127.0.0.1", Port: d.port, Username: "admin", SSH: model.SSHOptions{StoreKey: list[at].ID, X509: "only", NoAgent: true}})
	conn, err := Open(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
	if !slices.Equal(shown, []string{"gp person", "gp issuing"}) {
		t.Errorf("shown: %q", shown)
	}
	// The authorities of the computer, among them the one from above.
	roots, between, _, err := systemTrust()
	if err != nil {
		t.Fatal(err)
	}
	if len(roots.Subjects()) < 5 || !slices.ContainsFunc(between, func(c *x509.Certificate) bool { return subjectOf(c) == "gp issuing" }) { //nolint:staticcheck // the pool is our own
		t.Errorf("%d roots, %d between", len(roots.Subjects()), len(between))
	}
}
