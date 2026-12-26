package serve

import (
	"bytes"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHTTPS(t *testing.T) {
	if DefaultPort(HTTPS) != 443 {
		t.Fatal("HTTPS port")
	}
	o := Options{Kind: HTTPS, User: "files", Password: "test-secret", Write: true}
	s, dir, _, log := start(t, o)
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(s.Certificate)) || strings.Contains(s.Certificate, "PRIVATE") {
		t.Fatal("missing public certificate")
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	url := "https://" + s.Listening + "/"
	do := func(method, name, body string, login bool, want int) []byte {
		t.Helper()
		req, err := http.NewRequest(method, url+name, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if login {
			req.SetBasicAuth(o.User, o.Password)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want || res.TLS == nil || len(res.TLS.VerifiedChains) == 0 || fmt.Sprintf("%X", sha256.Sum256(res.TLS.PeerCertificates[0].Raw)) != s.Fingerprint {
			t.Fatalf("status %d or wrong identity", res.StatusCode)
		}
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	do("GET", "image.bin", "", false, 401)
	if !bytes.Equal(do("GET", "image.bin", "", true, 200), data) {
		t.Fatal("wrong file")
	}
	do("PUT", "backup.cfg", "test", true, 201)
	if b, err := os.ReadFile(filepath.Join(dir, "backup.cfg")); err != nil || string(b) != "test" {
		t.Fatal(string(b), err)
	}
	if res, err := client.Get("http://" + s.Listening + "/image.bin"); err == nil {
		res.Body.Close()
		if res.StatusCode < 400 {
			t.Fatal("accepted plaintext")
		}
	}
	s.Close()
	if res, err := client.Get(url); err == nil {
		res.Body.Close()
		t.Fatal("still serving")
	}
	if strings.Contains(log.String(), o.Password) {
		t.Fatal("password in the log")
	}
}

func TestHTTPSPEM(t *testing.T) {
	cert, err := temporaryCertificate("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := func(name string, block *pem.Block) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, pem.EncodeToMemory(block), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	o := Options{Kind: HTTPS, CertFile: file("server.crt", &pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), KeyFile: file("key.pem", &pem.Block{Type: "PRIVATE KEY", Bytes: key})}
	s, _, _, _ := start(t, o)
	if s.Fingerprint != fmt.Sprintf("%X", sha256.Sum256(cert.Certificate[0])) {
		t.Fatal("wrong certificate served")
	}
	o.Host, o.Port, o.Dir = "127.0.0.1", s.Port, t.TempDir()
	s.Close()
	for _, bad := range []Options{
		{Kind: HTTPS, Dir: o.Dir, CertFile: o.CertFile},
		{Kind: HTTPS, Dir: o.Dir, KeyFile: o.KeyFile},
		{Kind: HTTPS, Dir: o.Dir, CertFile: o.CertFile, KeyFile: o.CertFile},
		{Kind: HTTPS, Dir: dir, CertFile: o.CertFile, KeyFile: o.KeyFile},
	} {
		bad.Host, bad.Port = o.Host, o.Port
		if srv, err := Start(bad, func(Event) {}); err == nil {
			srv.Close()
			t.Fatal("served with invalid key configuration")
		}
	}
}
