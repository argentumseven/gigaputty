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
	// A key that was accepted once counts for the first connection of a tab that
	// was opened from there, and only this key at this address.
	from, to := &Tab{app: a}, &Tab{app: a}
	w.says("hostkey", KeyAnswer{transport.Once, sum})
	if d, err := from.prompter().HostKey(t.Context(), q); d != transport.Once || err != nil {
		t.Fatal(d, err)
	}
	from.accepted.Range(func(k, v any) bool { to.vouched.Store(k, v); return true })
	w.says("hostkey", "")
	elsewhere, another := q, q
	elsewhere.Host, another.SHA256 = "sw2:22", former
	for _, c := range []struct {
		q    transport.HostKeyQuestion
		want transport.Decision
	}{{elsewhere, transport.Reject}, {another, transport.Reject}, {q, transport.Once}, {q, transport.Reject}} {
		if d, err := to.prompter().HostKey(t.Context(), c.q); d != c.want || err != nil {
			t.Errorf("%s %s: %q, %v", c.q.Host, c.q.SHA256, d, err)
		}
	}
	// The first key of a server needs no more than before.
	w.says("hostkey", "always")
	if d, err := ask.HostKey(t.Context(), transport.HostKeyQuestion{Host: "sw2:22", SHA256: sum}); d != transport.Always || err != nil {
		t.Errorf("a first key: %q, %v", d, err)
	}
}
