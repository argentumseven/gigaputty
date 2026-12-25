//go:build cgo

package fido

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/fido/softkey"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// The real library with devices of software.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "fido")
	if err != nil {
		panic(err)
	}
	plug := filepath.Join(dir, "plug.so")
	out, err := exec.Command("gcc", "-shared", "-fPIC", "-O1", "-Wall", "-Werror", "-o", plug, "testdata/plug.c", "-l:libfido2.so.1", "-ldl").CombinedOutput()
	if err != nil {
		if os.Getenv("GP_FIDO") != "" {
			panic(string(out))
		}
		os.Stdout.WriteString("the library or a compiler is missing: " + string(out))
		os.RemoveAll(dir)
		os.Exit(0)
	}
	names, Preload = []string{plug}, plug
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type hands struct {
	mu    sync.Mutex
	hints []string
	pins  []string // typed one after the other
	left  []int
	onPIN func()
}

func (h *hands) Hint(s string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.hints) == 0 || h.hints[len(h.hints)-1] != s {
		h.hints = append(h.hints, s)
	}
}

func (h *hands) said(s string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.ContainsFunc(h.hints, func(x string) bool { return strings.Contains(x, s) })
}

var errAway = errors.New("away")

func (h *hands) PIN(_ context.Context, wrong bool, left int) (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.onPIN != nil {
		h.onPIN()
	}
	h.left = append(h.left, left)
	if len(h.pins) == 0 {
		return "", errAway
	}
	p := h.pins[0]
	h.pins = h.pins[1:]
	return p, nil
}

func plug(t *testing.T, n int) []*softkey.Key {
	dir := t.TempDir()
	var out []*softkey.Key
	var paths []string
	for i := range n {
		k := softkey.Plug(t, filepath.Join(dir, string(rune('a'+i))))
		out, paths = append(out, k), append(paths, k.Path)
	}
	t.Setenv("GP_SOFTKEYS", strings.Join(paths, ":"))
	return out
}

func soon(t *testing.T) context.Context {
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(stop)
	return ctx
}

func types() map[string]int {
	return map[string]int{ssh.KeyAlgoSKED25519: EdDSA, ssh.KeyAlgoSKECDSA256: ES256}
}

// make1 makes a key and returns how to sign with it.
func make1(t *testing.T, h Hands, algo string, pin bool) (Key, *ssh.SecurityKey) {
	t.Helper()
	c, err := Create(soon(t), h, "ssh:", types()[algo], pin)
	if err != nil {
		t.Fatal(err)
	}
	k := Key{Application: "ssh:", Handle: c.Handle, Algorithm: types()[algo], Touch: true, PIN: pin}
	flags := byte(ssh.SKTouch)
	if pin {
		flags |= ssh.SKPIN
	}
	sk, err := ssh.NewSecurityKey(algo, c.Public, k.Application, flags, k.Handle)
	if err != nil {
		t.Fatal(err)
	}
	return k, sk
}

func check(t *testing.T, sk *ssh.SecurityKey, msg []byte, s *Signature, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sk.Signature(msg, s.Flags, s.Counter, s.Raw); err != nil {
		t.Fatal(err)
	}
	if _, err := sk.Signature(append([]byte("x"), msg...), s.Flags, s.Counter, s.Raw); err == nil {
		t.Fatal("a signature for something else passes")
	}
}

func TestTouch(t *testing.T) {
	for algo := range types() {
		d := plug(t, 1)[0]
		h := &hands{}
		k, sk := make1(t, h, algo, false)
		for _, msg := range [][]byte{[]byte("hello"), {}, make([]byte, 5000)} {
			s, err := Sign(soon(t), h, k, msg, 0)
			check(t, sk, msg, s, err)
		}
		if d.Touches.Load() != 4 || !slices.Equal(h.hints, []string{"Touch your security key"}) || h.left != nil {
			t.Errorf("%d touches, said %q", d.Touches.Load(), h.hints)
		}
		// Without a touch, for keys that want none.
		k.Touch = false
		for range 30 {
			if s, err := Sign(soon(t), h, k, []byte("x"), 0); err != nil || s.Flags != 0 || d.Touches.Load() != 4 {
				t.Fatal(s, err)
			}
		}
		if h.said("Another session is using the security key") {
			t.Error("one after the other gets in its own way")
		}
	}
}

