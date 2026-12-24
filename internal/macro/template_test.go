package macro

import (
	"context"
	"strings"
	"testing"
)

type values struct{ Env }

func (values) Var(_ context.Context, name string) (string, error) {
	return map[string]string{"session": "core-sw-01", "host": `a"b`}[name], nil
}

func TestTemplate(t *testing.T) {
	m, err := ParseTemplate(`{"a": {"host": "{{session}}", "n": {{?Minutes /\d{1,3}/|60}}}, "path": "C:\new", "x": "{{host}}"{{if ?Note:.}}, "note": "{{?Note}}"{{end}}, "ports": "{{for p:1-3}}{{$p}} {{end}}"}`)
	if err != nil || len(m.Questions) != 2 || m.Questions[0].Pattern != `\d{1,3}` {
		t.Fatalf("%v %+v", err, m.Questions)
	}
	quote := func(s string) string { return strings.ReplaceAll(s, `"`, `\"`) }
	s, err := m.Render(t.Context(), values{}, map[string]string{"Minutes": "15"}, quote)
	if want := `{"a": {"host": "core-sw-01", "n": 15}, "path": "C:\new", "x": "a\"b", "ports": "1 2 3 "}`; err != nil || s != want {
		t.Errorf("%v\n%s\n%s", err, s, want)
	}
	if s, _ = m.Render(t.Context(), values{}, map[string]string{"Minutes": "15", "Note": `say "x"`}, quote); !strings.Contains(s, `"note": "say \"x\""`) {
		t.Error(s)
	}
	if _, err := m.Render(t.Context(), values{}, map[string]string{"Minutes": "x"}, quote); err == nil {
		t.Error("a wrong answer is accepted")
	}
	// Two closing braces of JSON follow the tag.
	if m, err = ParseTemplate(`{"a":{"b":{{?B}}}}`); err != nil || m.Questions[0].Label != "B" {
		t.Errorf("%v %+v", err, m.Questions)
	}
	for _, s := range []string{"{{wait:x}}", "{{sleep:5}}", "{{if:x}}a{{end}}", "{{for p:1}}{{break}}{{end}}", "{{$1}}", "{{if ?a:x}}"} {
		if _, err := ParseTemplate(s); err == nil {
			t.Errorf("%q is accepted", s)
		}
	}
}
