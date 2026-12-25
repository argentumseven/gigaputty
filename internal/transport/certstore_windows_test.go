package transport

import (
	"context"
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
