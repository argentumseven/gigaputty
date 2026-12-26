package desktop

import "testing"

func TestMacroField(t *testing.T) {
	var m macroField
	m.reset()
	v := `show\r{{?Port|1}}`
	m.follow(v)
	if m.caret != len(v) {
		t.Fatal("caret", m.caret)
	}
	if at := m.step(-1, false); at != 6 {
		t.Fatal("a bubble is passed in one go, got", at)
	}
	v = m.replace(m.step(-1, false), m.caret, "")
	m.follow(v)
	if v != `show\r` || m.caret != 6 {
		t.Fatal(v, m.caret)
	}
	m.caret, m.from = 4, 4
	v = m.insert(" run")
	m.follow(v)
	if v != `show run\r` || m.caret != 8 || m.sel != -1 {
		t.Fatal(v, m.caret, m.sel)
	}
	v = m.insert("{{wait:x}}")
	m.follow(v)
	if v != `show run{{wait:x}}\r` || m.sel != 1 || m.list[1].Kind != "wait" {
		t.Fatal(v, m.sel)
	}
	v = m.insert(`\t`) // after the chosen bubble
	m.follow(v)
	if v != `show run{{wait:x}}\t\r` {
		t.Fatal(v)
	}
	if at := m.snap(10); at != 18 {
		t.Fatal("inside of a tag", at)
	}
	// A tag that is typed before another one
	m.caret, m.from = 8, 8
	for _, r := range `\t{{?Q}}` {
		v = m.replace(m.from, m.caret, string(r))
		m.typing = true
		m.follow(v)
		if n := len(m.list); m.list[n-3].Src != "{{wait:x}}" {
			t.Fatal(string(r), "took in what follows", m.list)
		}
	}
	m.typing = false
	m.follow(v)
	if v != `show run\t{{?Q}}{{wait:x}}\t\r` || len(m.list) != 6 || m.caret != 16 {
		t.Fatal(v, m.list, m.caret)
	}
	if len(m.undo) != 13 {
		t.Fatal("undo", len(m.undo))
	}
	if got := clean("a\r\nb\tc\x00"); got != `a\rb\tc` {
		t.Fatal(got)
	}
}
