package desktop

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/argentumseven/gigaputty/internal/automation"
)

// Every color that the editor lists has a value in every theme, or it would
// start from black.
func TestThemesHaveEveryColor(t *testing.T) {
	p := sit(t)
	for id := range themes {
		plain := p.plainColors(id)
		for _, list := range [][]themeColor{windowColors, terminalColors, markerColors} {
			for _, c := range list {
				for mode, v := range plain[c.id] {
					if v == "" || hexOf(hex(v, ink{})) != v {
						t.Errorf("%s: %s has %q in mode %d", id, c.id, v, mode)
					}
				}
			}
		}
	}
}

// A theme comes back from its file as it was, and rubbish in a file is left out.
func TestThemeFile(t *testing.T) {
	p := sit(t)
	e := p.colors()
	p.look()
	glow := false
	e.t.Colors["bar"], e.t.Colors["term"] = [2]string{"#112233", "#ddeeff"}, [2]string{"#000010", "#fffff0"}
	e.t.Shape["r"], e.t.Backdrop, e.t.Glow = 3, "grid", &glow
	e.rules["critical"] = [2]string{"#ff0001", "#aa0001"}
	e.t.Name = "Night / shift"
	if err := e.save(); err != nil {
		t.Fatal(err)
	}
	kept := clone(e.t)
	kept.Name = "Night / shift"
	path := filepath.Join(t.TempDir(), "night.json")
	save := func() {
		t.Helper()
		p.click("Export…")
		p.fill("File name", path)
		p.click("Save")
		p.wait("the file", func() bool { _, err := os.Stat(path); return err == nil && p.top().title == "Themes and colors" })
	}
	save()
	p.click("Delete…")
	p.click("Delete")
	if len(p.custom) != 0 || p.UI.look != "faceplate" {
		t.Fatalf("after deleting: %v, %s", p.custom, p.UI.look)
	}
	p.click("Import…")
	p.fill("File name", path)
	p.click("Open")
	p.wait("the theme", func() bool { return e.dirty })
	kept.ID = e.t.ID
	if !reflect.DeepEqual(e.t, kept) || e.rules["critical"] != [2]string{"#ff0001", "#aa0001"} {
		t.Errorf("came back as %+v %v, was %+v", e.t, e.rules, kept)
	}
	if err := os.WriteFile(path, []byte(`{"format":"gigaputty-theme","name":"","from":"nowhere","colors":{"bar":["red;","#fff"],"nothing":["#111111","#222222"]},"shape":{"r":9999,"x":1},"backdrop":"<script>"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	found, err := p.a.Themes(path)
	if err != nil || len(found) != 1 {
		t.Fatal(found, err)
	}
	bad := p.fromFile(found[0], "faceplate")
	if len(bad.Colors) != 0 || bad.Shape["r"] != 16 || len(bad.Shape) != 1 || bad.Backdrop != "" || bad.From != "faceplate" || bad.Name == "" {
		t.Errorf("rubbish became %+v", bad)
	}
}

// What a filter says is what it does, and it survives being taken apart.
func TestFilters(t *testing.T) {
	text := "role=core-switch, site!=lab, name~core|dist, tag!~old"
	list := readFilter(text)
	if got := writeFilter(list); len(list) != 4 || got != text {
		t.Errorf("%q", got)
	}
	if got := sayFilter(text, true); got != "Role is core-switch, site is not lab, name contains core or dist, tag does not contain old" {
		t.Errorf("%q", got)
	}
	if got := sayFilter("", false); got != "Everything that is left" {
		t.Errorf("%q", got)
	}
	if got := writeFilter([]automation.Condition{{Key: "role", Op: "="}, {Key: "a", Op: "=", Value: "x, y"}}); got != "a=x  y" {
		t.Errorf("%q", got)
	}
}
