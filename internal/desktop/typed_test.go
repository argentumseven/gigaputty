package desktop

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"
)

var someTyped = []history.Typed{
	{Command: "configure terminal", Host: "sw-01", Level: "enable"},
	{Command: "interface Gi1/0/3", Host: "sw-01", Level: "config"},
	{Command: "shutdown", Host: "sw-01", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true},
	{Command: "description old", Host: "sw-01", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true},
	{Command: "systemctl restart nginx", User: "root", Host: "web-01", Level: "root", Dir: "/etc"},
	{Command: "psql", User: "ops", Level: "as postgres"},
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
	if l := find("GI1/0/3 sw-01", "all"); len(l) != 3 {
		t.Error(l)
	}
	if l := find("  ", "all"); len(l) != 6 {
		t.Error(l)
	}
	if l := find("", "config"); len(l) != 3 {
		t.Error(l)
	}
	if l := find("", "root"); !reflect.DeepEqual(l, []string{"systemctl restart nginx", "psql"}) {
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
	want := []string{"sw-01, enabled||1", "sw-01, configuration||1", "sw-01, configuration|interface Gi1/0/3|2", "root@web-01|/etc|1", "ops, as postgres||1"}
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
