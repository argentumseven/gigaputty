package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestSessions(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.SaveSessions(model.Session{Host: "a", Folder: " Site / Core/"}, model.Session{Name: "b", Folder: "Site2"})
	if err != nil || saved[0].ID == "" || saved[0].Name != "a" || saved[0].Folder != "Site/Core" {
		t.Fatalf("%v %+v", err, saved)
	}
	if err := s.RenameFolder("Site", "Lab/Old"); err != nil {
		t.Fatal(err)
	}
	tree, _ := s.Sessions()
	if want := []string{"Lab", "Lab/Old", "Lab/Old/Core", "Site2"}; !reflect.DeepEqual(tree.Folders, want) || tree.Sessions[0].Folder != "Lab/Old/Core" {
		t.Errorf("%+v", tree)
	}
	if s.RenameFolder("Lab", "Lab/x") == nil {
		t.Error("moved a folder into itself")
	}
	if err := s.DeleteFolder("Lab"); err != nil {
		t.Fatal(err)
	}
	if tree, _ = s.Sessions(); len(tree.Sessions) != 1 || len(tree.Folders) != 1 {
		t.Errorf("%+v", tree)
	}

	// Several windows share the files.
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			o, _ := Open(s.Dir)
			if _, err := o.SaveSessions(model.Session{Name: "p"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if tree, _ = s.Sessions(); len(tree.Sessions) != 21 {
		t.Errorf("%d sessions, updates were lost", len(tree.Sessions))
	}

	os.WriteFile(filepath.Join(s.Dir, fileSessions), []byte("{broken"), 0o600)
	if _, err := s.SaveSessions(model.Session{Name: "x"}); err == nil {
		t.Error("overwrote a damaged file")
	}
}

func TestDefaultsAndItems(t *testing.T) {
	s, _ := Open(t.TempDir())
	set, err := s.Settings()
	if err != nil || set.Terminal.Scrollback != 20000 {
		t.Fatalf("%v %+v", err, set)
	}
	set.CopyOnSelect = true
	s.SaveSettings(set)
	if got, _ := s.Settings(); !reflect.DeepEqual(got, set) {
		t.Errorf("%+v", got)
	}
	bars, _ := s.ButtonBars()
	n := len(bars)
	b := bars[1]
	b.Buttons = b.Buttons[:1]
	s.SaveButtonBar(b)
	if bars, _ = s.ButtonBars(); len(bars) != n || len(bars[1].Buttons) != 1 {
		t.Error("built-in bar was not replaced")
	}
	s.DeleteButtonBar(b.ID)
	if bars, _ = s.ButtonBars(); len(bars[1].Buttons) < 10 {
		t.Error("built-in bar was not restored")
	}
	for _, bar := range bars {
		for _, x := range bar.Buttons {
			if _, err := macro.Parse(x.Value, nil); err != nil {
				t.Errorf("%s/%s: %v", bar.Name, x.Label, err)
			}
		}
	}
	s.SetUIState("layout", json.RawMessage(`{"a":1}`))
	x, y := &model.Session{ID: "x"}, &model.Session{ID: "y"}
	loose := &model.Session{Protocol: "ssh", Host: "10.0.0.1", Username: "admin", LoginSteps: []model.LoginStep{{Send: "secret"}}}
	for _, c := range []*model.Session{x, loose, y, x, {Protocol: "ssh", Host: "10.0.0.1", Port: 22, Username: "admin"}, {Protocol: "ssh", Host: "10.0.0.1", Username: "root", LoginSteps: loose.LoginSteps}, {Protocol: "local"}} {
		if err := s.Touch(c); err != nil {
			t.Fatal(err)
		}
	}
	if v, _ := s.UIState("layout"); string(v) == "" {
		t.Error("state lost")
	}
	r := s.Recent()
	if len(r) != 4 || r[0].Session.Username != "root" || r[1].Session.Username != "admin" || r[2].ID != "x" || r[3].ID != "y" || r[0].Session.LoginSteps != nil {
		t.Fatalf("%+v", r)
	}
	// Saved, it is one of the sessions. Then the other is taken off the list.
	s.Adopt(loose, &model.Session{ID: "z"})
	s.Forget(r[0].Session)
	if r = s.Recent(); len(r) != 3 || r[0].ID != "z" || r[0].Session != nil {
		t.Errorf("%+v", r)
	}
	for i := range 40 {
		s.Touch(&model.Session{Protocol: "ssh", Host: fmt.Sprint("10.0.1.", i)})
	}
	if r = s.Recent(); len(r) != 33 || r[0].Session.Host != "10.0.1.39" || r[32].ID != "y" {
		t.Errorf("%d, first %+v", len(r), r[0])
	}
}

func TestFoundSessions(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	saved, _ := s.SaveSessions(model.Session{Name: "own", Protocol: "ssh", Host: "o", Folder: "Mine"})
	look := func(host string) {
		t.Helper()
		if err := s.SetFound("nb", []model.Session{{ID: "nb-1", Name: "sw1", Protocol: "ssh", Host: host, Folder: "Net/Core", Notes: "rack 4"}, {ID: "nb-2", Name: "sw2", Protocol: "ssh", Host: "10.0.0.2", Folder: "Net/Core"}}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(id string) model.Session {
		t.Helper()
		tree, err := s.Sessions()
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range tree.Sessions {
			if x.ID == id {
				return x
			}
		}
		t.Fatalf("no %s in %+v", id, tree)
		return model.Session{}
	}
	look("10.0.0.1")
	x := get("nb-1")
	if x.Source != "nb" {
		t.Errorf("%+v", x)
	}
	x.Notes, x.SSH.Algorithms, x.Terminal.FontSize = "", "legacy", 15
	if _, err := s.SaveSessions(x); err != nil {
		t.Fatal(err)
	}
	s.EditSessions([]string{"nb-1", "nb-2", saved[0].ID}, func(x *model.Session) { x.Production = true })
	look("10.9.9.9") // the device has moved
	x = get("nb-1")
	if x.Host != "10.9.9.9" || x.Notes != "" || x.SSH.Algorithms != "legacy" || x.Terminal.FontSize != 15 || !x.Production || !get("nb-2").Production || !get(saved[0].ID).Production {
		t.Errorf("%+v", x)
	}
	tree, _ := s.Sessions()
	if len(tree.Sessions) != 3 || len(tree.Folders) != 3 {
		t.Errorf("%+v", tree)
	}
	for _, err := range []error{s.DeleteSessions([]string{"nb-1"}), s.DeleteFolder("Net"), s.RenameFolder("Net/Core", "X")} {
		if err == nil {
			t.Error("a session that was found can be removed")
		}
	}
	// A copy belongs to the user.
	x.ID, x.Name = "", "copy"
	own, err := s.SaveSessions(x)
	if err != nil || own[0].Source != "" {
		t.Errorf("%v %+v", err, own)
	}
	s.SaveConnection(model.Connection{ID: "nb", Kind: "netbox"})
	if err := s.DeleteConnection("nb"); err != nil {
		t.Fatal(err)
	}
	if tree, _ = s.Sessions(); len(tree.Sessions) != 2 {
		t.Errorf("%+v", tree)
	}
}

// Files of the first versions have other names for a few things.
func TestOlderFiles(t *testing.T) {
	s, _ := Open(t.TempDir())
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(s.Dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(fileButtons, `{"items":[{"id":"mine","name":"Mine","buttons":[{"id":"a","label":"Reload","value":"reload\\r","confirm":true},{"id":"b","label":"x","value":"x"}]}]}`)
	write(fileSettings, `{"pasteGuard":"never","connectSec":20}`)
	bars, err := s.ButtonBars()
	if err != nil {
		t.Fatal(err)
	}
	b := bars[len(bars)-1].Buttons
	if b[0].Ask != "always" || b[0].Confirm || b[1].Ask != "" {
		t.Errorf("%+v", b)
	}
	if v, _ := s.Settings(); v.PasteGuard != "production" || v.ConnectSec != model.ConnectSec {
		t.Errorf("%+v", v)
	}
}

// The buttons that come with the program look at things. They run with the
// rights of the login, and restart, switch off, commit or delete nothing.
func TestBarsDoNoHarm(t *testing.T) {
	bad := regexp.MustCompile(`(?i)\b(sudo|doas|pkexec|runas|su -|reboot|reload|shut(down)?|poweroff|halt|init [0-6]|restart|rollback|default|erase|delete|del|format [a-z]|clear|rm|kill|stop|remove|reset|syncall|switchport)\b|(^|\\r)no `)
	for _, bar := range BuiltinBars() {
		for _, b := range bar.Buttons {
			if b.Action == "command" {
				continue
			}
			// These are literal drafts. Enter is deliberately left to the user.
			if b.Action == "insert" && (b.Value == "/clear" || b.Value == "/stop") {
				continue
			}
			text := strings.NewReplacer("commit check", "", "show configuration commit", "", "netdom query fsmo", "", "show reboot-cause", "", "show system commit", "", "no page", "", "no paging", "", "|default}}", "").Replace(b.Value)
			if bad.MatchString(text) || strings.Contains(text, "commit") {
				t.Errorf("%s, %s: %s", bar.Name, b.Label, b.Value)
			}
		}
	}
}

// The built-in buttons follow the rules for those of a hardened profile.
func TestBarsHaveNoPasswords(t *testing.T) {
	for _, bar := range BuiltinBars() {
		for _, b := range bar.Buttons {
			where := macro.WrittenIn(b.Value)
			if b.Action == "send" || b.Action == "" {
				m, err := macro.Parse(b.Value, nil)
				if err != nil {
					t.Errorf("%s, %s: %v", bar.Name, b.Label, err)
					continue
				}
				where = m.Written()
			}
			if where != "" {
				t.Errorf("%s, %s: taken for a password: %s", bar.Name, b.Label, where)
			}
		}
	}
}

// A button is found by its place and its name.
func TestBarsAreConsistent(t *testing.T) {
	labels := map[string][]string{}
	for _, bar := range BuiltinBars() {
		if labels[bar.ID] != nil {
			t.Errorf("two bars are named %s", bar.ID)
		}
		for _, b := range bar.Buttons {
			if slices.Contains(labels[bar.ID], b.Label) {
				t.Errorf("%s has two buttons %s", bar.Name, b.Label)
			}
			labels[bar.ID] = append(labels[bar.ID], b.Label)
			interrupt := b.Target == "single" && b.Value == `\x03`
			if b.Action == "send" && !interrupt && !strings.HasSuffix(b.Value, `\r`) && !strings.HasSuffix(b.Value, "{{end}}") {
				t.Errorf("%s, %s does not press Enter: %s", bar.Name, b.Label, b.Value)
			}
			if b.Action == "send" && strings.HasSuffix(b.Label, "…") != strings.Contains(b.Value, "{{?") {
				t.Errorf("%s, %s: only names of buttons that ask end with …", bar.Name, b.Label)
			}
		}
	}
	for _, id := range []string{"linux-debian", "linux-redhat"} {
		if n := len(labels["linux"]); !slices.Equal(labels["linux"], labels[id][:n]) {
			t.Errorf("the buttons of %s are in another order", id)
		}
	}
}

func TestSettingsConflict(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	before, err := s.Settings()
	if err != nil {
		t.Fatal(err)
	}
	after := before
	after.KeepLogDays++
	if err = s.ChangeSettings(before, after); err != nil {
		t.Fatal(err)
	}
	if err = s.ChangeSettings(before, before); err == nil {
		t.Fatal("lost newer edit")
	}
	if got, err := s.Settings(); err != nil || got.KeepLogDays != after.KeepLogDays {
		t.Fatal(got, err)
	}
	path := filepath.Join(s.Dir, fileSettings)
	if err = os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if s.ChangeSettings(after, before) == nil {
		t.Fatal("accepted damaged settings")
	}
	if b, _ := os.ReadFile(path); string(b) != "broken" {
		t.Fatal(string(b))
	}
}

func TestDeleteConnectionRollback(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	if err := s.SaveConnection(model.Connection{ID: "device"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Dir, fileFound), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConnection("device"); err == nil {
		t.Fatal("discarded inventory error")
	}
	if a, err := s.Automation(); err != nil || len(a.Connections) != 1 || a.Connections[0].ID != "device" {
		t.Fatal(a, err)
	}
}

func TestBulkInventory(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	const count = 3000
	sessions := make([]model.Session, count)
	ids := make([]string, count)
	for i := range sessions {
		id := fmt.Sprint(i)
		ids[i] = id
		sessions[i] = model.Session{ID: id, Folder: "core/" + id, Host: "old"}
	}
	if err := s.SetFound("net", sessions); err != nil {
		t.Fatal(err)
	}
	if err := s.EditSessions(ids, func(v *model.Session) { v.Username = "ops" }); err != nil {
		t.Fatal(err)
	}
	for i := range sessions {
		sessions[i].Host = "new"
	}
	if err := s.SetFound("net", sessions); err != nil {
		t.Fatal(err)
	}
	got, err := s.Sessions()
	if err != nil || len(got.Sessions) != count || len(got.Folders) != count+1 {
		t.Fatal(err, len(got.Sessions), len(got.Folders))
	}
	for _, x := range got.Sessions {
		if x.Host != "new" || x.Username != "ops" || x.Folder != "core/"+x.ID {
			t.Fatal(x)
		}
	}
}
