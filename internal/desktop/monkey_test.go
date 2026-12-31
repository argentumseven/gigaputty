package desktop

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// sound tells what is wrong with the state of the window.
func (p *person) sound() string {
	seen := map[string]int{}
	for _, s := range p.spaces {
		if s.root == nil { // it shows the start page
			if s.focus != nil {
				return "keys go to a tile that is gone"
			}
			if len(s.wait) > 0 {
				return "tiles wait although there is room"
			}
			continue
		}
		for _, t := range s.all() {
			if !t.blank {
				seen[t.info.ID]++
			}
		}
		for _, l := range s.wait {
			if l.dir != "" || !slices.Contains(l.tabs, l.active) || slices.ContainsFunc(l.tabs, func(t *tab) bool { return t.blank }) {
				return "something useless waits"
			}
		}
		if s.full && len(s.root.leaves()) < 2 {
			return "the only tile fills the workspace"
		}
		if s.focus != nil && !slices.Contains(s.root.all(), s.focus) {
			return "the tile with the keys is in no workspace"
		}
	}
	for id := range p.tabs {
		if seen[id] != 1 {
			return fmt.Sprintf("session %s is in %d places", id, seen[id])
		}
	}
	if len(seen) != len(p.tabs) {
		return fmt.Sprintf("%d tiles, %d sessions", len(seen), len(p.tabs))
	}
	if p.space < 0 || p.space >= len(p.spaces) {
		return "no workspace is shown"
	}
	for id := range p.cast {
		if t := p.tabs[id]; t == nil {
			return "keys go to a session that is closed"
		}
	}
	return ""
}

// TestMonkey clicks and types at random. GP_MONKEY is the number of steps,
// GP_SEED repeats a run, GP_ONLY has the commands that it starts from.
func TestMonkey(t *testing.T) {
	steps, _ := strconv.Atoi(os.Getenv("GP_MONKEY"))
	if steps == 0 {
		steps = 150
	}
	seed, err := strconv.ParseUint(os.Getenv("GP_SEED"), 10, 64)
	if err != nil {
		seed = 1
	}
	t.Setenv("HOME", t.TempDir())
	r := rand.New(rand.NewPCG(seed, 7))
	p := sit(t)
	p.state.Shells = nil
	lab(t, p.UI)
	session, _ := simulatedSwitch(t, switchConfig{})
	p.signIn(p.launch(session, false))
	if _, err := p.a.SaveSession(session, app.Passwords{}); err != nil {
		t.Fatal(err)
	}
	p.fill1()
	var did []string
	chapters := r.Perm(len(commands))
	if only := os.Getenv("GP_ONLY"); only != "" {
		chapters = slices.DeleteFunc(chapters, func(i int) bool { return !slices.Contains(strings.Split(only, ","), commands[i].id) })
	}
	defer func() {
		if e := recover(); e != nil {
			t.Fatalf("seed %d, step %d: %v\n%s\n%s", seed, len(did), e, strings.Join(did[max(0, len(did)-14):], "\n"), debug.Stack())
		}
	}()
	texts := []string{"a", "sw-0", "10.0.0.1", "admin@10.9.9.9", "99999", "-1", "(", "[a-", "{{", "ä中🙂", " ", "show version", strings.Repeat("long ", 60), "x\ny"}
	names := []key.Name{key.NameReturn, key.NameEscape, key.NameTab, key.NameDeleteBackward, key.NameDeleteForward, key.NameLeftArrow, key.NameRightArrow, key.NameUpArrow, key.NameDownArrow, key.NameHome, key.NameEnd, key.NamePageUp, key.NamePageDown, key.NameF1, key.NameF5, key.NameSpace, "A", "C", "V", "Z", "1", "3", "`"}
	mods := []key.Modifiers{0, 0, 0, key.ModShift, key.ModCtrl, key.ModAlt, key.ModCtrl | key.ModShift}
	slow := time.Duration(0)
	where := map[string]int{}
	defer func() { t.Logf("windows: %v", where) }()
	for i := range steps {
		p.state.Shells = nil
		if i%100 == 99 { // something else, or it stays in the same window
			for k := 0; p.top() != nil && k < 9; k++ {
				p.key(key.NameEscape, 0)
			}
			for p.top() != nil {
				p.dismiss(p.top())
			}
			if p.current() == nil {
				p.launch(session, false)
			}
			p.look()
			c := commands[chapters[i/100%len(chapters)]]
			did = append(did, "chapter "+c.id)
			switch {
			case c.id == "quit" || c.id == "local-shell" || !p.usable(&c):
				p.play(filepath.Join(os.Getenv("HOME"), "a.cast"))
			default:
				p.command(c.id)
			}
			p.look()
		}
		x, y := r.IntN(p.size.X), r.IntN(p.size.Y)
		what := ""
		if len(p.words) > 0 && r.IntN(10) < 8 {
			w := p.words[r.IntN(len(p.words))]
			if r.IntN(3) > 0 { // what is on top comes last
				w = p.words[len(p.words)-1-r.IntN(min(len(p.words), 40))]
			}
			x, y, what = w.at.Min.X+min(12, w.at.Dx()/2), (w.at.Min.Y+w.at.Max.Y)/2, w.s
		}
		if len(what) > 40 {
			what = what[:40]
		}
		if d := p.top(); d == nil {
			where["none"]++
		} else if d.pages != nil {
			where[d.title+"/"+d.pages[d.page].name]++
		} else {
			where[d.title]++
		}
		begin := time.Now()
		switch n := r.IntN(100); {
		case n < 55:
			did = append(did, fmt.Sprintf("click %d %d %q", x, y, what))
			p.press(x, y, pointer.ButtonPrimary, mods[r.IntN(4)])
		case n < 62:
			did = append(did, fmt.Sprintf("double %d %d %q", x, y, what))
			p.press(x, y, pointer.ButtonPrimary, 0)
			p.press(x, y, pointer.ButtonPrimary, 0)
		case n < 70:
			did = append(did, fmt.Sprintf("menu %d %d %q", x, y, what))
			p.press(x, y, pointer.ButtonSecondary, 0)
		case n < 76:
			x2, y2 := r.IntN(p.size.X), r.IntN(p.size.Y)
			did = append(did, fmt.Sprintf("drag %d %d %q to %d %d", x, y, what, x2, y2))
			p.point(pointer.Move, 0, x, y, 0)
			p.point(pointer.Press, pointer.ButtonPrimary, x, y, 0)
			for k := 1; k <= 4; k++ {
				p.point(pointer.Move, pointer.ButtonPrimary, x+(x2-x)*k/4, y+(y2-y)*k/4, 0)
			}
			p.point(pointer.Release, 0, x2, y2, 0)
			p.look()
		case n < 80:
			did = append(did, fmt.Sprintf("wheel %d %d", x, y))
			p.point(pointer.Move, 0, x, y, 0)
			p.router.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, PointerID: 1, Position: f32.Pt(float32(x), float32(y)), Scroll: f32.Pt(0, float32(r.IntN(900)-450))})
			p.look()
		case n < 88:
			s := texts[r.IntN(len(texts))]
			did = append(did, fmt.Sprintf("type %.20q", s))
			p.write(s)
		case n < 97:
			k, m := names[r.IntN(len(names))], mods[r.IntN(len(mods))]
			did = append(did, fmt.Sprintf("key %v+%v", m, k))
			p.key(k, m)
		case n < 98:
			c := commands[r.IntN(len(commands))]
			did = append(did, "command "+c.id)
			if p.top() == nil && p.usable(&c) && c.id != "quit" && c.id != "local-shell" {
				p.command(c.id)
			}
			p.look()
		default:
			p.size.X, p.size.Y = 720+r.IntN(900), 460+r.IntN(600)
			did = append(did, fmt.Sprintf("size %v", p.size))
			p.look()
		}
		if d := time.Since(begin); d > 400*time.Millisecond && d > slow {
			slow = d
			t.Logf("step %d took %v: %s", i, d.Round(time.Millisecond), did[len(did)-1])
		}
		if why := p.sound(); why != "" {
			t.Fatalf("seed %d, step %d: %s\n%s", seed, i, why, strings.Join(did[max(0, len(did)-14):], "\n"))
		}
	}
}