func TestPIN(t *testing.T) {
	d := plug(t, 1)[0]
	if _, err := Create(soon(t), &hands{}, "ssh:", EdDSA, true); err != ErrNoPIN {
		t.Error("no PIN yet:", err)
	}
	d.Set(func() { d.PIN = "123456" })
	h := &hands{pins: []string{"123456"}}
	k, sk := make1(t, h, ssh.KeyAlgoSKED25519, true)
	// Wrong ones, among them some that cannot be a PIN and cost no try.
	h = &hands{pins: []string{"1111", "12", "2222\x00", "2222", "123456"}}
	msg := []byte("hello")
	s, err := Sign(soon(t), h, k, msg, 0)
	check(t, sk, msg, s, err)
	if s.Flags != 5 || !slices.Equal(h.left, []int{8, 7, 7, 7, 6}) {
		t.Errorf("flags %d, left %v", s.Flags, h.left)
	}
	// Whoever does not type it, does not sign.
	n := d.Asked.Load()
	if _, err := Sign(soon(t), &hands{}, k, msg, 0); err != errAway || d.Asked.Load() != n {
		t.Error(err)
	}
	// A key without that condition, on a device that has a PIN.
	h = &hands{pins: []string{"123456"}}
	k2, sk2 := make1(t, h, ssh.KeyAlgoSKECDSA256, false)
	h = &hands{}
	s, err = Sign(soon(t), h, k2, msg, 0)
	check(t, sk2, msg, s, err)
	if len(h.left) != 0 {
		t.Error("asked for a PIN without need")
	}
	h = &hands{pins: []string{"0000", "0000", "0000", "0000", "0000", "0000", "0000", "0000", "123456"}}
	if _, err = Sign(soon(t), h, k, msg, 0); err != ErrBlocked || len(h.left) != 8 {
		t.Error(err, h.left)
	}
	if _, err = Sign(soon(t), h, k, msg, 0); err != ErrBlocked || len(h.left) != 8 {
		t.Error("still blocked:", err, h.left)
	}
}

func TestFinger(t *testing.T) {
	d := plug(t, 1)[0]
	d.Set(func() { d.PIN, d.Finger = "123456", true })
	h := &hands{}
	k, sk := make1(t, h, ssh.KeyAlgoSKED25519, true)
	s, err := Sign(soon(t), h, k, []byte("x"), 0)
	check(t, sk, []byte("x"), s, err)
	if h.left != nil || !h.said("finger") {
		t.Errorf("%v %q", h.left, h.hints)
	}
}

func TestSeveral(t *testing.T) {
	list := plug(t, 3)
	for _, d := range list {
		d.NoTouch.Store(true)
	}
	list[1].NoTouch.Store(false)
	h := &hands{}
	k, sk := make1(t, h, ssh.KeyAlgoSKECDSA256, false)
	if !h.said("several") || list[1].Touches.Load() != 2 || list[1].Asked.Load() != 1 {
		t.Errorf("%q", h.hints)
	}
	h = &hands{}
	n := list[0].Asked.Load() + list[2].Asked.Load()
	s, err := Sign(soon(t), h, k, []byte("x"), 0)
	check(t, sk, []byte("x"), s, err)
	if h.said("several") || list[0].Asked.Load()+list[2].Asked.Load() != n {
		t.Errorf("asked the wrong ones: %q", h.hints)
	}
	k.Handle = []byte("somebody else's")
	if _, err := Sign(soon(t), h, k, []byte("x"), 0); err != ErrOther {
		t.Error(err)
	}
}

func TestTrouble(t *testing.T) {
	d := plug(t, 1)[0]
	d.Set(func() { d.OnlyES = true })
	if _, err := Create(soon(t), &hands{}, "ssh:", EdDSA, false); err != ErrKind {
		t.Error(err)
	}
	k, sk := make1(t, &hands{}, ssh.KeyAlgoSKECDSA256, false)
	path := d.Path
	t.Setenv("GP_SOFTKEYS", path+"nothing")
	if _, err := Sign(soon(t), &hands{}, k, nil, 0); err == nil || !strings.Contains(err.Error(), "may not use") {
		t.Error(err)
	}
	t.Setenv("GP_SOFTKEYS", "")
	if _, err := Sign(soon(t), &hands{}, k, nil, 0); err != ErrMissing {
		t.Error(err)
	}
	// It is plugged in while the program waits.
	h := &hands{}
	go func() {
		for !h.said("Plug in") {
			time.Sleep(5 * time.Millisecond)
		}
		os.Setenv("GP_SOFTKEYS", path)
	}()
	s, err := Sign(soon(t), h, k, []byte("x"), 10*time.Second)
	check(t, sk, []byte("x"), s, err)
	// Nobody touches it, and the user gives up.
	d.NoTouch.Store(true)
	ctx, stop := context.WithCancel(t.Context())
	h = &hands{}
	go func() {
		for !h.said("Touch") {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(50 * time.Millisecond)
		stop()
	}()
	start := time.Now()
	if _, err := Sign(ctx, h, k, []byte("x"), 0); !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Error(err, time.Since(start))
	}
	for i := 0; d.Canceled.Load() == 0 && i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if d.Canceled.Load() == 0 {
		t.Error("the device blinks on")
	}
	d.NoTouch.Store(false)
	s, err = Sign(soon(t), &hands{}, k, []byte("x"), 0)
	check(t, sk, []byte("x"), s, err)
}

// Sessions take turns.
func TestTurns(t *testing.T) {
	plug(t, 1)
	k, sk := make1(t, &hands{}, ssh.KeyAlgoSKECDSA256, false)
	var all sync.WaitGroup
	var waited sync.Map
	for i := range 8 {
		all.Go(func() {
			h := &hands{}
			s, err := Sign(soon(t), h, k, []byte{byte(i)}, 0)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := sk.Signature([]byte{byte(i)}, s.Flags, s.Counter, s.Raw); err != nil {
				t.Error(err)
			}
			if h.said("Another session") {
				waited.Store(i, true)
			}
		})
	}
	all.Wait()
	n := 0
	waited.Range(func(any, any) bool { n++; return true })
	if n == 0 {
		t.Error("nobody waited")
	}
}
