package transport

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// The keys cannot be exported, like those on a card.
func TestStoreCertificates(t *testing.T) {
	for _, kind := range []string{"RSA", "ECDSA_nistP256"} {
		out, err := exec.Command("powershell", "-NoProfile", "-Command",
			"(New-SelfSignedCertificate -Subject 'CN=gp test "+kind+"' -CertStoreLocation Cert:\\CurrentUser\\My -KeyAlgorithm "+kind+" -KeyExportPolicy NonExportable -NotAfter (Get-Date).AddDays(1)).Thumbprint").Output()
		if err != nil {
			t.Fatal(err)
		}
		thumb := strings.TrimSpace(string(out))
		t.Cleanup(func() {
			exec.Command("powershell", "-NoProfile", "-Command", "Remove-Item -DeleteKey Cert:\\CurrentUser\\My\\"+thumb).Run()
		})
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
				return nil, ErrCancelled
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
	if _, _, err := storeSigner(strings.Repeat("0", 64)); err == nil {
		t.Error("an unknown certificate was found")
	}
}
