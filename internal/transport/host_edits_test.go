package transport

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

func TestRevocationLifecycle(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "one"})
	h := o.Hosts
	profile, err := vault.OpenProfile(filepath.Dir(h.Path), "Purple otter climbs 47 fjords!", true)
	if err != nil {
		t.Fatal(err)
	}
	defer profile.Close()
	h.Profile = profile
	k := hostKey(t)
	pub := string(ssh.MarshalAuthorizedKey(k))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(h.Add("one,two " + pub))
	must(h.AddAuthority("*.test", pub))
	list, err := h.List()
	must(err)
	if len(list) != 3 {
		t.Fatal(list)
	}
	if err := h.Revoke(list[2], "embedded\nnewline"); err == nil {
		t.Fatal("multiline annotation")
	}
	must(h.Revoke(list[2], "old signing key"))
	rows, err := h.List()
	must(err)
	if len(rows) != 1 || !rows[0].Revoked || !strings.HasSuffix(rows[0].Note, "old signing key") {
		t.Fatal(rows)
	}
	data, err := os.ReadFile(h.Path)
	must(err)
	if bytes.Contains(data, []byte("old signing key")) || bytes.Contains(data, []byte("revoked")) {
		t.Fatal("unencrypted revocation")
	}
	if err := h.Forget(rows[0]); err == nil {
		t.Fatal("forgot a revoked key")
	}
	if err := h.Unblock(list[0]); err == nil {
		t.Fatal("removed via stale entry")
	}
	if err := h.AddAuthority("*.test", pub); err == nil {
		t.Fatal("added a blocked authority")
	}
	if err := h.Add("three " + pub); err == nil {
		t.Fatal("imported blocked key")
	}
	n, err := h.ClearSSH(true)
	must(err)
	if n != 0 {
		t.Fatal(n)
	}
	h.System = filepath.Join(t.TempDir(), "known_hosts")
	must(os.WriteFile(h.System, []byte("three "+pub), 0600))
	p.host = Always
	for _, addr := range []string{"one:22", "two:2222", "three:22", "alias:22"} {
		if err := h.check(t.Context(), o, addr, k); !errors.Is(err, errKeyRevoked) {
			t.Fatal(addr, err)
		}
	}
	if err := h.check(t.Context(), o, "alias:22", &ssh.Certificate{Key: hostKey(t), SignatureKey: k}); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatal(err)
	}
	if len(p.hostKeys) != 0 {
		t.Fatal("asked to accept a revoked key")
	}
	other := &HostStore{Path: filepath.Join(t.TempDir(), "known_hosts")}
	if _, _, blocked, err := other.lookup("one:22", k); err != nil || blocked {
		t.Fatal(blocked, err)
	}
	must(h.Unblock(rows[0]))
	if entries, err := h.List(); err != nil || len(entries) != 0 {
		t.Fatal(entries, err)
	}
	if trusted, _, blocked, err := h.lookup("one:22", k); err != nil || trusted || blocked {
		t.Fatal(trusted, blocked, err)
	}
	if trusted, _, _, err := h.lookup("three:22", k); err != nil || !trusted {
		t.Fatal("external trust file changed", err)
	}
}

func TestRotationPreservesAliasesAndRejectsStaleApproval(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "one"})
	h := o.Hosts
	old, next, another := hostKey(t), hostKey(t), hostKey(t)
	_, rsa := rsaKey(t, 2048)
	line := func(host string, k ssh.PublicKey) string { return host + " " + string(ssh.MarshalAuthorizedKey(k)) }
	data := line("one,two", old) + line("one", rsa) + line("[one]:2222", old) + "# keep me\n"
	if err := os.WriteFile(h.Path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := h.check(t.Context(), o, "one:22", next); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		addr string
		key  ssh.PublicKey
		want bool
	}{
		{"one:22", next, true}, {"one:22", old, false}, {"one:22", rsa, true}, {"two:22", old, true}, {"one:2222", old, true},
	} {
		ok, _, _, err := h.lookup(v.addr, v.key)
		if err != nil || ok != v.want {
			t.Fatal(v.addr, v.key.Type(), ok, err)
		}
	}
	if err := h.remember("one:22", another, p.hostKeys[0].Known); !errors.Is(err, errTrustChanged) {
		t.Fatal("stale approval", err)
	}
	a, err := h.List()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(h.Path)
	if err != nil || !bytes.Contains(before, []byte("# keep me")) {
		t.Fatal(err)
	}
	stale := a[0]
	stale.Hosts = "changed"
	if err := h.Revoke(stale, ""); !errors.Is(err, errTrustChanged) {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(h.Path)
	if !bytes.Equal(before, after) {
		t.Fatal("failed edit changed the trust file")
	}
}

