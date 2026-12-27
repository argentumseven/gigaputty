package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/termlog"
)

// player shows a recorded session on a terminal of its own, which is connected
// to nothing.
type player struct {
	t       *tab
	r       *termlog.Player
	at, end float64
	to      float64        // where it is going
	next    *termlog.Event // not shown yet
	playing bool
	speed   string
	pauses  string
	last    time.Time
	cols    int
	rows    int
}

func (u *UI) play(path string) {
	fetch(u, func() (*termlog.Player, error) { return app.OpenRecording(u.a, path) }, func(r *termlog.Player) {
		if r.End == 0 {
			r.Close()
			u.say(filepath.Base(path)+" holds no output", true)
			return
		}
		p := &player{r: r, playing: true, speed: "1", pauses: "short", end: r.End}
		o := u.state.Settings.Terminal
		o.CursorBlink = "off"
		p.t = &tab{ui: u, played: true, started: true, shown: true, info: app.TabInfo{ID: "recording", State: "new", Terminal: o, Session: model.Session{Name: "recording"}}}
		p.rewind()
		d := u.show(first(r.Title, filepath.Base(path)))
		d.width, d.big = 1180, true
		d.accept = "Done"
		d.closed = func() {
			p.t.stop()
			r.Close()
		}
		d.body = p.draw
		p.t.keysTo = d
		d.keys = func(c canvas) {
			keysOf(c, d, func(e key.Event) {
				switch e.Name {
				case "C":
					if e.Modifiers.Contain(key.ModShortcut) && p.t.selected {
						c.copy(p.t.selection())
					}
				case key.NameSpace:
					p.toggle()
				case key.NameLeftArrow:
					p.goTo(p.to - 5)
				case key.NameRightArrow:
					p.goTo(p.to + 5)
				case key.NameReturn, key.NameEnter:
					c.later(c.cancel)
				}
			})
		}
	})
}

func (p *player) rewind() {
	p.at, p.to = 0, 0
	p.r.Rewind()
	p.read()
	p.size(first1(p.r.Width, 80), first1(p.r.Height, 24))
	p.t.reset(p.t.info)
	p.t.shown = true
}

func (p *player) size(cols, rows int) {
	p.cols, p.rows = min(max(cols, 2), 500), min(max(rows, 1), 300)
	if p.t.cols != p.cols || p.t.rows != p.rows {
		p.t.cols, p.t.rows = p.cols, p.rows
		if p.t.vt != nil {
			p.t.vt.Resize(p.cols, p.rows)
		}
	}
}

func (p *player) read() {
	p.next = nil
	if e, err := p.r.Next(); err == nil {
		p.next = &e
	}
}

func (p *player) goTo(to float64) {
	if p.to = min(max(to, 0), p.end); p.to < p.at {
		to := p.to
		p.rewind()
		p.to = to
	}
	p.last = time.Time{}
}

// advance shows what came until p.to. It works for a moment only, so that the
// window goes on when that is a lot, and tells whether it got there.
func (p *player) advance() bool {
	var out strings.Builder
	flush := func() {
		if out.Len() > 0 {
			p.t.output([]byte(out.String()))
			out.Reset()
		}
	}
	start := time.Now()
	for p.next != nil && p.next.Time <= p.to {
		if out.Len() > 64<<10 {
			flush()
			if time.Since(start) > 50*time.Millisecond {
				return false
			}
		}
		p.at = p.next.Time
		switch p.next.Kind {
		case "o":
			out.WriteString(p.next.Data)
		case "r":
			var w, h int
			if n, _ := fmt.Sscanf(p.next.Data, "%dx%d", &w, &h); n == 2 {
				flush()
				p.size(w, h)
			}
		}
		p.read()
	}
	flush()
	p.at = p.to
	return true
}

func (p *player) tick(now time.Time) {
	if p.last.IsZero() {
		p.last = now
	}
	speed := map[string]float64{"1": 1, "2": 2, "4": 4, "16": 16}[p.speed]
	to := p.at + min(now.Sub(p.last).Seconds(), .5)*speed
	if p.pauses == "short" && p.next != nil && p.next.Time-p.at > 2 {
		to = max(to, p.next.Time-1)
	}
	p.last, p.to = now, min(to, p.end)
}

func clockOf(t float64) string { return fmt.Sprintf("%d:%02d", int(t)/60, int(t)%60) }

func (p *player) toggle() {
	if !p.playing && p.to >= p.end {
		p.rewind()
	}
	p.playing, p.last = !p.playing, time.Time{}
}

func (p *player) draw(f *form) {
	now := f.gtx.Now
	if p.playing && p.at == p.to {
		p.tick(now)
	}
	switch {
	case !p.advance():
		f.wakeAt(now)
	case p.at >= p.end:
		p.playing = false
	case p.playing:
		f.wakeAt(now.Add(40 * time.Millisecond))
	}
	h := f.rest(200) - 45
	y := f.next(h)
	bg, _, _ := p.t.colors()
	f.outline(f.x, y, f.w, h, min(f.radius, 7), bg, f.border)
	// As large as it fits.
	o := &p.t.info.Terminal
	most := firstFloat(f.UI.state.Settings.Terminal.FontSize > 0, f.UI.state.Settings.Terminal.FontSize, 14)
	var size grid
	for o.FontSize = max(most, 16); ; o.FontSize -= .5 {
		size = p.t.grid(f.canvas)
		if o.FontSize <= 8 || size.w*p.cols <= f.p(f.w-20) && size.h*p.rows <= f.p(h-16) {
			break
		}
	}
	dp := func(px int) int { return int(f.gtx.Metric.PxToDp(px)) }
	broad := min(f.w-20, dp(size.w*p.cols)+1)
	f.area1(f.x+(f.w-broad)/2, y+8, broad, min(h-16, dp(size.h*p.rows)+1), func(c canvas) {
		c.gtx.Constraints.Max.X, c.gtx.Constraints.Max.Y = size.w*p.cols, size.h*p.rows
		c.gtx.Constraints.Min = c.gtx.Constraints.Max
		c.terminal(p.t)
	})
	y = f.next(31)
	f.press(btn{name: firstIf(p.playing, "Pause", "Play"), pri: true, fn: p.toggle}, f.x, y+1, 74, 29)
	pauses := options("short", "Skip pauses", "full", "Real time")
	speeds := options("1", "1×", "2", "2×", "4", "4×", "16", "16×")
	wide := func(l []option) (n int) {
		n = 6
		for _, o := range l {
			n += f.textW(o.name) + 22
		}
		return n
	}
	at := f.x + f.w - wide(pauses)
	f.segAt("Pauses", at, y, 0, &p.pauses, pauses)
	at -= wide(speeds) + 10
	f.segAt("Speed", at, y, 0, &p.speed, speeds)
	about := clockOf(p.to) + " of " + clockOf(p.end)
	tw, _ := f.measure(about, 12, true, 0)
	at -= tw + 14
	f.mono(at, y, tw+4, 31, f.sub, about)
	f.slider("Position", f.x+88, y+5, at-14-f.x-88, int(p.to*10), 0, max(1, int(p.end*10+.999)), func(v int) {
		p.goTo(float64(v) / 10)
	})
}
