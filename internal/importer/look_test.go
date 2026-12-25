package importer

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLooks(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	glow := false
	own := Look{Name: "Mine", From: "copper", Backdrop: "grid", Glow: &glow, Shape: map[string]int{"r": 3}, Colors: map[string][]string{"bg": {"#010203", "#fdfcfb"}}, Rules: map[string][]string{"bad": {"#ff0000", "#aa0000"}}}
	p := filepath.Join(dir, "own.json")
	if err := WriteLook(p, own); err != nil {
		t.Fatal(err)
	}
	own.Format = lookFormat
	if got, err := Looks(p); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], own) {
		t.Errorf("own: %+v %v", got, err)
	}

	for file, want := range map[string]struct {
		name   string
		colors map[string][]string
	}{
		write("old.json", `{"format":"gigaputty-theme","name":"old","colours":{"bg":["#000000","#ffffff"]}}`):                                                                      {"old", map[string][]string{"bg": {"#000000", "#ffffff"}}},
		write("bad.json", `{"format":"gigaputty-theme","from":"x;y","shape":{"r":900},"colors":{"bg":["red;}","#000000"],"x y":["#000000"],"ink":["#ABC","#00000080"],"acc":[]}}`): {"bad", map[string][]string{"ink": {"#aabbcc", "#000000"}}},
		write("scheme.json", `{"name":"Harbor","background":"#0C0C0C","brightPurple":"#B4009E","cursorColor":"#FFF","other":"#111111"}`):                                           {"Harbor", map[string][]string{"term": {"#0c0c0c"}, "a13": {"#b4009e"}, "cur": {"#ffffff"}}},
		write("settings.json", "// my \"settings\"\n{ /* a */ \"schemes\": [ {\"name\": \"A // b\", \"red\": \"#c50f1f\", }, ], \"profiles\": {} }"):                               {"A // b", map[string][]string{"a1": {"#c50f1f"}}},
		write("Dusk.itermcolors", `<?xml version="1.0"?><!DOCTYPE plist PUBLIC "x" "y"><plist version="1.0"><dict>
<key>Ansi 9 Color</key><dict><key>Alpha Component</key><real>1</real><key>Blue Component</key><real>0.2</real><key>Color Space</key><string>sRGB</string><key>Green Component</key><real>0.4</real><key>Red Component</key><real>1</real></dict>
<key>Background Color</key><dict><key>Blue Component</key><integer>1</integer><key>Green Component</key><real>0</real><key>Red Component</key><real>0</real></dict>
<key>Link Color</key><dict><key>Red Component</key><real>1</real></dict></dict></plist>`): {"Dusk", map[string][]string{"a9": {"#ff6633"}, "term": {"#0000ff"}}},
		write("kitty.conf", "# a comment\nbackground #101010\ncolor12   #5555FF\ncolor200 #ffffff\nfont_size 12\n"):   {"kitty", map[string][]string{"term": {"#101010"}, "a12": {"#5555ff"}}},
		write("x.Xresources", "! c\n*.color3: #aa5500\nXTerm*foreground:#eee\n*cursorColor: #00ff00\n*font: fixed\n"): {"x", map[string][]string{"a3": {"#aa5500"}, "tink": {"#eeeeee"}, "cur": {"#00ff00"}}},
	} {
		got, err := Looks(file)
		if err != nil || len(got) != 1 {
			t.Errorf("%s: %+v %v", filepath.Base(file), got, err)
			continue
		}
		if got[0].Name != want.name || !reflect.DeepEqual(got[0].Colors, want.colors) || got[0].From != "" || got[0].Shape["r"] > 40 {
			t.Errorf("%s: %+v", filepath.Base(file), got[0])
		}
	}
	for _, text := range []string{"", "hello", "{", "<plist><dict>", `{"a":1}`} {
		if got, err := Looks(write("nothing", text)); err == nil {
			t.Errorf("%q: %+v", text, got)
		}
	}
}
