package fido

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"golang.org/x/sys/windows"
)

type quiet struct{}

func (quiet) Hint(string) {}
func (quiet) PIN(context.Context, bool, int) (string, error) {
	panic("Windows asks for the PIN itself")
}

// stub loads a library that was compiled with the header of Windows.
func stub(t *testing.T) *windows.LazyDLL {
	path := os.Getenv("GP_WEBAUTHN")
	if path == "" {
		path = filepath.Join(t.TempDir(), "stub.dll")
		if out, err := exec.Command("gcc", "-shared", "-O1", "-o", path, "testdata/webauthn.c").CombinedOutput(); err != nil {
			if os.Getenv("GP_FIDO") != "" {
				t.Fatal(string(out))
			}
			t.Skip("no compiler for the stand-in: ", string(out))
		}
	}
	d := windows.NewLazyDLL(path)
	if err := d.Load(); err != nil {
		t.Fatal(err)
	}
	old := webauthn
	webauthn = d
	t.Cleanup(func() {
		webauthn = old
		windows.FreeLibrary(windows.Handle(d.Handle()))
	})
	return d
}

func seen(d *windows.LazyDLL) string {
	p, _, _ := d.NewProc("StubSeen").Call()
	return windows.BytePtrToString(*(**byte)(unsafe.Pointer(&p)))
}

func reply(d *windows.LazyDLL, hr uint32, blocks int, auth, sig []byte) {
	auth, sig = append([]byte{}, auth...), append([]byte{}, sig...)
	d.NewProc("StubAnswer").Call(uintptr(hr), uintptr(blocks), uintptr(unsafe.Pointer(&append(auth, 0)[0])), uintptr(len(auth)), uintptr(unsafe.Pointer(&append(sig, 0)[0])), uintptr(len(sig)))
}

func same(t *testing.T, got, want string) {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSpace(want), "\n") {
		if line = strings.TrimSpace(line); !strings.Contains("\n"+got, "\n"+line+"\n") {
			t.Errorf("missing: %s\nin:\n%s", line, got)
		}
	}
	if g, w := strings.Count(strings.TrimSpace(got), "\n"), strings.Count(strings.TrimSpace(want), "\n"); g != w {
		t.Errorf("%d lines instead of %d:\n%s", g+1, w+1, got)
	}
}

func authData(flags byte, counter uint32, more []byte) []byte {
	rp := sha256.Sum256([]byte("ssh:"))
	return append(binary.BigEndian.AppendUint32(append(rp[:], flags), counter), more...)
}

func TestWindowsSigns(t *testing.T) {
	d := stub(t)
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	msg, handle := []byte("what is signed"), bytes.Repeat([]byte{0xab, 0}, 40)
	hash := sha256.Sum256(msg)
	for _, pin := range []bool{false, true} {
		flags, verification := byte(1), "required=0\ndiscouraged=1"
		if pin {
			flags, verification = 5, "required=1\ndiscouraged=0"
		}
		auth := authData(flags, 77, nil)
		reply(d, 0, 0, auth, ed25519.Sign(priv, append(bytes.Clone(auth), hash[:]...)))
		s, err := Sign(t.Context(), quiet{}, Key{Application: "ssh:", Handle: handle, Algorithm: EdDSA, Touch: true, PIN: pin}, msg, 0)
		if err != nil {
			t.Fatal(err)
		}
		sk, _ := ssh.NewSecurityKey(ssh.KeyAlgoSKED25519, priv.Public().(ed25519.PublicKey), "ssh:", flags, handle)
		if _, err := sk.Signature(msg, s.Flags, s.Counter, s.Raw); err != nil || s.Counter != 77 {
			t.Error(err, s)
		}
		same(t, seen(d), `window=1
			rp=ssh:
			clientVersion=1
			message=`+hex.EncodeToString(msg)+`
			hash=SHA-256
			version=4
			timeout=120000
			credentials=1
			credentialVersion=1
			handle=`+hex.EncodeToString(handle)+`
			kind=public-key
			extensions=0
			attachment=0
			`+verification+`
			flags=0
			appid=0
			cancel=1
			more=0`)
	}
}

