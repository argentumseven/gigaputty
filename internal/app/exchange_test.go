package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func TestEncryptedExchange(t *testing.T) {
	source, _ := open(t)
	dest, _ := open(t)
	path := filepath.Join(t.TempDir(), "team.gpsync")
	pass := "A long test passphrase, 1"
	row := model.Session{ID: "core", Name: "router", Host: "router.example", Protocol: "ssh", Folder: "campus", Notes: "sensitive", CredentialID: "sensitive"}
	row.SSH.IdentityFiles = []string{"sensitive"}
	row.SSH.Command = "sensitive"
	if _, err := source.store.SaveSessions(row, model.Session{Protocol: "local", Name: "sensitive"}); err != nil {
		t.Fatal(err)
	}
	_, err := source.store.SaveButtonBar(model.ButtonBar{ID: "test", Name: "Network", Buttons: []model.Button{{Label: "Connect", Action: "session", Value: "core"}, {Action: "send", Value: "sensitive"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.rules.Save(keywords.Set{ID: "ports", Name: "Ports", Rules: []keywords.Rule{{Pattern: "UP", Color: "green"}}}); err != nil {
		t.Fatal(err)
	}
	if err := source.store.SetUIState("window", []byte(`{"look":{"custom":[{"id":"mine","name":"Ocean","colors":{},"shape":{}}]},"extra":"sensitive"}`)); err != nil {
		t.Fatal(err)
	}
	preview := func(a *App, writing bool) string {
		t.Helper()
		p, err := a.PreviewExchange(path, pass, writing, false)
		if err != nil {
			t.Fatal(err)
		}
		return p.ID
	}
	export := preview(source, true)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("preview wrote a file")
	}
	if err := source.ApplyExchange(export, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("router")) {
		t.Fatal("bad export", err)
	}
	plain, err := vault.OpenPortable(pass, data)
	if err != nil || bytes.Contains(plain, []byte("sensitive")) || !bytes.Contains(plain, []byte("router")) {
		t.Fatal("unexpected content", err)
	}
	for _, want := range []string{"Ports", "Ocean", "Connect", "campus"} {
		if !bytes.Contains(plain, []byte(want)) {
			t.Fatal("missing", want)
		}
	}
	id := preview(dest, false)
	if err := dest.ApplyExchange(id, false); err != nil {
		t.Fatal(err)
	}
	if err := dest.ApplyExchange(id, false); err == nil {
		t.Fatal("reapplied stale preview")
	}
	if tree, err := dest.store.Sessions(); err != nil || len(tree.Sessions) != 1 || tree.Sessions[0].Host != row.Host {
		t.Fatal(err, tree)
	}
	if err := dest.ApplyExchange(id, true); err != nil {
		t.Fatal(err)
	}
	if tree, err := dest.store.Sessions(); err != nil || len(tree.Sessions) != 0 {
		t.Fatal("undo", err)
	}
	id = preview(dest, false)
	if err := dest.store.AddFolder("local edit"); err != nil {
		t.Fatal(err)
	}
	if err := dest.ApplyExchange(id, false); err == nil {
		t.Fatal("ignored local edit")
	}
	id = preview(dest, false)
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := dest.ApplyExchange(id, false); err == nil {
		t.Fatal("accepted changed file")
	}
	if _, err := dest.PreviewExchange(path, pass, false, false); err == nil {
		t.Fatal("accepted tampering")
	}
}

// A new file follows the rules. One that a team already shares keeps its
// passphrase, also when it is written again.
func TestExchangePassphrase(t *testing.T) {
	a, _ := open(t)
	path := filepath.Join(t.TempDir(), "team.gpsync")
	const old, wrong = "a phrase from before", "a phrase from nowhere"
	if _, err := a.PreviewExchange(path, old, true, false); err == nil || !strings.Contains(err.Error(), "an uppercase letter, a number and a symbol") {
		t.Fatal(err)
	}
	data, err := vault.SealPortable(old, []byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := a.PreviewExchange(path, wrong, true, false); err == nil {
		t.Fatal("replaced a file without its passphrase")
	}
	p, err := a.PreviewExchange(path, old, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.ApplyExchange(p.ID, false); err != nil {
		t.Fatal(err)
	}
	if data, _ = os.ReadFile(path); len(data) == 0 {
		t.Fatal("nothing written")
	}
	if _, err := vault.OpenPortable(old, data); err != nil {
		t.Fatal(err)
	}
}
