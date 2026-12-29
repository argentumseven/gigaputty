package transport

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

// The key derivation of a file must neither take all memory nor run for ages.
func TestPPKWork(t *testing.T) {
	file := func(memory, passes, threads string) []byte {
		line := base64.StdEncoding.EncodeToString(make([]byte, 16))
		return []byte("PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: aes256-cbc\nComment: x\nPublic-Lines: 1\n" + line +
			"\nKey-Derivation: Argon2id\nArgon2-Memory: " + memory + "\nArgon2-Passes: " + passes + "\nArgon2-Parallelism: " + threads +
			"\nArgon2-Salt: 00112233445566778899aabbccddeeff\nPrivate-Lines: 1\n" + line + "\nPrivate-MAC: 00\n")
	}
	for _, v := range [][3]string{
		{"-1", "1", "1"}, {"-4294967295", "1", "1"}, {"0", "1", "1"}, {"7", "1", "1"}, {"8", "1", "2"}, {"2097152", "1", "1"}, {"1048576", "17", "1"},
		{"8192", "0", "1"}, {"8192", "-1", "1"}, {"8192", "9999999", "1"}, {"8192", "1", "0"}, {"8192", "1", "-1"}, {"8192", "1", "256"},
	} {
		begin := time.Now()
		if _, err := parsePPK(file(v[0], v[1], v[2]), "x"); err == nil || !strings.Contains(err.Error(), "unreasonable") {
			t.Error(v, err)
		}
		if d := time.Since(begin); d > time.Second {
			t.Error(v, "took", d)
		}
	}
	// What PuTTYgen writes is fine, so only the passphrase is wrong.
	if _, err := parsePPK(file("8192", "21", "1"), "x"); err != errPPKPassphrase {
		t.Error(err)
	}
}

// A changed key replaces the plain one. What is revoked stays revoked.
func TestAcceptedKeyKeepsMarkers(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "10.0.0.1"})
	h := o.Hosts
	const addr = "10.0.0.1:22"
	old, bad, authority, fresh := hostKey(t), hostKey(t), hostKey(t), hostKey(t)
	host := knownhosts.Normalize(addr)
	text := knownhosts.Line([]string{addr}, old) + "\n@revoked " + knownhosts.Line([]string{addr}, bad) + "\n@cert-authority " + knownhosts.Line([]string{addr}, authority) + "\n"
	if err := os.WriteFile(h.Path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	p.host = Always
	if err := h.check(context.Background(), o, addr, fresh); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(h.Path)
	if s := string(data); strings.Count(s, "@revoked "+host) != 1 || strings.Count(s, "@cert-authority "+host) != 1 || strings.Count(s, "\n") != 3 {
		t.Errorf("%s", s)
	}
	if err := h.check(context.Background(), o, addr, bad); !errors.Is(err, errKeyRevoked) {
		t.Error(err)
	}
	if err := h.check(context.Background(), o, addr, fresh); err != nil {
		t.Error(err)
	}
}

func rsaKey(t *testing.T, bits int) (*rsa.PrivateKey, ssh.PublicKey) {
	t.Helper()
	t.Setenv("GODEBUG", "rsa1024min=0")
	k, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := ssh.NewPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, pub
}

func TestSmallRSAKeys(t *testing.T) {
	const addr = "10.0.0.1:22"
	for bits, fine := range map[int]bool{1024: false, 2048: true} {
		t.Run(fmt.Sprint(bits), func(t *testing.T) {
			o, _ := options(t, model.Session{Protocol: "ssh", Host: "10.0.0.1"})
			_, key := rsaKey(t, bits)
			if err := o.Hosts.check(context.Background(), o, addr, key); err != nil { // trusted before the policy
				t.Fatal(err)
			}
			o.StrongOnly = true
			if err := o.Hosts.check(context.Background(), o, addr, key); (err == nil) != fine {
				t.Error(err)
			}
			if err := o.Hosts.check(context.Background(), o, addr, &ssh.Certificate{Key: hostKey(t), SignatureKey: key}); !fine && (err == nil || !strings.Contains(err.Error(), "RSA")) {
				t.Error("authority:", err)
			}
		})
	}
}

func TestSmallRSACertificate(t *testing.T) {
	for bits, fine := range map[int]bool{1024: false, 2048: true} {
		k, _ := rsaKey(t, bits)
		c := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "x"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
		if err != nil {
			t.Fatal(err)
		}
		if c, err = x509.ParseCertificate(der); err != nil {
			t.Fatal(err)
		}
		o, _ := options(t, model.Session{Protocol: model.ProtoTelnetS, Host: "10.0.0.1"})
		o.Hosts.Authorities = filepath.Join(t.TempDir(), "none")
		cs := tls.ConnectionState{PeerCertificates: []*x509.Certificate{c}}
		if err := o.Hosts.checkCertificate(context.Background(), o, cs); err != nil {
			t.Fatal(bits, err)
		}
		o.StrongOnly = true
		if err := o.Hosts.checkCertificate(context.Background(), o, cs); (err == nil) != fine {
			t.Error(bits, err)
		}
	}
}
