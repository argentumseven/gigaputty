package desktop

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
)

var someTyped = []history.Typed{
	{Command: "configure terminal", Host: "sw-01", Level: "enable"},
	{Command: "interface Gi1/0/3", Host: "sw-01", Level: "config"},
	{Command: "shutdown", Host: "sw-01", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true},
	{Command: "description old", Host: "sw-01", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true},
	{Command: "systemctl restart nginx", User: "root", Host: "web-01", Level: "privileged", Dir: "/etc"},
	{Command: "psql", User: "ops", Level: "privileged"},
}

func TestHistoryScrollback(t *testing.T) {
	v := plainTab(48, 3, 2)
	defer v.stop()
	h := v.ui.history(v)
	const line = "root> show route"
	var lines []history.Line
	var spots []history.Spot
	add := func(response string) {
		n := len(lines)
		lines = append(lines, history.Line{Text: line}, history.Line{Text: response})
		spots = append(spots, history.Spot{Line: n, Col: 6}, history.Spot{Line: n, Enters: 1})
	}
	refresh := func() {
		h.mine = history.Window(lines, spots, "root> ", v.cols)
		h.seq, h.stale = v.seq, true
		h.findCommand()
		h.sort()
	}
	v.output([]byte(line + "\r\nfirst\r\n" + line))
	add("first")
	refresh()
	first := h.rows[1]
	h.choose(first, true)
	if !h.marked || h.markRow != 0 || v.selected {
		t.Fatal("jumped to the unfinished command")
	}
	v.output([]byte("\r\nsecond\r\nroot> "))
	add("second")
	h.choose(first, true) // history refresh is still pending
	if h.marked || v.selected {
		t.Fatal("jumped using stale occurrence counts")
	}
	refresh()
	if h.at != h.rows[1].key || !h.marked || h.markRow != 0 || v.selected {
		t.Fatal("lost the selection when the same command ran again")
	}
	v.output([]byte("show version\r\nversion\r\nroot> "))
	if !h.expired(h.rows[1]) || v.selected {
		t.Fatal("the selected line has left scrollback")
	}
	refresh()
	h.choose(first, true)
	if !h.expired(h.rows[1]) || v.selected || h.commands()[0].Command != "show route" {
		t.Fatal("a trimmed command should remain reusable without selecting its duplicate")
	}
	h.choose(h.rows[2], true)
	if h.expired(h.rows[2]) || !h.marked || h.markRow != 2 || v.selected {
		t.Fatal("the newer occurrence is still in scrollback")
	}
	gone := h.rows[1]
	gone.e.RowsBack = 0 // the history keeper trimmed its own output
	if h.key(gone.e) != first.key || !h.expired(gone) {
		t.Fatal("forgetting the output changed the command identity")
	}
	h.choose(gone, true)
	if h.marked || v.selected {
		t.Fatal("the command has no link to scrollback")
	}
}

func TestPagerDoesNotMarkCommandOutput(t *testing.T) {
	v := plainTab(60, 8, 10)
	defer v.stop()
	v.output([]byte("root> show route"))
	v.mark()
	v.output([]byte("\r\nfirst route\r\n---(more 18%)---"))
	v.mark()
	v.output([]byte("\r\x1b[Ksecond route\r\nroot> "))
	title, output, ok := v.lastOutput()
	if !ok || title != "show route" || output != "first route\nsecond route\n" {
		t.Fatalf("last output %q %q, ok=%t", title, output, ok)
	}
}

