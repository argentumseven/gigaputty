package keywords

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"unicode/utf16"

	"github.com/argentumseven/gigaputty/internal/rx"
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
	if len(sets) != 25 || len(problems) != 0 {
		t.Fatalf("%d sets, problems %v", len(sets), problems)
	}
	for _, s := range sets {
		if s.Name == s.ID || s.Category == "" || len(s.Samples) == 0 {
			t.Errorf("%s: incomplete metadata", s.ID)
		}
		for _, inc := range s.Include {
			if _, err := l.get(inc.ID); err != nil {
				t.Errorf("%s includes unknown set %s", s.ID, inc.ID)
			}
		}
		for _, r := range s.Rules {
			// The editor takes patterns apart and puts them together again.
			if p, err := rx.Parse(r.Pattern); err != nil || p.String() != r.Pattern {
				t.Errorf("%s/%s: %s became %s, %v", s.ID, r.ID, r.Pattern, p, err)
			}
			if r.Color == "" || !l.validColor(r.Color) {
				t.Errorf("%s/%s: bad color %q", s.ID, r.ID, r.Color)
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

func TestImportExportAndChanges(t *testing.T) {
	l := newLib(t)
	path := filepath.Join(t.TempDir(), "My Words.ini")
	if err := l.Export("cisco-ios", path, "list"); err != nil {
		t.Fatal(err)
	}
	id, err := l.Import(path)
	if err != nil || id != "my-words" {
		t.Fatalf("%q, %v", id, err)
	}
	if got, want := len(l.Resolve([]Ref{{id, 5}})), len(l.Resolve([]Ref{{"cisco-ios", 5}})); got != want {
		t.Errorf("%d rules after a round trip, want %d", got, want)
	}

	find := func(rules []Rule, id string) *Rule {
		for i := range rules {
			if rules[i].ID == id {
				return &rules[i]
			}
		}
		return nil
	}
	edit := func(rule string, f func(*Rule)) {
		sets, _ := l.List()
		for _, s := range sets {
			if s.ID == "cisco-ios" {
				r := *find(s.Rules, rule)
				f(&r)
				if _, err := l.SaveRule(s.ID, r); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	red := "#ff0000"
	edit("up", func(r *Rule) { r.Color, r.Level, r.Pattern = red, 5, `\bUP!` })
	edit("down", func(r *Rule) { r.Disabled = true })
	mine, err := l.SaveRule("cisco-ios", Rule{Name: "Our sites", Pattern: `SITE-\d+`, Color: "vlan"})
	if err != nil || mine != "our-sites" {
		t.Fatalf("%q, %v", mine, err)
	}
	if _, err := l.SaveRule("cisco-ios", Rule{Name: "x", Pattern: `(`}); err == nil {
		t.Error("accepted a broken pattern")
	}
	if r := l.Resolve([]Ref{{"cisco-ios", 5}})[0]; r.ID != mine || !r.Own || r.Level != 1 {
		t.Errorf("the added rule is not first: %+v", r)
	}
	// Changes also reach sets that include the changed one.
	rules := l.Resolve([]Ref{{"arista-eos", 5}})
	if r := find(rules, "up"); r == nil || r.Color != red || r.Level != 5 || r.Pattern != `\bUP!` || !r.Overridden {
		t.Errorf("change not applied: %+v", r)
	}
	if find(rules, "down") != nil {
		t.Error("disabled rule still active")
	}
	shown := func(level int) (n int) {
		for _, r := range l.Resolve([]Ref{{"cisco-ios", level}}) {
			if !r.Silent {
				n++
			}
		}
		return n
	}
	for level := 2; level <= MaxLevel; level++ {
		if shown(level) <= shown(level-1) {
			t.Errorf("step %d shows no more than step %d", level, level-1)
		}
	}
	both := l.Resolve([]Ref{{"cisco-ios", 5}, {"linux-admin", 2}})
	if both[0].Set != "cisco-ios" || both[len(both)-1].Set != "linux-admin" {
		t.Error("sets are not stacked in order")
	}
	dup, err := l.Duplicate("cisco-ios", "Mine")
	if err != nil {
		t.Fatal(err)
	}
	if r := find(l.Resolve([]Ref{{dup, 5}}), "up"); r == nil || r.Color != red {
		t.Error("duplicate lost the change")
	}
	// Rules of an own set are edited in its file.
	n := len(l.Resolve([]Ref{{dup, 5}}))
	if id, err := l.SaveRule(dup, Rule{Name: "up", Pattern: "x"}); err != nil || id != "up-2" {
		t.Errorf("%q, %v", id, err)
	}
	if err := l.DeleteRule(dup, "up"); err != nil {
		t.Error(err)
	}
	if rules := l.Resolve([]Ref{{dup, 5}}); len(rules) != n || rules[0].ID != "up-2" || find(rules, "up") != nil && find(rules, "up").Set == dup {
		t.Errorf("own set was not changed: %d rules of %d, %+v, %+v", len(rules), n, rules[0], find(rules, "up"))
	}
	if err := l.DeleteRule("cisco-ios", mine); err != nil || find(l.Resolve([]Ref{{"cisco-ios", 5}}), mine) != nil {
		t.Error("added rule is still there", err)
	}
	if err := l.ResetSet("cisco-ios"); err != nil {
		t.Fatal(err)
	}
	if r := find(l.Resolve([]Ref{{"cisco-ios", 5}}), "up"); r.Color != "good" {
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
	if err := l.SetPalette("critical", "#00ff00", ""); err != nil {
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
		{"SSH-2.0-OpenSSH_7.5", "Cisco Nexus Operating System (NX-OS) Software", "cisco-ios"},
		{"SSH-2.0-OpenSSH_7.5", "--- JUNOS 21.4R3 Kernel 64-bit", "juniper-junos"},
		{"SSH-2.0-Cisco-1.25", "Type help or '?' for a list of available commands.", "cisco-asa"},
		{"", "Microsoft Windows [Version 10.0.22631]", "windows-admin"},
		{"SSH-2.0-weird", "hello", ""},
		{"", "[admin@core] > ", "mikrotik-routeros"},
		{"", "[admin@core 2] /interface ethernet> print", "mikrotik-routeros"},
		{"", "[root@web nginx]# cat a > b", ""}, // Red Hat in a folder
		{"", "[ops@web work dir]$ ls", ""},
	} {
		if got := l.Detect(tc.version, tc.output); got != tc.want {
			t.Errorf("Detect(%q, %q) = %q, want %q", tc.version, tc.output, got, tc.want)
		}
	}
}

// A collection scales files that have no levels of their own, and the text a
// hidden rule claims must not be colored by a later one.
func TestCollection(t *testing.T) {
	l := newLib(t)
	os.MkdirAll(l.Dir(), 0o700)
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(l.Dir(), name+".ini"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("alarms", "[rule: alarm]\npattern = ALARM\ncolor = bad\n")
	write("sites", "[rule: site]\npattern = AP-\\w+\ncolor = user\n\n[rule: rack]\npattern = RACK\\d+\ncolor = user\nlevel = 5\n")
	write("campus", "[set]\nname = Campus\ninclude = alarms, sites:3, cisco-ios\n")
	state := func(level int) map[string]bool {
		m := map[string]bool{}
		for _, r := range l.Resolve([]Ref{{"campus", level}, {"linux-admin", 5}}) {
			m[r.ID] = !r.Silent
			if want := 0; r.Set == "linux-admin" {
				want = 1
				if r.Layer != want {
					t.Fatalf("layer %d", r.Layer)
				}
			}
		}
		return m
	}
	for level, want := range map[int][3]bool{1: {true, false, false}, 3: {true, true, false}, 5: {true, true, true}} {
		if m := state(level); [3]bool{m["alarm"], m["site"], m["rack"]} != want {
			t.Errorf("step %d: %v %v %v", level, m["alarm"], m["site"], m["rack"])
		}
	}
	s, _ := l.get("campus")
	if again, err := Parse("campus", Format(s)); err != nil || !reflect.DeepEqual(again.Include, s.Include) {
		t.Errorf("includes after a round trip: %v %v", again, err)
	}
}
