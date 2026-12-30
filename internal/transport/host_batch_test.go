package transport

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

func TestHostEditSnapshotAndScope(t *testing.T) {
	o, _ := options(t, model.Session{Protocol: "ssh", Host: "one"})
	h := o.Hosts
	a, b, c := hostKey(t), hostKey(t), hostKey(t)
	pub := func(k ssh.PublicKey) string { return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) }
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	list := func() []KnownHost { v, e := h.List(); must(e); return v }
	read := func() []byte { data, e := os.ReadFile(h.Path); must(e); return data }
	must(os.WriteFile(h.Path, []byte("# keep\nunknown data\none "+pub(a)+"\ntwo "+pub(a)+"\nthree "+pub(b)+"\n"), 0600))
	snapshot := list()
	must(h.AddAuthority("*.test", pub(a)))
	before := read()
	if err := h.Edit(snapshot, HostEdit{Delete: snapshot}); !errors.Is(err, errTrustChanged) || !bytes.Equal(before, read()) {
		t.Fatal("changed after review", err)
	}
	rows := list()
	for _, bad := range []HostEdit{
		{Delete: rows, Revoke: []BlockTarget{{SHA256: rows[0].SHA256}}},
		{Unblock: rows},
		{Delete: []KnownHost{rows[0], rows[0]}},
		{Delete: []KnownHost{rows[1], {Hosts: "missing"}}},
		{Revoke: []BlockTarget{{SHA256: rows[1].SHA256}, {SHA256: rows[2].SHA256, PublicKey: pub(c)}}},
		{Revoke: []BlockTarget{{SHA256: rows[0].SHA256}}, Reason: "bad\nnote"},
	} {
		if err := h.Edit(rows, bad); err == nil || !bytes.Equal(before, read()) {
			t.Fatal("partially committed or accepted a wrong action", bad, err)
		}
	}
	must(h.Edit(rows, HostEdit{Delete: rows[:1]}))
	rows = list()
	if len(rows) != 3 || rows[0].Hosts != "two" || !rows[2].Authority {
		t.Fatal(rows)
	}
	must(h.Edit(rows, HostEdit{Revoke: []BlockTarget{{SHA256: rows[0].SHA256}, {SHA256: ssh.FingerprintSHA256(c), PublicKey: pub(c)}}, Reason: "retired"}))
	rows = list()
	if len(rows) != 3 || rows[0].Hosts != "three" || !rows[1].Revoked || !rows[2].Revoked || strings.Count(string(read()), "@revoked ") != 2 {
		t.Fatal(rows)
	}
	if err := h.Edit(rows, HostEdit{Delete: rows}); err == nil {
		t.Fatal("deleted revocations")
	}
	must(h.Edit(rows, HostEdit{Unblock: rows[1:]}))
	if got := string(read()); got != "# keep\nunknown data\nthree "+pub(b)+"\n" {
		t.Fatal(got)
	}
}

func TestHostFingerprintBlock(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "router"})
	h := o.Hosts
	profile, err := vault.OpenProfile(filepath.Dir(h.Path), vault.Suggest(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer profile.Close()
	h.Profile = profile
	a, b := hostKey(t), hostKey(t)
	fp := ssh.FingerprintSHA256(a)
	h.System = filepath.Join(t.TempDir(), "external_hosts")
	external := knownhosts.Line([]string{"router:22"}, a) + "\n" + digestMarker + ssh.FingerprintSHA256(b) + "\n"
	if err := os.WriteFile(h.System, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.Edit(nil, HostEdit{Revoke: []BlockTarget{{SHA256: fp}}, Reason: "replace"}); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(h.Path); err != nil || bytes.Contains(data, []byte("replace")) || bytes.Contains(data, []byte(fp)) {
		t.Fatal("unencrypted fingerprint", err)
	}
	rows, err := h.List()
	if err != nil || len(rows) != 1 || !rows[0].Revoked || rows[0].SHA256 != fp || !strings.HasSuffix(rows[0].Note, "replace") {
		t.Fatal(rows, err)
	}
	for _, key := range []ssh.PublicKey{a, &ssh.Certificate{Key: a, SignatureKey: b}, &ssh.Certificate{Key: b, SignatureKey: a}} {
		var blocked *RevokedHostKey
		if err := h.check(t.Context(), o, "router:22", key); !errors.As(err, &blocked) || !blocked.InProfile || blocked.External || blocked.Fingerprint != fp || len(p.hostKeys) != 0 {
			t.Fatal(err)
		}
	}
	if _, _, block, err := h.inspectHost("router:22", b); err != nil || block != nil {
		t.Fatal("external comment became local block", err)
	}
	if err := h.RevokePublic(string(ssh.MarshalAuthorizedKey(a)), fp, "second"); err == nil {
		t.Fatal("duplicate revocation")
	}
	if n, err := h.ClearSSH(true); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err := h.Unblock(rows[0]); err != nil {
		t.Fatal(err)
	}
	if err := h.check(t.Context(), o, "router:22", a); err != nil || len(p.hostKeys) != 0 {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(h.System); err != nil || string(data) != external {
		t.Fatal("changed external file", err)
	}
}

func TestParseRevocations(t *testing.T) {
	k := hostKey(t)
	fp := ssh.FingerprintSHA256(k)
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k)))
	raw := "\ufeff# ignored\r\n" + fp + "\r\n" + pub + " sensitive-comment\n@revoked * " + pub + "\nrouter " + pub + "\n@cert-authority *.example " + pub
	items, err := ParseRevocations(raw)
	if err != nil || len(items) != 5 {
		t.Fatal(items, err)
	}
	for i, v := range items {
		if v.SHA256 != fp || v.Unmarked != (i >= 3) || i != 0 && v.PublicKey != pub || strings.Contains(v.Origin, "sensitive") {
			t.Fatal(i, v)
		}
	}
	for _, bad := range []string{"# comment", "secret", "SHA256:short", fp + "=", fp[:len(fp)-1] + "B", fp + "\nprivate-secret", pub + "\n-----BEGIN OPENSSH PRIVATE KEY-----", "@unknown * " + pub, "# ignored\n\x00" + fp, strings.Repeat(fp+"\n", 2049), strings.Repeat("x", 1<<20+1)} {
		if got, err := ParseRevocations(bad); err == nil || len(got) > 0 || strings.Contains(err.Error(), "secret") {
			t.Fatal("accepted invalid list or leaked input", err)
		}
	}
}
