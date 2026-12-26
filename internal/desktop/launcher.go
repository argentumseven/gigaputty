package desktop

import (
	"strings"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/argentumseven/gigaputty/internal/model"
)

func (u *UI) openFromLauncher(s model.Session) {
	if d := u.top(); d != nil && d.quick {
		placement := u.placement
		u.finish(d)
		switch placement {
		case 1:
			u.arrange("")
		case 2:
			u.arrange("row")
		case 3:
			u.arrange("col")
		case 4:
			u.addSpace()
		}
	}
	u.launch(s, u.private)
}

func (c canvas) launcher() {
	w, h := c.width(), c.height()
	ww := min(596, w-42)
	x, y := (w-ww)/2, max(3, (h-181)/2)
	protocol := 128
	if ww < 430 {
		protocol = 74
	}
	c.outline(x, y, protocol, 33, c.radius, c.base, c.border)
	c.text(x+11, y, protocol-28, 33, c.fg, strings.ToUpper(c.proto))
	c.icon("chev", x+protocol-22, y+11, 11, c.sub)
	c.hit("proto", x, y, protocol, 33, "Protocol", func() {
		c.pick("Protocol", protocols, func(p string) {
			switch p {
			case "serial":
				c.serial()
			case "local":
				c.shells()
			default:
				c.proto = p
				c.wants(&c.quick)
			}
		})
	})
	hint := "user@host or host"
	if port := model.DefaultPort(c.proto); port > 0 {
		hint += ":" + digits(port)
	} else {
		hint += ":port"
	}
	c.input(&c.quick, x+protocol+7, y, ww-protocol-88, 33, hint, "", c.connect)
	var launch func()
	if strings.TrimSpace(c.quick.Text()) != "" {
		launch = c.connect
	}
	c.button("launch", x+ww-74, y, 74, 33, "", "Connect", "Enter", true, launch)
	c.hit("private", x, y+37, ww, 28, "Exclude from history, logs and restore", func() { c.private = !c.private })
	col := c.border
	dx := 0
	if c.private {
		col = c.primary.top
		dx = 14
	}
	c.box(x, y+42, 32, 18, 9, col)
	c.dot(x+9+dx, y+51, 7, rgb(0xffffff))
	c.text(x+42, y+38, ww-43, 25, c.fg, "Private session · skip history, logs and restore")
	if len(c.state.Shells) > 0 {
		c.small(x+2, y+77, ww-5, 23, c.sub, "On this computer")
		pos := x
		for i, s := range c.state.Shells {
			sw := min(157, textWidth(s.Name)+43)
			if pos+sw > x+ww-42 && i < len(c.state.Shells)-1 || pos+sw > x+ww {
				c.button("shells", pos, y+105, 38, 29, "more", "", "Local shells", false, c.shells)
				break
			}
			c.button("shell"+digits(i), pos, y+105, sw, 29, "script", s.Name, s.Command, false, func() { c.local(s) })
			pos += sw + 7
		}
	}
	if ww >= 270 {
		c.button("session", x, y+152, 128, 29, "plus", "New session…", "", false, func() { c.session(model.Session{Protocol: c.proto}) })
		c.button("homeimport", x+135, y+152, 148, 29, "folder", "Import sessions…", "", false, c.importDialog)
	} else {
		c.button("session", x, y+152, ww, 29, "plus", "New session…", "", false, func() { c.session(model.Session{Protocol: c.proto}) })
	}
}

func (c canvas) shade() {
	c.box(0, 0, c.width(), c.height(), 0, ink{A: 84})
}

func (c canvas) quickDialog(d *dialog) {
	c.shade()
	if c.focus == d {
		c.focus = &c.quick
	}
	w := min(660, c.width()-34)
	x, y := (c.width()-w)/2, min(77, c.height()/10)
	c.plate(x, y, w, 269, c.side, false)
	c.area(x, y, w, 217, func(c canvas) { c.launcher() })
	c.box(x, y+217, w, 1, 0, c.border)
	c.text(x+22, y+218, 50, 51, c.sub, "Opens")
	c.outline(x+69, y+228, 459, 31, c.radius, c.base, c.border)
	xx := x + 72
	for i, s := range []string{"Where there is room", "As a tab", "To the right", "Below", "New workspace"} {
		width := []int{137, 64, 89, 54, 108}[i]
		fg := c.sub
		if c.hit("placement"+digits(i), xx, y+231, width, 25, s, func() { c.placement = i }) {
			fg = c.fg
		}
		if i == c.placement {
			c.gradient(xx, y+231, width, 25, c.radius, c.primary)
			fg = c.onAccent
		}
		c.text(xx+9, y+231, width-10, 25, fg, s)
		xx += width
	}
	c.tool("quickclose", x+w-38, y+230, 26, "x", "Close · Esc", false, c.cancel)
}

