package app

import (
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/serve"
)

func TestServerEncryptionPolicy(t *testing.T) {
	a, _ := open(t)
	a.admin = policy.Policy{Off: []string{"oldEncryption"}}
	err := a.StartServer(serve.Options{Kind: serve.SCP, Dir: t.TempDir(), Host: "127.0.0.1", Port: 1, User: "u", Password: "p", OldAlgorithms: true})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "obsolete encryption") {
		a.StopServer(serve.SCP)
		t.Fatal(err)
	}
	if p, q := a.NewPassword(), a.NewPassword(); len(p) != 16 || p == q || strings.Trim(p, "abcdefghijklmnopqrstuvwxyz234567") != "" {
		t.Error(p, q)
	}
}
