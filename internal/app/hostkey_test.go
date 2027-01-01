package app

import (
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/transport"
)

// A key that replaces a trusted one is not accepted by a decision alone,
// whatever window sends it.
func TestChangedKeyIsNamed(t *testing.T) {
	a, w := open(t)
	const sum, former = "SHA256:47DEQpj8HBSa+/TImW+5JCeuQeRkm5NMpJWZG3hSuFU", "SHA256:n4bQgYhMfWWaL+qgxVrQFaO/TxsrC4Is0V1sFbDwCgg"
	q := transport.HostKeyQuestion{Host: "sw1:22", SHA256: sum, Changed: true, Known: []string{"ssh-ed25519 " + former}}
	ask := &prompter{a: a}
	for _, c := range []struct {
		name   string
		answer any
		want   transport.Decision
		fails  bool
	}{
		{"one click", "always", "", true},
		{"one click for now", "once", "", true},
		{"no key named", KeyAnswer{Decision: transport.Always}, "", true},
		{"the former key", KeyAnswer{transport.Always, former}, "", true},
		{"a part of it", KeyAnswer{transport.Once, sum[len(sum)-8:]}, "", true},
		{"this key", KeyAnswer{transport.Always, sum}, transport.Always, false},
		{"this key for now", KeyAnswer{transport.Once, sum}, transport.Once, false},
		{"blocked", "revoke", transport.Revoke, false},
		{"refused", "", transport.Reject, false},
	} {
		w.says("hostkey", c.answer)
		d, err := ask.HostKey(t.Context(), q)
		if d != c.want || (err != nil) != c.fails || err != nil && !strings.Contains(err.Error(), "not confirmed") {
			t.Errorf("%s: %q, %v", c.name, d, err)
		}
	}
	// The first key of a server needs no more than before.
	w.says("hostkey", "always")
	if d, err := ask.HostKey(t.Context(), transport.HostKeyQuestion{Host: "sw2:22", SHA256: sum}); d != transport.Always || err != nil {
		t.Errorf("a first key: %q, %v", d, err)
	}
}
