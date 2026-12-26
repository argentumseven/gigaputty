package desktop

import (
	"net"
	"testing"

	"github.com/argentumseven/gigaputty/internal/serve"
)

func TestStartHTTPS(t *testing.T) {
	p := sit(t)
	p.state.Policy.Off = []string{"insecureProtocols"}
	p.command("servers")
	p.expect("HTTPS")
	if p.sees("HTTP") || p.sees("TFTP") {
		t.Fatal("insecure server visible")
	}
	p.click("Start…")
	p.expect("Start HTTPS")
	if p.serving.form.Port != 8443 {
		t.Fatal("unexpected suggested port")
	}
	p.click("Use my own certificate")
	p.expect("Private key (PEM)")
	p.click("Start HTTPS")
	p.expect("Choose a certificate and private key.")
	p.click("Use my own certificate")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	p.serving.form.Host, p.serving.form.Port = "127.0.0.1", port
	p.look()
	p.click("Start HTTPS")
	p.expect("Copy fingerprint")
	if r := p.serving.running(serve.HTTPS); r == nil || r.Write || r.Certificate == "" {
		t.Fatal("missing read-only HTTPS server")
	}
	p.click("Stop")
	p.wait("HTTPS stopped", func() bool { return p.serving.running(serve.HTTPS) == nil })
}
