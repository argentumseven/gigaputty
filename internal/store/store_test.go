package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
	s.Touch("x")
	s.Touch("y")
	s.Touch("x")
	if v, _ := s.UIState("layout"); string(v) == "" {
		t.Error("state lost")
	}
	var recent []struct{ ID string }
	v, _ := s.UIState("recent")
	if json.Unmarshal(v, &recent); len(recent) != 2 || recent[0].ID != "x" {
		t.Errorf("%s", v)
	}
}
