package macro

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/rx"
)

type env struct {
	log    []string
	out    []string // what the device prints after each Send
	screen string
	answer map[string]string
}

func (e *env) Send(_ context.Context, s string, _ bool) error {
	e.log = append(e.log, "send "+s)
	if len(e.out) > 0 {
		e.screen, e.out = e.out[0], e.out[1:]
	}
	return nil
}
func (e *env) Secret(_ context.Context, l Line) error {
	kind := "shown "
	if l.Alone() {
		kind = "secret "
	}
	for _, p := range l {
		if p.Ask {
			kind += "(" + p.Text + ")" // that is what goes out
		}
	}
	e.log = append(e.log, kind+l.String())
	return nil
}
func (e *env) Output() string              { return e.screen }
func (e *env) Break(context.Context) error { e.log = append(e.log, "break"); return nil }
func (e *env) Wait(_ context.Context, re *rx.Regexp, d time.Duration) ([]string, error) {
	if re.Match("never") {
		return nil, ErrTimeout
	}
	if d != WaitTimeout {
		e.log = append(e.log, "wait "+d.String())
	} else {
		e.log = append(e.log, "wait")
	}
	g, _ := re.Find(e.screen)
	return g, nil
}
func (e *env) Var(_ context.Context, n string) (string, error) { return "<" + n + ">", nil }
func (e *env) Ask(_ context.Context, q []Question) (map[string]string, error) {
	a := map[string]string{}
	for _, x := range q {
		a[x.Label] = x.Default
		if v, ok := e.answer[x.Label]; ok {
			a[x.Label] = v
		}
	}
	return a, nil
}

func run(t *testing.T, text string) []string {
	m, err := Parse(text, func(n string) (string, bool) {
		if n == "loop" {
			return "{{snippet:loop}}", true
		}
		return `[body\r]`, n == "s"
	})
	if err != nil {
		return []string{"error " + err.Error()}
	}
	e := &env{}
	if err := m.Run(context.Background(), e); err != nil {
		e.log = append(e.log, "error "+err.Error())
	}
	return e.log
}

