package macro_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/store"
)

func same(s string) string { return s }

func TestTokensOfBuiltins(t *testing.T) {
	var list []string
	for _, b := range store.BuiltinBars() {
		for _, x := range b.Buttons {
			list = append(list, x.Value)
		}
	}
	for _, s := range macro.Help() {
		for _, e := range s.Entries {
			list = append(list, e.Example)
		}
	}
	if len(list) < 100 {
		t.Fatal("only", len(list), "macros")
	}
	for _, m := range list {
		tokens := macro.Tokens(m)
		if got := macro.Join(tokens); got != m {
			t.Errorf("%q became %q", m, got)
		}
		for _, x := range tokens {
			if x.Label(same) == "" {
				t.Errorf("%q in %q has no label", x.Src, m)
			}
			switch x.Kind {
			case "wait":
				w := macro.ReadWait(x.Src)
				if got := macro.ReadWait(w.String()); got != w {
					t.Errorf("%q: %+v became %+v", x.Src, w, got)
				}
				if _, err := rx.Parse(w.Pattern); err != nil {
					t.Errorf("%q: %v", x.Src, err)
				}
			case "ask":
				a := macro.ReadAsk(x.Src)
				if got := macro.ReadAsk(a.String()); !reflect.DeepEqual(got, a) {
					t.Errorf("%q: %+v became %+v", x.Src, a, got)
				}
			case "if":
				if got := macro.ReadIf(macro.ReadIf(x.Src).String()); got != macro.ReadIf(x.Src) {
					t.Errorf("%q became %+v", x.Src, got)
				}
			case "for":
				if got := macro.ReadFor(x.Src).String(); got != x.Src {
					t.Errorf("%q became %q", x.Src, got)
				}
			}
		}
	}
}

func TestTokens(t *testing.T) {
	words := func(s string) string {
		var b strings.Builder
		for _, x := range macro.Tokens(s) {
			if x.Kind == "text" {
				b.WriteString(x.Src)
			} else {
				b.WriteString("[" + x.Label(same) + "]")
			}
		}
		return b.String()
	}
	for in, want := range map[string]string{
		`show run\r{{wait 5 or continue:a{2}}}\x03\p{{sleep:250}}\.x{{docker}}`: `show run[Enter][Wait 5 s for a{2}][Ctrl+C][Pause 1 s][Pause 250 ms]\.x{{docker}}`,
		`{{if $port:.}}{{$port}}{{else}}{{end}}{{for p:{{?Ports|1-4}}}}`:        `[If port was found][port][Else][End][For each p in Ports]`,
		`\ü{{open`: `\ü{{open`,
	} {
		if got := words(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
	if got, want := macro.ReadAsk(`{{?!VLAN /\d+\/x/|10}}`), (macro.AskTag{Label: "VLAN", Pattern: `\d+/x`, Secret: true, Default: "10"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := (macro.AskTag{Label: "Mode", Choices: []string{"a", "b"}}).String(); got != "{{?Mode|a|b}}" {
		t.Error(got)
	}
}

func FuzzTokens(f *testing.F) {
	f.Add(`a\r{{wait:x}}{{?!q /a/|b}}{{for x:{{?y}}}}\`)
	f.Fuzz(func(t *testing.T, s string) {
		list := macro.Tokens(s)
		if macro.Join(list) != s {
			t.Fatal("changed")
		}
		for _, x := range list {
			x.Label(same)
			switch x.Kind {
			case "ask":
				macro.ReadAsk(x.Src)
			case "pause":
				macro.ReadPause(x.Src)
			}
		}
	})
}