func (c canvas) commandDialog(d *dialog) {
	c.shade()
	w := min(660, c.width()-34)
	x, y := (c.width()-w)/2, min(77, c.height()/10)
	q := strings.TrimSpace(d.query.Text())
	if q != d.previous {
		d.previous = q
		d.list.Position = layout.Position{}
		d.cursor = 0
	}
	var fields []*field
	for _, v := range d.fields {
		if matches(v.label+" "+v.detail, q) {
			fields = append(fields, v)
		}
	}
	height := min(min(602, c.height()-y-32), max(92, 59+len(fields)*32))
	c.plate(x, y, w, height, c.side, false)
	c.icon("search", x+14, y+15, 16, c.fg)
	c.area(x+40, y+6, w-75, 35, func(c canvas) {
		for {
			e, ok := d.query.Update(c.gtx)
			if !ok {
				break
			}
			if _, ok := e.(widget.SubmitEvent); ok {
				c.later(func() {
					if c.top() != d {
						return
					}
					query := strings.TrimSpace(d.query.Text())
					n := d.cursor
					if query != q {
						n = 0
					}
					for _, f := range d.fields {
						if matches(f.label+" "+f.detail, query) {
							if n == 0 {
								f.click()
								return
							}
							n--
						}
					}
				})
			}
		}
		ed := material.Editor(c.theme, d.query, "Connect, run or find")
		ed.Font = font.Font{Typeface: c.uiFont, Weight: font.Medium}
		ed.TextSize = 15
		ed.HintColor = c.sub
		ed.Color = c.fg
		ed.SelectionColor = c.active
		middle(c.gtx, ed.Layout)
	})
	c.box(x, y+46, w, 1, 0, c.border)
	if len(fields) == 0 {
		c.text(x+22, y+51, w-40, 32, c.sub, "No matches")
	}
	c.list(&d.list, x+6, y+53, w-12, height-59, len(fields), func(c canvas, i int) int {
		f := fields[i]
		id := tag(d, f)
		if c.hit(id, 0, 0, w-12, 32, f.label, f.click) || d.cursor == i {
			c.box(0, 0, w-12, 32, 6, c.active)
		}
		c.icon("right", 9, 10, 13, c.sub)
		group := "Sessions"
		switch f.icon {
		case "search", "copy", "paste", "trash", "commands", "broadcast", "history", "flash":
			group = "Terminal"
		case "settings", "shield", "lock", "palette", "tools", "server", "key", "globe", "file":
			group = "Tools"
		case "grid", "split", "list", "menu":
			group = "Workspace"
		}
		c.text(32, 0, w-201, 32, c.fg, f.label)
		left := 43 + textWidth(f.label)
		c.text(left, 0, max(0, w-left-160), 32, c.sub, group)
		lenDetail := min(148, textWidth(f.detail)+5)
		c.small(w-26-lenDetail, 0, lenDetail, 32, c.sub, f.detail)
		return 32
	})
}

func (c canvas) actions(t *tab) {
	w := c.width()
	b := c.barFor(t)
	if b == nil {
		return
	}
	bw := min(140, w/4)
	c.outline(9, 9, bw, 29, c.radius, c.base, c.border)
	c.strong(19, 9, bw-33, 29, c.fg, b.Name)
	c.icon("chev", bw-12, 18, 11, c.sub)
	c.hit("bars", 9, 9, bw, 29, "Choose bar · Alt+B", func() { c.bars(t) })
	left := bw + 19
	count := max(1, (w-left-121+6)/131)
	pages := max(1, (len(b.Buttons)+count-1)/count)
	t.page = min(pages-1, max(0, t.page))
	width := (w-left-121+6)/count - 6
	start := t.page * count
	for i, button := range b.Buttons[start:min(start+count, len(b.Buttons))] {
		x := left + i*(width+6)
		icon := ""
		if button.Action == "command" {
			icon = map[string]string{"open": "link", "connect": "again", "duplicate": "copy", "split-right": "right2", "split-below": "below2", "find": "search", "copy-all": "copy", "log": "note", "files": "files", "tunnels": "tunnel"}[button.Value]
		}
		if button.Action == "insert" {
			icon = "edit"
		}
		hint := first(button.Tooltip, button.Value)
		if button.Action == "insert" {
			hint = "Insert without Enter · " + button.Value
		}
		c.button("macro"+b.ID+digits(start+i), x, 9, width, 29, icon, button.Label, hint, false, func() {
			if c.barUnlocked {
				c.editBar(t)
				return
			}
			if t == &c.empty && button.Action != "command" && button.Action != "session" {
				c.toast("Connect first")
				return
			}
			c.press(t, button)
		})
		if button.Color != "" {
			col := hex(button.Color, c.accent)
			if button.Color == "warn" {
				col = c.warn
			}
			c.box(x+5, 15, 3, 17, 1, col)
		}
	}
	for i, step := range []int{-1, 1} {
		y := 9 + 15*i
		on := t.page+step >= 0 && t.page+step < pages
		over := c.hit("barpage"+digits(i), w-119, y, 26, 14, "Change page", func() {
			if on {
				t.page += step
			}
		})
		c.bevel(w-119, y, 26, 14, false, on && over)
		col := c.fg
		if !on {
			col = c.border
		}
		c.icon(firstIf(i == 0, "chevu", "chev"), w-111, y+2, 10, col)
	}
	c.text(w-87, 9, 30, 29, c.sub, digits(t.page+1)+"/"+digits(pages))
	c.tool("barlock", w-61, 10, 26, firstIf(c.barUnlocked, "unlock", "lock"), "Unlock to edit buttons", c.barUnlocked, func() { c.barUnlocked = !c.barUnlocked; c.saveLook() })
	c.tool("hidebar", w-32, 10, 26, "bottom", "Hide button bar", false, c.toggleBar)
}
