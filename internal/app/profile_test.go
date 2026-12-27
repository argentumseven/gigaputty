package app

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/termlog"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func TestProfileAppData(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, vault.Suggest(), true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	w := &window{t: t, out: map[string]*strings.Builder{}, tabs: map[string]TabInfo{}, runs: map[string]Run{}, reply: map[string]any{}}
	if _, err := New(w, Options{Dir: dir, Keyring: noKeyring{}}); err == nil {
		t.Fatal("opened without master passphrase")
	}
	a, err := New(w, Options{Dir: dir, Profile: p, Keyring: noKeyring{}})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	defer a.Shutdown()
	const canary = "button-secret-14789"
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	scan := func() {
		t.Helper()
		check(filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return err
			}
			b, err := os.ReadFile(path)
			if bytes.Contains(b, []byte(canary)) {
				t.Errorf("readable secret in %s", path)
			}
			return err
		}))
	}
	keyPath := filepath.Join(dir, "profile.key")
	if err := a.SaveText(keyPath, canary); err == nil {
		t.Fatal("export overwrote profile key")
	}
	if l, err := termlog.Open(termlog.Options{Path: keyPath, Format: termlog.Cast, Profile: p}); err == nil {
		l.Close()
		t.Fatal("log overwrote profile key")
	}
	inner := vault.Suggest()
	check(a.vault.Protect("", vault.Protection{Passphrase: inner}))
	check(a.vault.Set("demo", canary))
	a.vault.Lock()
	if !a.vault.Status().Locked {
		t.Fatal("password vault failed to lock")
	}
	bar, err := a.SaveBar(model.ButtonBar{Name: "Test button bar", Buttons: []model.Button{{Label: "Test", Action: "send", Value: canary}}})
	check(err)
	_, err = a.SaveSession(model.Session{Name: "Test", Protocol: model.ProtoSSH, Host: "localhost", Notes: canary}, Passwords{})
	check(err)
	_, err = a.SaveSnippet(model.Snippet{Name: "Test", Body: canary})
	check(err)
	s := a.State()
	if len(s.Problems) != 0 || len(s.Sessions) != 1 || s.Sessions[0].Notes != canary || len(s.Snippets) != 1 || s.Snippets[0].Body != canary {
		t.Fatal(s.Problems)
	}
	hasBar := func() bool {
		return slices.ContainsFunc(a.State().Bars, func(v model.ButtonBar) bool {
			return v.Name == bar.Name && len(v.Buttons) == 1 && v.Buttons[0].Value == canary
		})
	}
	if !hasBar() {
		t.Fatal("missing button")
	}
	scan()
	check(a.vault.Unlock(inner))
	if got, ok := a.vault.Get("demo"); !ok || got != canary {
		t.Fatal("missing vaulted password")
	}
	a.vault.Lock()
	sync := filepath.Join(dir, "test.gpsync")
	pass := vault.Suggest()
	x, err := a.store.PrepareExchange(a.rules, sync, pass, true, true)
	check(err)
	check(x.Apply(false))
	check(a.DeleteBar(bar.ID))
	x, err = a.store.PrepareExchange(a.rules, sync, pass, false, true)
	check(err)
	check(x.Apply(false))
	if !hasBar() {
		t.Fatal("import lost button")
	}
	scan()
	check(x.Apply(true))
	if hasBar() {
		t.Fatal("undo failed")
	}
	for _, ext := range []string{"py", "js"} {
		src := "print('" + canary + "')"
		if ext == "py" {
			_, err := a.SaveScript("profile_helper.py", "message='"+canary+"'")
			check(err)
			src = "from profile_helper import message\nprint(message)"
		}
		path, err := a.SaveScript("script."+ext, src)
		check(err)
		text, err := a.ReadScript(path)
		check(err)
		if text != src {
			t.Fatal("script lost")
		}
		if _, err := exec.LookPath("python3"); ext == "py" && err == nil {
			r := &scriptAPI{a: a, t: &Tab{}, file: path}
			check(r.python(t.Context()))
			if !strings.Contains(strings.Join(w.prints, ""), canary) {
				t.Fatal("no python output")
			}
		}
	}
	cfg := filepath.Join(dir, "configurations", "router.cfg")
	_, err = a.writeNew(cfg, "both", canary)
	check(err)
	_, err = a.writeNew(cfg, "add", canary)
	check(err)
	if got, err := p.Read(cfg); err != nil || string(got) != canary+canary {
		t.Fatal("saved configuration", err)
	}
	logPath := filepath.Join(dir, "logs", "one.log")
	data := bytes.Repeat([]byte(canary), 12000)
	for range 2 {
		l, err := termlog.Open(termlog.Options{Path: logPath, Format: termlog.Raw, Profile: p})
		check(err)
		check(l.Write(data, data))
		check(l.Close())
	}
	got, err := p.ReadSelected(logPath)
	check(err)
	if !bytes.Equal(got, bytes.Repeat(data, 2)) {
		t.Fatalf("log append lost data (%d)", len(got))
	}
	export := filepath.Join(t.TempDir(), "session.log")
	check(p.ExportCopy(logPath, export))
	if data, err := os.ReadFile(export); err != nil || !bytes.Equal(got, data) {
		t.Fatal("bad export", err)
	}
	if err := p.ExportCopy(cfg, export); err == nil {
		t.Fatal("overwrote exported data")
	}
	if err := p.ExportCopy(cfg, filepath.Join(dir, "clear.cfg")); err == nil {
		t.Fatal("exported plaintext in protected profile")
	}
	info, err := os.Stat(logPath)
	check(err)
	check(os.Truncate(logPath, info.Size()-1))
	if _, err = p.ReadSelected(logPath); err == nil {
		t.Fatal("read damaged recording")
	}
	if err := p.ExportCopy(logPath, export+".bad"); err == nil {
		t.Fatal("exported damaged log")
	}
	if _, err := os.Stat(export + ".bad"); !os.IsNotExist(err) {
		t.Fatal("left partial export")
	}
	castPath := filepath.Join(dir, "logs", "one.cast")
	l, err := termlog.Open(termlog.Options{Path: castPath, Format: termlog.Cast, Profile: p, Title: canary})
	check(err)
	check(l.Write([]byte(canary), []byte(canary)))
	check(l.Close())
	r, err := OpenRecording(a, castPath)
	check(err)
	r.Close()
	_, err = a.ReadRecording(castPath)
	check(err)
	scan()
}