func TestMacro(t *testing.T) {
	for text, want := range map[string][]string{
		`show ver\r`:                           {"send show ver\r"},
		`a\tb\n\e[A\\x\x03\003\q\.`:            {"send a\tb\n\x1b[A\\x\x03\x03\\q\\."},
		`enable\r{{wait:word:}}{{?!E}}\r`:      {"send enable\r", "wait", "secret ()‹E›\r"},
		`{{wait:a{2}}}x`:                       {"wait", "send x"},
		`{{?If|Gi1|Gi2}} {{?If}} {{?Other|x}}`: {"send Gi1 Gi1 x"},
		`{{break}}{{sleep:1}}{{host}}`:         {"break", "send <host>"},
		`{{snippet:s}}!`:                       {"send [body\r]!"},
		`{{snippet:loop}}`:                     {"error snippets include each other"},
		`{{snippet:none}}`:                     {`error there is no snippet named "none"`},
		`docker ps --format '{{.Names}}'`:      {"send docker ps --format '{{.Names}}'"},
		`x{{wait:never}}y`:                     {"send x", `error waiting for "never": no matching output in time`},
		`C:\Users\100 {{`:                      {`send C:\Users@ {{`},
		`{`:                                    {"send {"},
		`\`:                                    {`send \`},
	} {
		if got := run(t, text); !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %q\nwant %q", text, got, want)
		}
	}
	if got := run(t, `{{date}}T{{time}}`)[0]; len(got) != len("send 2006-01-02T15:04:05") {
		t.Error(got)
	}
	raw := "a\\b\r\n\t\x1b\x00é{x}"
	if got := strings.TrimPrefix(run(t, Escape(raw))[0], "send "); got != raw {
		t.Errorf("escape: %q", got)
	}
}

func TestBacktracking(t *testing.T) {
	re, err := rx.Compile(`(\w)(?!\1)x$`, false)
	if err != nil {
		t.Fatal(err)
	}
	if g, end := re.Find("héé bx\nz"); g == nil || g[1] != "b" || end != len("héé bx") {
		t.Errorf("%q %d", g, end)
	}
	slow, err := rx.Compile(`^(?=a)(a+)+$`, false)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	slow.Match(strings.Repeat("a", 40) + "!")
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("runaway pattern took %v", d)
	}
}

func TestControl(t *testing.T) {
	const mac = "10    0050.56a1.7c2e    DYNAMIC     Gi1/0/14\r\nsw#"
	for _, c := range []struct {
		text   string
		out    []string
		answer map[string]string
		want   []string
	}{
		{`show mac\r{{wait:DYNAMIC\s+(?<port>\S+)}}show int {{$port}}\r`, []string{mac}, nil, []string{"send show mac\r", "wait", "send show int Gi1/0/14\r"}},
		{`x\r{{wait 90:DYNAMIC\s+(\S+)}}{{$1}}`, []string{mac}, nil, []string{"send x\r", "wait 1m30s", "send Gi1/0/14"}},
		{`x{{wait 5s or continue:never}}{{if $0:.}}yes{{else}}no{{end}}!`, nil, nil, []string{"send x", "send no!"}},
		{`x{{wait:#}}{{if:DYNAMIC}}a{{if:STATIC}}b{{else}}c{{end}}d{{else}}e{{end}}`, []string{mac}, nil, []string{"send x", "wait", "send acd"}},
		{`x{{wait:#}}{{if:(?<v>STATIC)}}a{{$v}}{{end}}z`, []string{mac}, nil, []string{"send x", "wait", "send z"}},
		{`{{for port:1-3,7}}int Gi1/0/{{$port}}\n{{end}}end`, nil, nil, []string{"send int Gi1/0/1\nint Gi1/0/2\nint Gi1/0/3\nint Gi1/0/7\nend"}},
		{`{{for p:{{?Ports|1-2}}}}[{{$p}}]{{end}}`, nil, map[string]string{"Ports": "Gi1/0/08-10 Te1/1/1"}, []string{"send [Gi1/0/08][Gi1/0/09][Gi1/0/10][Te1/1/1]"}},
		{`{{for a:1-2}}{{for b:x,y}}{{$a}}{{$b}} {{end}}{{end}}`, nil, nil, []string{"send 1x 1y 2x 2y "}},
		{`{{?Interface /(Gi|Te)\d+(\/\d+)*/|Gi1/0/1}}`, nil, nil, []string{"send Gi1/0/1"}},
		{`{{?Interface /(Gi|Te)\d+(\/\d+)*/|Gi1/0/1}}`, nil, map[string]string{"Interface": "Gi1; reload"}, []string{`error Interface: "Gi1; reload" does not match (Gi|Te)\d+(/\d+)*`}},
		{`{{?Mode|a|a|b}}{{if ?Mode:^b$}}B{{else}}A{{end}}`, nil, map[string]string{"Mode": "b"}, []string{"send bB"}},
		// Captured text cannot press Enter.
		{`x{{wait:#}}{{if:(?s)(D.*)}}{{$1}}{{end}}`, []string{mac}, nil, []string{"send x", "wait", "send DYNAMIC     Gi1/0/14sw#"}},
		// Templates of other tools keep their own blocks.
		{`f '{{range $i, $e := .}}{{$e}}{{end}}'`, nil, nil, []string{"send f '{{range $i, $e := .}}{{$e}}{{end}}'"}},
		{`{{for h:a,b}}{{if eq .A "x:y"}}1{{end}}{{$h}}{{end}}`, nil, nil, []string{`send {{if eq .A "x:y"}}1{{end}}a{{if eq .A "x:y"}}1{{end}}b`}},
		{`{{wait:a}}{{if:a}}b`, nil, nil, []string{"error {{if:a}} has no {{end}}"}},
		{`show x\r{{if:a}}b{{end}}`, nil, nil, []string{"error {{if:a}} needs a {{wait:…}} before it"}},
		{`{{$port}}`, nil, nil, []string{"error nothing captures {{$port}}"}},
		{`{{for x:1-99999}}{{end}}`, nil, nil, []string{`error "1-99999" is more than 10000 entries`}},
		{`{{for x:1-200}}{{for y:1-200}}{{end}}{{end}}`, nil, nil, []string{"error stopped after 10000 repetitions"}},
	} {
		e := &env{out: c.out, answer: c.answer}
		m, err := Parse(c.text, nil)
		if err == nil {
			err = m.Run(context.Background(), e)
		}
		if err != nil {
			e.log = append(e.log, "error "+err.Error())
		}
		if !reflect.DeepEqual(e.log, c.want) {
			t.Errorf("%s\n got %q\nwant %q", c.text, e.log, c.want)
		}
	}
}

func TestPreview(t *testing.T) {
	m, err := Parse(`conf t\r{{for p:{{?Ports|1-2}}}}int {{$p}}\r{{end}}{{wait 5:#}}{{if:down}}no shut{{else}}{{sleep:20}}{{end}}\r{{?!Code}}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{{Kind: "send", Text: "conf t\rint 7\rint 8\r"}, {Kind: "wait", Text: "#", Ms: 5000}, {Kind: "if", Text: "down"},
		{Kind: "send", Text: "no shut", Depth: 1}, {Kind: "else"}, {Kind: "sleep", Ms: 20, Depth: 1}, {Kind: "end"}, {Kind: "send", Text: "\r"}, {Kind: "secret", Text: "‹Code›"}}
	if got := m.Preview(map[string]string{"Ports": "7-8"}); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestHelpExamples(t *testing.T) {
	for _, s := range Help() {
		for _, e := range s.Entries {
			if e.Example == "" {
				continue
			}
			m, err := Parse(e.Example, nil)
			if err != nil {
				t.Errorf("%s: %v", e.Syntax, err)
				continue
			}
			for _, i := range m.Preview(nil) {
				if i.Kind == "send" && strings.Contains(i.Text, "{{") {
					t.Errorf("%s: not understood: %s", e.Syntax, i.Text)
				}
			}
		}
	}
}

// The list can come from a device.
func TestExpandLimit(t *testing.T) {
	for l, fine := range map[string]bool{
		"1,0-999999999999999999": false, "1-9000,1-9000": false,
		"1,0-9223372036854775807": false, "9223372036854775806-9223372036854775807": false,
		strings.Repeat("0", 1000) + "1-9000": false,
	} {
		done := make(chan error, 1)
		go func() {
			list, err := Expand(l)
			if err == nil && len(list) > 2 {
				err = fmt.Errorf("%d entries", len(list))
			}
			done <- err
		}()
		select {
		case err := <-done:
			if (err == nil) != fine {
				t.Errorf("%.40s: %v", l, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s does not end", l)
		}
	}
}

// The preview is made again with every change in the editor.
func TestPreviewLimit(t *testing.T) {
	m, err := Parse(`{{for a:1-9000}}{{for b:1-9000}}{{$a}}.{{$b}} {{end}}{{end}}`, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	got := m.Preview(nil)
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if len(got) != 1 || !strings.HasPrefix(got[0].Text, "1.1 1.2 ") || len(got[0].Text) > 200_000 {
		t.Errorf("%d items", len(got))
	}
}
