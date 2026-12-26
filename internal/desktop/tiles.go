package desktop

import (
	"image"
	"math"
	"strings"

	"gioui.org/op/clip"

	"github.com/argentumseven/gigaputty/internal/model"
)

func (u *UI) arrange(dir string) {
	w := u.spaces[u.space]
	w.split = dir
	u.home = false
	if len(w.tabs) == 1 && dir != "" {
		u.home = true
		u.cast = nil
	}
	if dir == "" {
		u.cast = nil
	}
	u.refocus()
	u.scheduleSave()
}

func (u *UI) split(dir string) { u.arrange(dir) }
func (u *UI) fill() {
	w := u.spaces[u.space]
	if w.split != "" {
		w.previous = w.split
		u.arrange("")
	} else if len(w.tabs) > 1 {
		u.arrange(first(w.previous, "grid"))
	}
}

type box struct{ x, y, w, h int }

func tileBox(w, h, index, count int, dir string) box {
	if count <= 1 {
		return box{0, 0, w, h}
	}
	const gap = 8
	if dir == "left" || dir == "main" {
		if dir == "main" {
			b := tileBox(h, w, index, count, "left")
			return box{b.y, b.x, b.h, b.w}
		}
		if index == 0 {
			return box{0, 0, (w - gap) / 2, h}
		}
		b := tileBox((w-gap+1)/2, h, index-1, count-1, "col")
		b.x += (w + gap) / 2
		return b
	}
	cols := int(math.Ceil(math.Sqrt(float64(count))))
	if dir == "col" {
		cols = 1
	} else if dir == "row" {
		cols = count
	}
	cols = min(cols, max(1, w/235))
	rows := (count + cols - 1) / cols
	row := index / cols
	col := index % cols
	columns := min(cols, count-row*cols)
	x, y := col*(w+gap)/columns, row*(h+gap)/rows
	return box{x, y, (col+1)*(w+gap)/columns - x - gap, (row+1)*(h+gap)/rows - y - gap}
}