func TestTypedSearch(t *testing.T) {
	find := func(text, only string) (out []string) {
		for _, e := range someTyped {
			if fitsWords(e, strings.Fields(strings.ToLower(text))) && atLevel(e, only) {
				out = append(out, e.Command)
			}
		}
		return
	}
	if l := find("shut gi1/0/3", "all"); !reflect.DeepEqual(l, []string{"shutdown"}) {
		t.Error(l)
	}
	if l := find("GI1/0/3 sw-01", "all"); len(l) != 0 {
		t.Error(l)
	}
	if l := find("  ", "all"); len(l) != 6 {
		t.Error(l)
	}
	if l := find("", "config"); len(l) != 3 {
		t.Error(l)
	}
	if l := find("", "root"); !reflect.DeepEqual(l, []string{"configure terminal", "systemctl restart nginx", "psql"}) {
		t.Error(l)
	}
	if p := foundIn("show ip route", []string{"ip", "rou"}); !reflect.DeepEqual(p, []piece{{"show ", false}, {"ip", true}, {" ", false}, {"rou", true}, {"te", false}}) {
		t.Error(p)
	}
	if p := foundIn("aaa", []string{"aa"}); !reflect.DeepEqual(p, []piece{{"aaa", true}}) {
		t.Error(p)
	}
}

func TestTypedPlaces(t *testing.T) {
	var got []string
	for _, p := range places(givens(someTyped, 0)) {
		got = append(got, p.who+"|"+strings.Join(p.way, "/")+"|"+digits(len(p.list)))
	}
	want := []string{"privileged||1", "configuration||1", "configuration|interface Gi1/0/3|2", "privileged||2"}
	if !reflect.DeepEqual(got, want) {
		t.Error(got)
	}
	if l := onceEach([]history.Typed{{Command: "a"}, {Command: "b"}, {Command: "a"}}); len(l) != 2 || l[0].Command != "a" {
		t.Error(l)
	}
	if l := onceEach([]history.Typed{{Command: "shutdown", Path: []string{"interface 1"}}, {Command: "shutdown", Path: []string{"interface 2"}}}); len(l) != 2 {
		t.Error("the same command at two places is two")
	}
	if s := withWay(someTyped[2]); s != "interface Gi1/0/3\n shutdown\n" {
		t.Errorf("%q", s)
	}
	if n := len(someTyped[2].Path); n != 1 {
		t.Error("the path was changed", n)
	}
}

func TestTypedTimes(t *testing.T) {
	at := time.Date(2026, 12, 25, 9, 5, 7, 0, time.Local)
	if s := clockTime(at.UnixMilli(), at.Add(time.Second)); s != "09:05:07" {
		t.Error(s)
	}
	if s := clockTime(at.UnixMilli(), at.AddDate(0, 0, 1)); s != "12-25 09:05:07" {
		t.Error(s)
	}
	ms := func(d, h, m int) int64 { return time.Date(2025, 12, d, h, m, 0, 0, time.Local).UnixMilli() }
	a := history.Visit{List: []history.Typed{{Command: "conf t", Host: "sw-01", At: ms(24, 14, 2)}, {Command: "show clock", Host: "sw-01", At: ms(24, 14, 40)}}}
	b := history.Visit{List: []history.Typed{{Command: "show clock", Host: "sw-01", At: ms(24, 9, 5)}}}
	for v, want := range map[*history.Visit]string{
		&a: "Wed, Dec 24, 2025, 14:02 to 14:40",
		&b: "Wed, Dec 24, 2025, 09:05",
		{List: []history.Typed{{At: ms(24, 23, 50)}, {At: ms(25, 0, 10)}}}: "Wed, Dec 24, 2025, 23:50 to Thu, Dec 25, 2025, 00:10",
	} {
		if s := visitTime(*v, at); s != want {
			t.Error(s)
		}
	}
	// Sessions stay apart, although the same is given in both.
	p := places(append(givens(b.List, 2), givens(a.List, 1)...))
	if len(p) != 2 || p[0].visit != 2 || p[1].visit != 1 || len(p[1].list) != 2 {
		t.Error(p)
	}
}