// fill1 adds one of everything that a profile can have.
func (p *person) fill1() {
	home := os.Getenv("HOME")
	ck := func(_ any, err error) {
		p.t.Helper()
		if err != nil {
			p.t.Fatal(err)
		}
	}
	write := func(name, text string) string {
		name = filepath.Join(home, name)
		ck(nil, os.MkdirAll(filepath.Dir(name), 0700))
		ck(nil, os.WriteFile(name, []byte(text), 0600))
		return name
	}
	write("a.cast", `{"version": 2, "width": 80, "height": 24}`+"\n"+`[0.1, "o", "one\r\n"]`+"\n"+`[2.5, "o", "two\r\n"]`+"\n")
	write("ans/site.yml", "- hosts: all\n  tasks: []\n")
	write("ans/hosts", "[lab]\nsw-01\n")
	write("tf/main.tf", "")
	ck(p.a.SaveConnection(model.Connection{Kind: model.ConnAnsible, Name: "Playbooks", Dir: filepath.Join(home, "ans"), Inventory: "hosts", Tool: "/bin/true"}, nil))
	ck(p.a.SaveConnection(model.Connection{Kind: model.ConnTerraform, Name: "Lab", Dir: filepath.Join(home, "tf"), Tool: "/bin/true"}, nil))
	ck(p.a.SaveRequest(model.Request{Name: "Ticket", Method: "GET", URL: "http://127.0.0.1:9/x"}, nil))
	ck(p.a.SaveScript("hello.js", "print('hello')\n"))
	left, _ := newSource("before", "a\nb\nc 1\n")
	right, _ := newSource("after", "a\nb\nc 2\nd\n")
	p.comparison = &comparing{compareState: compareState{sides: [2]source{left, right}}}
	p.comparison.rebuild(true)
	p.drain()
}
