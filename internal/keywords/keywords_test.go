package keywords

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf16"
)

func newLib(t *testing.T) *Library {
	l, err := NewLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestBuiltinSets(t *testing.T) {
	l := newLib(t)
	sets, problems := l.List()
	if len(sets) != 14 || len(problems) != 0 {
		t.Fatalf("%d sets, problems %v", len(sets), problems)
	}
	for _, s := range sets {
		if s.Name == s.ID || s.Category == "" || len(s.Samples) == 0 {
			t.Errorf("%s: incomplete metadata", s.ID)
		}
		for _, inc := range s.Include {
			if _, err := l.get(inc); err != nil {
				t.Errorf("%s includes unknown set %s", s.ID, inc)
			}
		}
		for _, r := range s.Rules {
			if r.Color == "" || !l.validColor(r.Color) {
				t.Errorf("%s/%s: bad colour %q", s.ID, r.ID, r.Color)
			}
		}
		again, err := Parse(s.ID, Format(&s))
		if err != nil {
			t.Fatalf("%s: %v", s.ID, err)
		}
		again.Builtin = true
		if !reflect.DeepEqual(*again, s) {
			t.Errorf("%s does not survive a round trip", s.ID)
		}
	}
}

func TestListFormat(t *testing.T) {
	text := "D:\"Match Case\"=00000000\r\nD:\"Regex Line Mode\"=00000001\r\nZ:\"Keyword List V2\"=00000004\r\n" +
		" \"--bad things\",007474fc,00000000\r\n \"\\b(down)\\b\",007474fc,00000001\r\n \"say \"hi\"\",0095eeb7,00000000\r\n"
	u := utf16.Encode([]rune(text))
	utf16le := []byte{0xff, 0xfe}
	for _, c := range u {
		utf16le = append(utf16le, byte(c), byte(c>>8))
	}
	for name, data := range map[string][]byte{"utf8": []byte(text), "bom": append([]byte{0xef, 0xbb, 0xbf}, text...), "utf16": utf16le} {
		s, err := Parse("x", data)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := []Rule{
			{ID: "bad-things", Name: "bad things", Pattern: `\b(down)\b`, Color: "#fc7474"},
			{ID: "bad-things-2", Name: "bad things 2", Pattern: `say "hi"`, Literal: true, Color: "#b7ee95"},
		}
		if s.WordMode || !reflect.DeepEqual(s.Rules, want) {
			t.Errorf("%s: %+v", name, s)
		}
	}
	s, _ := Parse("x", []byte("Z:\"Keyword List\"=00000001\n \"up\",0000ff00\n"))
	if !s.WordMode || s.Rules[0].Color != "#00ff00" || !s.Rules[0].Literal {
		t.Errorf("old format: %+v", s)
	}
}

func TestImportExportAndOverrides(t *testing.T) {
	l := newLib(t)
	path := filepath.Join(t.TempDir(), "My Words.ini")
	if err := l.Export("cisco-ios", path, "list"); err != nil {
		t.Fatal(err)
	}
	id, err := l.Import(path)
	if err != nil || id != "my-words" {
		t.Fatalf("%q, %v", id, err)
	}
	if got, want := len(l.Resolve([]string{id})), len(l.Resolve([]string{"cisco-ios"})); got != want {
		t.Errorf("%d rules after a round trip, want %d", got, want)
	}

	red, off := "#ff0000", true
	if err := l.Override("cisco-ios", "up", Override{Color: &red}); err != nil {
		t.Fatal(err)
	}
	if err := l.Override("cisco-ios", "down", Override{Disabled: &off}); err != nil {
		t.Fatal(err)
	}
	find := func(rules []Rule, id string) *Rule {
		for i := range rules {
			if rules[i].ID == id {
				return &rules[i]
			}
		}
		return nil
	}
	// Overrides also reach sets that include the changed one.
	rules := l.Resolve([]string{"cisco-nxos"})
	if r := find(rules, "up"); r == nil || r.Color != red {
		t.Errorf("override not applied: %+v", r)
	}
	if find(rules, "down") != nil {
		t.Error("disabled rule still active")
	}
	dup, err := l.Duplicate("cisco-ios", "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if r := find(l.Resolve([]string{dup}), "up"); r == nil || r.Color != red {
		t.Error("duplicate lost the override")
	}
	if err := l.ResetSet("cisco-ios"); err != nil {
		t.Fatal(err)
	}
	if r := find(l.Resolve([]string{"cisco-ios"}), "up"); r.Color != "good" {
		t.Error("reset did not restore the default")
	}
	if err := l.Delete("cisco-ios"); err == nil {
		t.Error("deleted a built-in set")
	}
	for _, bad := range []string{"../x", "a/b", ""} {
		if l.Delete(bad) == nil {
			t.Errorf("accepted set name %q", bad)
		}
	}
	if err := l.SetPalette("good", "#00ff00", ""); err != nil {
		t.Fatal(err)
	}
	if p := l.Palette(); !p[0].Changed || p[0].Dark != "#00ff00" || p[0].Light != defaultPalette[0].Light {
		t.Errorf("palette: %+v", p[0])
	}
	os.WriteFile(filepath.Join(l.Dir(), "broken.ini"), []byte("nonsense"), 0o600)
	if _, problems := l.List(); len(problems) != 1 {
		t.Errorf("problems: %v", problems)
	}
}

func TestDetect(t *testing.T) {
	l := newLib(t)
	for _, tc := range []struct{ version, output, want string }{
		{"SSH-2.0-Cisco-1.25", "", "cisco-ios"},
		{"SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13", "", "linux-admin"},
		{"SSH-2.0-OpenSSH_for_Windows_9.5", "", "windows-admin"},
		{"SSH-2.0-OpenSSH_7.5", "Cisco Nexus Operating System (NX-OS) Software", "cisco-nxos"},
		{"SSH-2.0-OpenSSH_7.5", "--- JUNOS 21.4R3 Kernel 64-bit", "juniper-junos"},
		{"SSH-2.0-Cisco-1.25", "Type help or '?' for a list of available commands.", "cisco-asa"},
		{"", "Microsoft Windows [Version 10.0.22631]", "windows-admin"},
		{"SSH-2.0-weird", "hello", ""},
	} {
		if got := l.Detect(tc.version, tc.output); got != tc.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", tc.version, tc.output, got, tc.want)
		}
	}
}
