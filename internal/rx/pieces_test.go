package rx

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func labels(t *testing.T, s string) [][]string {
	t.Helper()
	p, err := Parse(s)
	if err != nil {
		t.Fatal(s, err)
	}
	var out [][]string
	for _, a := range p {
		l := []string{}
		for _, x := range a {
			label, _ := x.Words()
			l = append(l, label)
		}
		out = append(out, l)
	}
	return out
}

func TestReadyMadePiecesMatchWhatTheySay(t *testing.T) {
	var all []struct {
		ID, Src string
		Yes, No []string
	}
	if err := json.Unmarshal(knownFile, &all); err != nil {
		t.Fatal(err)
	}
	for _, k := range all {
		p, err := Parse(k.Src)
		if err != nil || len(p) != 1 || len(p[0]) != 1 || p[0][0].Kind != "known" {
			t.Errorf("%s: %v %v", k.ID, p, err)
		}
		re, err := Compile("^(?:"+k.Src+")$", true)
		if err != nil {
			t.Fatal(k.ID, err)
		}
		for _, y := range k.Yes {
			if !re.Match(y) {
				t.Errorf("%s does not match %q", k.ID, y)
			}
		}
		for _, n := range k.No {
			if re.Match(n) {
				t.Errorf("%s matches %q", k.ID, n)
			}
		}
	}
}

func TestPiecesInWords(t *testing.T) {
	for s, want := range map[string][][]string{
		`^Gi\S+ is (?<state>up|down)$`: {{"Line start", "Gi", "Non-blank text", "␣is␣", "state", "Line end"}},
		`a|b.*?`:                       {{"a"}, {"b", "Anything"}},
		`ab+`:                          {{"a", "b"}},
		`x{2}{`:                        {{"x", "{"}},
		`[^:]+:\s*\d{3}`:               {{"Anything except :", ":", "Blanks", "Digit"}},
	} {
		if got := labels(t, s); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %q, want %q", s, got, want)
		}
	}
}

func TestPatternMistakes(t *testing.T) {
	for s, at := range map[string]int{"(a": 2, "a)": 1, "[a": 0, "+a": 0, `a\`: 1, "(?a": 0} {
		_, err := Parse(s)
		if e, ok := err.(*PatternError); !ok || e.At != at {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestChangeOnePiece(t *testing.T) {
	first := func(s string) []Piece { p, _ := Parse(s); return p[0] }
	is := func(got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
	l := first(`up\s+`)
	is(l[0].WithRepeat(Repeat{1, 1, false}).String(), "up")
	is(l[0].WithRepeat(Repeat{0, 1, false}).String(), "(?:up)?")
	is(l[1].WithRepeat(Repeat{2, 5, true}).String(), `\s{2,5}?`)
	named := l[1].WithName("gap")
	is(Row(named).String(), `(?<gap>\s+)`)
	is(Row(named[0].WithName("x")).String(), `(?<x>\s+)`)
	is(Row(named[0].WithName("")).String(), `\s+`)
	is(Row(first(`(?:a|b)?`)[0].WithName("x")).String(), `(?<x>a|b)?`)
	if name, inner, ok := named[0].Unwrap(); name != "gap" || !ok || named[0].Rewrap(inner.WithRepeat(Repeat{1, 1, false})).String() != `(?<gap>\s)` {
		t.Error(name, inner, ok)
	}
}

func TestLearnFromExample(t *testing.T) {
	like := func(s string) string {
		var l []string
		for _, p := range FromExample(s) {
			label, _ := p.Words()
			l = append(l, label)
		}
		return strings.Join(l, ",")
	}
	for s, want := range map[string]string{
		"10  0050.56a1.7c2e  DYNAMIC  Gi1/0/14": "Number,Blanks,MAC,Blanks,DYNAMIC,Blanks,Interface",
		"10.40.0.0/16 via 172.16.0.1":           "IP prefix,Blanks,via,Blanks,IPv4",
		"/dev/sda2 98% (full)":                  "Path,Blanks,Percentage,Blanks,(full)",
	} {
		if got := like(s); got != want {
			t.Errorf("%s: %s", s, got)
		}
	}
	for _, s := range []string{"Success rate is 80 percent (4/5)", "%LINK-3-UPDOWN: Interface Gi1/0/14, changed state to down", "O E2 10.0.0.0/8 [110/20]", "größe 日本 5"} {
		re, err := Compile("^"+Row(FromExample(s)).String()+"$", true)
		if err != nil || !re.Match(s) {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestLocate(t *testing.T) {
	p, _ := Parse(`(?<port>Gi\S+)\s+(up|down)`)
	line := "x Gi1/0/1  up  Gi2 down"
	hits, matches, ok := p.Locate(line, false)
	var got []string
	for _, h := range hits {
		got = append(got, line[h.Start:h.End])
	}
	if !ok || len(matches) != 2 || strings.Join(got, "|") != "Gi1/0/1|  |up|Gi2| |down" {
		t.Error(got, matches, ok)
	}
	p, _ = Parse("(?i)B")
	if _, m, _ := p.Locate("ab", true); !reflect.DeepEqual(m, [][2]int{{1, 2}}) {
		t.Error(m)
	}
	// Look-around runs on the other engine and tells the same places.
	p, _ = Parse(`(?<=is )(up|down)\b`)
	if h, m, ok := p.Locate("é is up", false); !ok || len(m) != 1 || len(h) != 1 || "é is up"[h[0].Start:h[0].End] != "up" {
		t.Error(h, m, ok)
	}
}

func FuzzPieces(f *testing.F) {
	for _, s := range []string{`a|b`, `^(?<x>[^\]]+)*?$`, `\x41{2,}`, `(?:é|\.)+`, `{`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if p, err := Parse(s); err == nil && p.String() != s {
			t.Errorf("%q became %q", s, p)
		}
	})
}