func TestWindowsMakes(t *testing.T) {
	d := stub(t)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	point, _ := ec.PublicKey.Bytes()
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	handle := bytes.Repeat([]byte{7}, 300)
	head := append(make([]byte, 16), binary.BigEndian.AppendUint16(nil, 300)...)
	head = append(head, handle...)
	cose := map[int][]byte{
		ES256: append(append(append([]byte{0xa5, 1, 2, 3, 0x26, 0x20, 1, 0x21, 0x58, 32}, point[1:33]...), 0x22, 0x58, 32), point[33:]...),
		EdDSA: append([]byte{0xa4, 1, 1, 3, 0x27, 0x20, 6, 0x21, 0x58, 32}, pub...),
	}
	for algorithm, public := range map[int][]byte{ES256: point, EdDSA: pub} {
		for _, pin := range []bool{false, true} {
			reply(d, 0, 0, authData(0x41, 1, append(bytes.Clone(head), cose[algorithm]...)), nil)
			c, err := Create(t.Context(), quiet{}, "ssh:", algorithm, pin)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(c.Public, public) || !bytes.Equal(c.Handle, handle) {
				t.Errorf("%x", c)
			}
			rest := "extensions=0\nrequired=0\ndiscouraged=1"
			if pin {
				rest = "extensions=1\nextension=credProtect\nvalue=0300000001000000\nrequired=1\ndiscouraged=0"
			}
			number := map[int]string{ES256: "-7", EdDSA: "-8"}[algorithm]
			same(t, seen(d), `window=1
				rpVersion=1
				rp=ssh:
				rpName=ssh:
				rpIcon=(null)
				userVersion=1
				user=`+strings.Repeat("00", 32)+`
				userName=openssh
				userIcon=(null)
				userDisplay=openssh
				parameters=1
				parameterVersion=1
				kind=public-key
				algorithm=`+number+`
				challenge=32
				hash=SHA-256
				version=3
				timeout=120000
				exclude=0
				crossPlatform=1
				resident=0
				`+rest+`
				none=1
				flags=0
				cancel=1
				more=0`)
		}
	}
	if n, _, _ := d.NewProc("StubFreed").Call(); n != 4 {
		t.Error("freed", n)
	}
	// A key of another type than wanted.
	reply(d, 0, 0, authData(0x41, 1, append(bytes.Clone(head), cose[ES256]...)), nil)
	if _, err := Create(t.Context(), quiet{}, "ssh:", EdDSA, false); err != ErrKind {
		t.Error(err)
	}
}

func TestWindowsRefuses(t *testing.T) {
	d := stub(t)
	k := Key{Application: "ssh:", Handle: []byte("h"), Algorithm: ES256, Touch: true}
	for hr, want := range map[uint32]error{nteCanceled: ErrDeclined, errnoCanceled: ErrDeclined, nteNotFound: ErrOther, errnoTimeout: ErrTouch, nteNotSupported: ErrKind} {
		reply(d, hr, 0, nil, nil)
		if _, err := Sign(t.Context(), quiet{}, k, []byte("x"), 0); err != want {
			t.Errorf("%#x: %v", hr, err)
		}
	}
	reply(d, 0x80004005, 0, nil, nil)
	if _, err := Sign(t.Context(), quiet{}, k, []byte("x"), 0); err == nil || !strings.Contains(err.Error(), "0x80004005") {
		t.Error(err)
	}
	reply(d, 0, 0, []byte("short"), nil)
	if _, err := Sign(t.Context(), quiet{}, k, []byte("x"), 0); err == nil {
		t.Error("a broken answer passes")
	}
	// The user stops connecting while the window is open.
	reply(d, 0, 1, nil, nil)
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	start := time.Now()
	if _, err := Sign(ctx, quiet{}, k, []byte("x"), 0); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
		t.Error(err, time.Since(start))
	}
	// The window is gone after that, and the next request works.
	reply(d, 0, 0, authData(1, 1, nil), []byte("sig"))
	if s, err := Sign(t.Context(), quiet{}, k, []byte("x"), 0); err != nil || string(s.Raw) != "sig" {
		t.Error(s, err)
	}
}

// The real library, where there is one, can at least be found and asked.
func TestWindowsLibrary(t *testing.T) {
	if err := load(); err != nil {
		t.Skip(err)
	}
	version, _, _ := webauthn.NewProc("WebAuthNGetApiVersionNumber").Call()
	var id windows.GUID
	hr, _, _ := webauthn.NewProc("WebAuthNGetCancellationId").Call(uintptr(unsafe.Pointer(&id)))
	t.Logf("version %d, %#x", version, hr)
	if version < 1 || hr != 0 || id == (windows.GUID{}) {
		t.Error("it does not answer")
	}
	for _, n := range []string{"WebAuthNAuthenticatorGetAssertion", "WebAuthNAuthenticatorMakeCredential", "WebAuthNFreeAssertion", "WebAuthNFreeCredentialAttestation", "WebAuthNCancelCurrentOperation"} {
		if err := webauthn.NewProc(n).Find(); err != nil {
			t.Error(err)
		}
	}
}