func TestBlockPresentedKeyAndMaintenance(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "one"})
	h := o.Hosts
	k := hostKey(t)
	p.host = Revoke
	if err := h.check(t.Context(), o, "one:22", k); !errors.Is(err, errKeyRevoked) {
		t.Fatal(err)
	}
	if err := h.recheck("one:22", k, nil); !errors.Is(err, errKeyRevoked) {
		t.Fatal(err)
	}
	if err := h.remember("one:22", k, nil); !errors.Is(err, errKeyRevoked) {
		t.Fatal(err)
	}
	_, small := rsaKey(t, 1024)
	if err := h.Add(knownhosts.Line([]string{"old:22"}, small)); err != nil {
		t.Fatal(err)
	}
	o.Maintenance = true
	if err := h.check(t.Context(), o, "old:22", small); err == nil || !strings.Contains(err.Error(), "2048") {
		t.Fatal(err)
	}
}

func TestPreemptiveBlock(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "third"})
	key := hostKey(t)
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
	for _, bad := range []string{"", pub + "\n" + pub, "-----BEGIN OPENSSH PRIVATE KEY-----", "no-pty " + pub} {
		if _, err := ReadBlockKey(bad); err == nil {
			t.Error("accepted invalid input")
		}
	}
	view, err := ReadBlockKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	h := o.Hosts
	if err := h.RevokePublic(pub, "other", ""); err == nil {
		t.Fatal("stale fingerprint")
	}
	if err := h.RevokePublic(pub+" ignored", view.SHA256, "retired"); err != nil {
		t.Fatal(err)
	}
	if err := h.RevokePublic(pub, view.SHA256, ""); err == nil {
		t.Fatal("lost original note")
	}
	if err := h.check(t.Context(), o, "third:2222", key); !errors.Is(err, errKeyRevoked) || !strings.Contains(err.Error(), view.SHA256) || len(p.hostKeys) > 0 {
		t.Fatal(err)
	}
}

func TestRefreshRevocations(t *testing.T) {
	ca := (*party)(nil).issue(t, "Local issuer", "p256", isCA)
	original := ca.revoke(t, time.Hour, nil)
	path := put(t, filepath.Join(t.TempDir(), "local.crl"), original)
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := RevocationLists(path)
	if err != nil || len(first) != 1 || first[0].Issuer == "" || len(first[0].SHA256) != 64 {
		t.Fatal(first, err)
	}
	if err := os.WriteFile(path, make([]byte, len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	refresh, err := RevocationLists(path)
	if err != nil || len(refresh) != 1 || refresh[0].Problem == "" || refresh[0].SHA256 != "" {
		t.Fatal("stale result", refresh, err)
	}
}

func TestRevocationSources(t *testing.T) {
	o, p := options(t, model.Session{Protocol: "ssh", Host: "one"})
	h, k := o.Hosts, hostKey(t)
	h.System = filepath.Join(t.TempDir(), "known_hosts")
	raw := string(ssh.MarshalAuthorizedKey(k))
	fingerprint := fingerprintSHA256(k.Marshal())
	check := func(local, external bool) {
		t.Helper()
		err := h.check(t.Context(), o, "one:22", k)
		var b *RevokedHostKey
		if !errors.As(err, &b) || b.Fingerprint != fingerprint || b.InProfile != local || b.External != external || b.JustBlocked || len(p.hostKeys) > 0 {
			t.Fatal(b, err)
		}
		if !strings.Contains(err.Error(), fingerprint) || strings.Contains(err.Error(), "Remove block") != local || strings.Contains(err.Error(), ".ssh/known_hosts") != external {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(h.System, []byte("@revoked one "+raw), 0600); err != nil {
		t.Fatal(err)
	}
	check(false, true)
	if err := h.RevokePublic(raw, fingerprint, ""); err != nil {
		t.Fatal(err)
	}
	check(true, true)
	if err := os.WriteFile(h.System, []byte("one "+raw), 0600); err != nil {
		t.Fatal(err)
	}
	check(true, false)
}
