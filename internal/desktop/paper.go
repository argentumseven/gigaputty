package desktop

import (
	"image"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// paper shows a text like a terminal does: in the colors of rules, to select
// and to copy from. It is connected to nothing.
type paper struct {
	t    *tab
	text string
}

func (u *UI) newPaper(sets ...string) *paper {
	o := u.state.Settings.Terminal
	o.CursorBlink, o.ImplicitCR, o.Scrollback = "off", "on", 20000
	o.FontSize = min(firstFloat(o.FontSize > 0, o.FontSize, 13), 13)
	h := model.HighlightOptions{Mode: "sets"}
	for _, s := range sets {
		h.Sets = append(h.Sets, model.RuleSet{ID: s, Level: 5})
	}
	return &paper{t: &tab{ui: u, played: true, paper: true, started: true, shown: true, info: app.TabInfo{ID: "paper", State: "new", Terminal: o, Session: model.Session{Name: "output", Highlight: h}}}}
}

func (p *paper) stop() {
	if p != nil && p.t.vt != nil {
		p.t.stop()
	}
}

// draw shows the text. With follow set it stays at the end, unless one has
// scrolled away from it.
func (p *paper) draw(c canvas, x, y, w, h int, text string, follow bool) {
	t := p.t
	g := t.grid(c)
	cols, rows := min(500, max(10, c.p(w-20)/g.w)), min(300, max(2, c.p(h-12)/g.h))
	text = strings.TrimRight(text, "\r\n ")
	if fresh := t.vt == nil || t.cols != cols || t.rows != rows || !strings.HasPrefix(text, p.text); fresh || len(text) > len(p.text) {
		add := text
		if fresh {
			t.cols, t.rows = cols, rows
			t.reset(t.info)
			t.shown = true
		} else {
			add = text[len(p.text):]
		}
		p.text = text
		if add != "" {
			t.output([]byte(add))
		}
		if fresh && !follow {
			t.vt.SetScrollOffset(t.vt.ScrollbackLen())
		}
	}
	bg, _, _ := t.colors()
	c.box(x, y, w, h, 0, bg)
	dp := func(px int) int { return int(c.gtx.Metric.PxToDp(px)) + 1 }
	c.area(x+10, y+6, dp(g.w*cols), dp(g.h*rows), func(c canvas) {
		c.gtx.Constraints.Max.X, c.gtx.Constraints.Max.Y = g.w*cols, g.h*rows
		c.gtx.Constraints.Min = c.gtx.Constraints.Max
		c.terminal(t)
	})
	c.termBar(t, x+w-10, y+2, 9, h-4)
}

// paperKeys are those of a terminal that only shows something.
func (t *tab) paperKeys(gtx layout.Context) {
	name := func(n key.Name, m key.Modifiers) event.Filter {
		return key.Filter{Focus: t, Name: n, Required: m, Optional: key.ModShift}
	}
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: t}, name("C", key.ModShortcut), name("A", key.ModShortcut), name(key.NamePageUp, 0), name(key.NamePageDown, 0), name(key.NameHome, 0), name(key.NameEnd, 0), name(key.NameUpArrow, 0), name(key.NameDownArrow, 0))
		if !ok {
			return
		}
		e, ok := ev.(key.Event)
		if !ok || e.State != key.Press {
			continue
		}
		t.ui.typing()
		at := t.vt.ScrollOffset()
		switch e.Name {
		case "C":
			if t.selected {
				t.ui.copy(t.selection())
			}
		case "A":
			t.selectAll()
		case key.NamePageUp:
			t.vt.SetScrollOffset(at + t.rows - 1)
		case key.NamePageDown:
			t.vt.SetScrollOffset(at - t.rows + 1)
		case key.NameUpArrow:
			t.vt.SetScrollOffset(at + 1)
		case key.NameDownArrow:
			t.vt.SetScrollOffset(at - 1)
		case key.NameHome:
			t.vt.SetScrollOffset(t.vt.ScrollbackLen())
		case key.NameEnd:
			t.vt.SetScrollOffset(0)
		}
	}
}

func (u *UI) paperMenu(t *tab) {
	u.openMenuAt(image.Rectangle{Min: u.mouse, Max: u.mouse}, entry{name: "Copy", icon: "copy", off: !t.selected, run: func() { u.copy(t.selection()) }},
		entry{name: "Copy everything", run: func() { u.copy(t.all()) }}, entry{name: "Select all", run: t.selectAll})
}
