package transport

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func hostKey(t *testing.T) ssh.PublicKey {
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// A known server must not turn into a new one because its list cannot be read.
func TestUnreadableHosts(t *testing.T) {
	dir := t.TempDir()
	o, p := options(t, model.Session{Protocol: "ssh", Host: "10.0.0.1"})
	for _, h := range []*HostStore{{Path: dir}, {Path: filepath.Join(dir, "none"), System: dir}} { // a folder cannot be read
		p.host = Always
		if err := h.check(context.Background(), o, "10.0.0.1:22", hostKey(t)); err == nil || !strings.Contains(err.Error(), "the known hosts cannot be read") {
			t.Error(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "none")); err == nil {
		t.Error("trusted all the same")
	}
}

// Two windows that trust servers at the same time both keep theirs.
func TestHostsOfTwoWindows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "known_hosts")
	os.WriteFile(path, []byte("# by hand, without a line break"), 0o600)
	a, b := &HostStore{Path: path}, &HostStore{Path: path}
	var wg sync.WaitGroup
	for i := range 10 {
		for n, h := range []*HostStore{a, b} {
			wg.Go(func() {
				if err := h.remember("10."+string(rune('0'+n))+".0."+string(rune('0'+i))+":22", hostKey(t), nil); err != nil {
					t.Error(err)
				}
			})
		}
	}
	wg.Wait()
	list, err := a.List()
	if err != nil || len(list) != 20 {
		t.Fatal(len(list), err)
	}
	for _, row := range list {
		if row.Hosts == "10.0.0.3" {
			if err := a.Forget(row); err != nil {
				t.Fatal(err)
			}
		}
	}
	if list, _ = b.List(); len(list) != 19 {
		t.Error(len(list))
	}
	if data, _ := os.ReadFile(path); !strings.HasPrefix(string(data), "# by hand, without a line break\n") {
		t.Errorf("%q", data[:40])
	}
}

// One key must not be trusted for every server.
func TestAddPattern(t *testing.T) {
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostKey(t))))
	h := &HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")}
	for _, host := range []string{"*", "10.0.0.?", "[*]:22", "good.test,*", "!bad.test"} {
		if h.Add(host+" "+key) == nil {
			t.Errorf("accepted %q", host)
		}
	}
	if list, _ := h.List(); len(list) != 0 {
		t.Error(list)
	}
	if err := h.Add("good.test,[10.0.0.1]:2222 " + key); err != nil {
		t.Error(err)
	}
}
