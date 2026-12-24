package macro

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/rx"
)

type env struct{ log []string }

func (e *env) Send(_ context.Context, s string) error { e.log = append(e.log, "send "+s); return nil }
func (e *env) Break() error                           { e.log = append(e.log, "break"); return nil }
func (e *env) Wait(_ context.Context, re *rx.Regexp, _ time.Duration) error {
	if re.Match("never") {
		return errors.New("timeout")
	}
	e.log = append(e.log, "wait")
	return nil
}
func (e *env) Var(_ context.Context, n string) (string, error) { return "<" + n + ">", nil }
func (e *env) Ask(_ context.Context, q []Question) (map[string]string, error) {
	a := map[string]string{}
	for _, x := range q {
		a[x.Label] = x.Default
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
		`enable\r{{wait:word:}}{{enable}}\r`:   {"send enable\r", "wait", "send <enable>\r"},
		`{{wait:a{2}}}x`:                       {"wait", "send x"},
		`{{?If|Gi1|Gi2}} {{?If}} {{?Other|x}}`: {"send Gi1 Gi1 x"},
		`{{break}}{{sleep:1}}\v`:               {"break", "send <clipboard>"},
		`{{snippet:s}}!`:                       {"send [body\r]!"},
		`{{snippet:loop}}`:                     {"error snippets include each other"},
		`{{snippet:none}}`:                     {`error there is no snippet named "none"`},
		`docker ps --format '{{.Names}}'`:      {"send docker ps --format '{{.Names}}'"},
		`x{{wait:never}}y`:                     {"send x", `error waiting for "never": timeout`},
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
