package transport

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
)

// The cost of a passphrase is checked elsewhere, and would only slow this down.
func FuzzPPK(f *testing.F) {
	f.Add([]byte("PuTTY-User-Key-File-3: ssh-ed25519\nEncryption: none\nComment: x\nPublic-Lines: 1\nAAAA\nPrivate-Lines: 1\nAAAA\nPrivate-MAC: 00\n"))
	f.Add([]byte("PuTTY-User-Key-File-2: ssh-rsa\r\nEncryption: aes256-cbc\r\nPublic-Lines: 2\r\nAAAA\r\n"))
	f.Add([]byte("PuTTY-User-Key-File-3: ssh-dss\nEncryption: aes256-cbc\nKey-Derivation: Argon2id\nArgon2-Memory: 8192\nArgon2-Passes: 21\nArgon2-Parallelism: 1\nArgon2-Salt: 00\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if p, err := readPPK(b); err == nil {
			if p.checkWork() == nil && (p.memory > maxPPKMemory || uint64(p.memory)*uint64(p.passes) > maxPPKWork) {
				t.Error("too much work", p.memory, p.passes)
			}
			if p.encryption != "none" && p.memory > 64 {
				return
			}
		}
		parsePPK(b, "x")
	})
}

type heard struct {
	net.Conn
	sent int
}

func (h *heard) Write(b []byte) (int, error) { h.sent += len(b); return len(b), nil }

func FuzzTelnet(f *testing.F) {
	f.Add([]byte("\xff\xfd\x18\xff\xfa\x18\x01\xff\xf0login: \xff\xff\r\x00"))
	f.Add([]byte("\xff\xfb\x01\xff\xfc\x01\xff\xfd\x1f\xff\xfe\x1f\xff\xfa\x27\x01\x00\xff\xf0"))
	f.Fuzz(func(t *testing.T, b []byte) {
		h := &heard{}
		c := &telnetConn{Conn: h, r: bufio.NewReader(bytes.NewReader(b)), term: "xterm", user: "u", local: map[byte]bool{}, peer: map[byte]bool{}, asked: map[[2]byte]bool{}, cols: 80, rows: 24}
		out, _ := io.ReadAll(c)
		if len(out) > len(b) {
			t.Error("more came out than went in")
		}
		if h.sent > 64*len(b) {
			t.Errorf("%d bytes answered to %d", h.sent, len(b))
		}
	})
}

func FuzzCertificates(f *testing.F) {
	f.Add([]byte("-----BEGIN CERTIFICATE-----\nMAA=\n-----END CERTIFICATE-----\n"))
	f.Add([]byte("-----BEGIN X509 CRL-----\nMAA=\n-----END X509 CRL-----\n"))
	f.Add([]byte("\x30\x0f\x06\x09\x2a\x86\x48\x86\xf7\x0d\x01\x07\x02\xa0\x02\x30\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if l, err := parseCertificates(b); err == nil {
			for _, c := range l {
				if strings.ContainsAny(subjectOf(c)+issuerOf(c), "\x1b\n\r") {
					t.Error("control characters in a name")
				}
			}
		}
		parseRevocations(b)
	})
}