func (c canvas) tiles(ws *space, x0, y0, w, h int) {
	if len(ws.tabs) == 0 {
		c.plate(x0, y0, w, h, c.side, false)
		c.area(x0, y0, w, h, func(c canvas) { c.launcher() })
		return
	}
	count := len(ws.tabs)
	if ws.split == "" {
		count = 1
	} else if c.home {
		count++
	}
	for j := range count {
		i := j
		if count == 1 {
			i = ws.current
		}
		r := tileBox(w, h, j, count, ws.split)
		x, y, ww, hh := x0+r.x, y0+r.y, r.w, r.h
		if ww < 32 || hh < 32 {
			continue
		}
		var t *tab
		if i < len(ws.tabs) {
			t = ws.tabs[i]
		}
		focus := t == c.current()
		style := c.head
		fg := c.fg
		if focus {
			style = c.focused
			fg = c.title
		}
		c.plate(x, y, ww, hh, c.side, focus)
		c.area(x, y, ww, hh, func(c canvas) {
			defer clip.UniformRRect(image.Rectangle{Max: c.gtx.Constraints.Max}, c.p(c.radius)).Push(c.gtx.Ops).Pop()
			c.gradient(0, 0, ww, 32, 0, style)
			key := "tile" + digits(i)
			edge := ww - 6
			edge -= 22
			c.tool(key+"close", edge, 5, 22, "x", "Close · Alt+W", false, func() {
				if t == nil {
					c.arrange("")
				} else {
					c.closeTab(t)
				}
			})
			if count > 1 || ws.previous != "" && len(ws.tabs) > 1 {
				edge -= 23
				c.tool(key+"fill", edge, 5, 22, "fill", "Fill workspace · Alt+Z", false, func() {
					if t != nil {
						c.selectTab(i)
					}
					c.fill()
				})
			}
			edge -= 23
			c.tool(key+"new", edge, 5, 22, "plus", "New tab · Alt+Q", false, c.quickConnect)
			if t == nil {
				c.led(16, 16, c.sub, false)
				c.strong(29, 0, edge-32, 32, fg, "Empty tile")
				c.area(0, 32, ww, hh-32, func(c canvas) { c.launcher() })
				return
			}
			s := t.info.Session
			if count == 1 && len(ws.tabs) > 1 {
				edge -= 24
				c.tool("alltabs", edge, 5, 22, "chev", "Switch tabs", false, c.tabMenu)
				// Always reserve room for the active connection and its risk markers.
				maxTabs := max(1, (edge-195)/128)
				from := max(0, ws.current-maxTabs+1)
				for k := from; k < min(len(ws.tabs), from+maxTabs); k++ {
					v := ws.tabs[k]
					left := (k - from) * 128
					if v == t {
						c.box(left, 0, 128, 32, 0, c.active)
					}
					c.led(left+14, 16, c.up, v.online())
					width := 98
					if v.info.Session.Production {
						width -= 45
						c.box(left+82, 6, 41, 20, 4, c.prod)
						c.small(left+86, 6, 36, 20, rgb(0xffffff), "PROD")
					}
					c.strong(left+25, 0, width, 32, fg, v.title())
					c.hit("tab"+v.info.ID, left, 0, 128, 32, summary(v.info.Session), func() {
						if v == t {
							c.terminalMenu(t)
						} else {
							c.selectTab(k)
						}
					})
				}
				x := 128*min(maxTabs, len(ws.tabs)) + 8
				desc := t.description()
				c.text(x, 0, edge-x-4, 32, fg, desc)
				c.hit(key+"details", x, 0, edge-x, 32, desc, func() { c.command("details") })
			} else {
				col := c.up
				if t.info.Error != "" {
					col = c.bad
				} else if t.unread {
					col = c.warn
				}
				c.led(15, 16, col, t.info.State == "open" || t.info.Error != "")
				start := 28
				_, casting := c.cast[t.info.ID]
				if s.Production || casting {
					text := "PROD"
					color := c.prod
					if !s.Production {
						text = "ALL"
						color = c.castMarker
					}
					c.box(start, 6, 43, 20, 4, color)
					c.small(start+5, 6, 39, 20, rgb(0xffffff), text)
					start += 49
				}
				width := min(max(58, textWidth(t.title())+12), max(1, edge-start-20))
				c.strong(start, 0, width, 32, fg, t.title())
				desc := t.description()
				c.text(start+width+3, 0, edge-start-width-6, 32, fg, desc)
				c.hit(key+"title", 0, 0, edge, 32, desc, func() {
					if focus {
						c.terminalMenu(t)
					} else {
						c.selectTab(i)
					}
				})
			}
			bg, _, _ := t.colors()
			c.box(0, 32, ww, hh-32, 0, bg)
			c.area(9, 39, ww-16, hh-44, func(c canvas) { c.terminal(t, i) })
			if t.info.State != "open" && t.info.State != "new" || model.FilesOnly(s.Protocol) {
				c.disconnected(t, ww, hh)
			}
		})
	}
}

func (t *tab) description() string {
	s := t.info.Session
	desc := first(t.info.Endpoint, summary(s))
	if s.Protocol == "local" {
		desc = "local " + summary(s)
	}
	if t.info.Private {
		desc = "Private   ·   " + desc
	}
	if t.info.Pending != nil {
		desc = "Pending changes   ·   " + desc
	}
	if t.info.Logging != "" {
		desc = "Logging   ·   " + desc
	}
	if t.info.Recording {
		desc = "Recording   ·   " + desc
	}
	return desc
}

func (c canvas) disconnected(t *tab, w, h int) {
	id := t.info.ID
	label := "Connect"
	fn := t.start
	status := first(t.info.Error, t.info.Status, "Disconnected")
	switch t.info.State {
	case "connecting":
		label = "Stop"
		fn = func() { go c.a.Disconnect(id) }
		status = first(t.info.Status, "Connecting…")
	case "open":
		label = "Files"
		fn = func() { c.files(t, "") }
		status = t.title()
	}
	bw := min(w-20, 530)
	left := (w - bw) / 2
	c.plate(left, h-70, bw, 58, c.side, false)
	c.text(left+10, h-70, bw-145, 58, c.fg, status)
	c.hit("status"+id, left, h-70, bw-140, 58, status, func() { c.info(t.title(), status) })
	c.tool("config"+id, left+bw-138, h-57, 32, "gear", "Session settings", false, func() { c.session(t.info.Session) })
	c.button("connect"+id, left+bw-103, h-57, 92, 32, "", strings.TrimSpace(label), "", true, fn)
}
