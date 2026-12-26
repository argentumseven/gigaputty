package desktop

import (
	"fmt"
	"image"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// lab fills a new profile.
func lab(t testing.TB, u *UI) {
	t.Helper()
	ck := func(_ any, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, f := range []string{"Campus/Core", "Campus/Core", "Campus/Access", "Data center"} {
		ck(u.a.SaveSession(model.Session{Name: fmt.Sprintf("sw-%02d", i+1), Folder: f, Protocol: "ssh", Host: "10.0.0." + digits(i+1), Username: "admin", Criticality: []int{9, 7, 0, 10}[i], Production: i == 0, Notes: "Rack 4"}, app.Passwords{}))
	}
	ck(u.a.SaveSession(model.Session{Name: "Console", Protocol: "serial", Serial: model.SerialOptions{Device: "/dev/ttyUSB0", Baud: 9600}}, app.Passwords{}))
	ck(u.a.SaveSnippet(model.Snippet{Name: "Port report", Folder: "Reports", Body: "show interfaces status\nshow vlan brief"}))
	ck(u.a.SaveCredential(model.Credential{Name: "Lab admins", Username: "admin"}, nil))
	u.drain()
}

// cut lists the texts that do not fit where they stand.
func (p *person) cut() (out []string) {
	for _, w := range p.words {
		if w.need > w.room+1 && w.at.Dx() == w.room {
			out = append(out, fmt.Sprintf("%q needs %d, has %d", w.s, w.need, w.room))
		}
	}
	return out
}

// overlap lists texts of the same layer that stand on each other.
func (p *person) overlap() (out []string) {
	full := func(w word) image.Rectangle {
		r := w.at
		if w.need > 0 && w.need < r.Dx() {
			r.Max.X = r.Min.X + w.need
		}
		return r.Inset(4)
	}
	for i, a := range p.words {
		for _, b := range p.words[i+1:] {
			if r := full(a).Intersect(full(b)); !r.Empty() && a.s != b.s {
				out = append(out, fmt.Sprintf("%q and %q at %v", a.s, b.s, r))
			}
		}
	}
	return out
}

func TestWalk(t *testing.T) {
	if os.Getenv("GP_WALK") == "" {
		t.Skip()
	}
	seen := map[string]string{}
	sizes := []image.Point{{X: 1360, Y: 860}, {X: 1000, Y: 640}, {X: 720, Y: 460}}
	if n, err := strconv.Atoi(os.Getenv("GP_WALK")); err == nil {
		sizes = sizes[n : n+1]
	}
	for _, size := range sizes {
		for _, c := range commands {
			if slices.Contains([]string{"quit"}, c.id) {
				continue
			}
			p := sit(t)
			p.size = size
			lab(t, p.UI)
			session, _ := simulatedSwitch(t, switchConfig{})
			p.signIn(p.launch(session, false))
			v := p.launch(session, false)
			v.fit(80, 24)
			p.wait("second", v.online)
			p.words = nil
			if !p.usable(&c) {
				continue
			}
			check := func(where string) {
				p.look()
				for _, s := range p.cut() {
					if seen["c"+s] == "" {
						seen["c"+s] = where
						t.Logf("%v %s: CUT %s", size, where, s)
					}
				}
				if p.top() == nil {
					for _, s := range p.overlap() {
						if seen["o"+s[:min(len(s), 30)]] == "" {
							seen["o"+s[:min(len(s), 30)]] = where
							t.Logf("%v %s: OVER %s", size, where, s)
						}
					}
				}
			}
			p.command(c.id)
			check(c.id)
			if d := p.top(); d != nil {
				for i, g := range d.pages {
					if !g.off {
						d.page = i
						check(c.id + "/" + g.name)
					}
				}
			}
		}
	}
}