func TestHiddenHistoryNavigation(t *testing.T) {
	v := plainTab(64, 3, 10)
	defer v.stop()
	h := v.ui.history(v)
	var lines []history.Line
	var spots []history.Spot
	for i, cmd := range []string{"show version", "username accountXYZ secret passXYZ", "show route table accountXYZ", "username accountXYZ secret passXYZ", "show route"} {
		echo := "accountXYZ@edge> " + cmd
		spots = append(spots, history.Spot{Line: 2 * i, Col: len("accountXYZ@edge> ")}, history.Spot{Line: 2 * i, Enters: 1})
		lines = append(lines, history.Line{Text: echo}, history.Line{Text: "reply"})
		v.output([]byte(echo + "\r\nreply\r\n"))
	}
	v.output([]byte("accountXYZ@edge> "))
	h.mine = history.Window(lines, spots, "accountXYZ@edge> ", v.cols)
	h.seq, h.stale = v.seq, true
	h.sort()
	if len(h.mine) != 5 || h.copyable() != "show route\nshow version\n" {
		t.Fatal("hidden commands were copied or dropped", h.copyable())
	}
	for _, r := range h.rows {
		if r.kind != 'c' || !r.e.Hidden {
			continue
		}
		if fitsWords(r.e.Typed, []string{"accountxyz"}) || fitsWords(r.e.Typed, []string{"passxyz"}) || withWay(r.e.Typed) != "" {
			t.Fatal("hidden identity visible in search or clipboard")
		}
		h.choose(r, true)
		if h.expired(r) || v.selected || !h.marked || h.markRow != r.e.SessionRow() || v.vt.ScrollOffset() == 0 {
			t.Fatal("hidden command did not scroll to its own occurrence", r.key, v.from)
		}
		h.put(nil, r.e) // must never try to put a placeholder or the underlying command
	}
	v.output([]byte(strings.Repeat("\r\n", 15)))
	if !h.expired(typedRow{e: given{Typed: h.mine[3]}, key: h.at}) {
		t.Fatal("a hidden row was still available after trim")
	}
}

func TestSTIGHistoryPositions(t *testing.T) {
	v := plainTab(80, 3, 3)
	defer v.stop()
	v.ui.security = app.Security{Mode: app.StrictSecurity, Volatile: true, Off: []string{"commandHistory"}}
	v.ui.a = &app.App{}
	v.info.Commands = "off"
	h := v.ui.history(v)
	if !h.positions {
		t.Fatal("expected only local terminal markers")
	}
	v.output([]byte("accountXYZ@edge> show route"))
	v.mark()
	v.output([]byte("\r\nfirst\r\n---(more 12%)---"))
	v.mark()
	v.output([]byte("\r\x1b[Ksecond\r\naccountXYZ@edge> username accountXYZ secret passXYZ"))
	v.mark()
	v.output([]byte("\r\nok\r\naccountXYZ@edge> "))
	h.readPositions()
	h.sort()
	if len(h.rows) != 2 || h.copyable() != "" || h.theirs != nil || h.earlier != nil {
		t.Fatal("unexpected history contents", h.rows)
	}
	for _, r := range h.rows {
		if !r.e.Hidden || r.e.Command != history.HiddenCommand || r.e.RowsBack != 0 || r.e.At != 0 || r.e.User != "" || r.e.MatchesLine("accountXYZ@edge> show route") {
			t.Fatal("retained more than a position")
		}
	}
	old := h.rows[1]
	h.choose(old, true)
	if v.vt.ScrollOffset() == 0 || v.selected || h.expired(old) {
		t.Fatal("marker failed to navigate without selecting")
	}
	v.output([]byte("\r\nx\r\nx\r\n"))
	h.readPositions()
	if !h.expired(old) {
		t.Fatal("expired marker remained available")
	}
	v.wipe()
	h.readPositions()
	if len(h.mine) > 0 {
		t.Fatal("marker survived clearing the terminal")
	}
	v.info.Private = true
	if v.ui.history(v).positions {
		t.Fatal("private terminal exposed its positions")
	}
}
