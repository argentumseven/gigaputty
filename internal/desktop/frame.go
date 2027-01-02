package desktop

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	"gioui.org/font"
	"gioui.org/io/pointer"
	"gioui.org/op"

	"github.com/argentumseven/gigaputty/internal/model"
)

// wall is what lies behind the parts of the window.
func (c canvas) wall() {
	w, h := c.width(), c.height()
	c.box(0, 0, w, h, 0, c.backdrop)
	texture := blend(c.backdrop, c.fg, .08)
	switch c.texture {
	case "grid":
		for i := 0; i < w; i += 20 {
			c.box(i, 0, 1, h, 0, texture)
		}
		for i := 0; i < h; i += 20 {
			c.box(0, i, w, 1, 0, texture)
		}
	case "scan":
		for i := 0; i < h; i += 3 {
			c.box(0, i, w, 1, 0, texture)
		}
	case "dots":
		c.drawDots(blend(c.backdrop, c.fg, .09))
	}
}

// draw puts the parts of the window in their places.
func (c canvas) draw() {
	w, h, gap := c.width(), c.height(), c.between
	c.wall()
	c.plate(gap, gap, w-2*gap, 47, c.bar, false)
	c.area(gap, gap, w-2*gap, 47, func(c canvas) { c.topbar() })

	const foot = 29
	top := 2*gap + 47
	bottom := h - gap - foot - gap
	if c.comparing() {
		c.compareWorkspace(gap, top, w-2*gap, bottom-top)
		c.plate(gap, h-gap-foot, w-2*gap, foot, c.bar, false)
		c.area(gap, h-gap-foot, w-2*gap, foot, func(c canvas) { c.footer() })
		return
	}
	if n := c.resultsHeight(); n > 0 {
		c.plate(gap, bottom-n, w-2*gap, n, c.bar, false)
		c.area(gap, bottom-n, w-2*gap, n, func(c canvas) { c.results() })
		bottom -= n + gap
	}
	left, right := gap, w-gap
	side := min(c.sideWidth, max(150, w/2-120))
	// In a small window the list makes room for a pane, until that is closed.
	c.UI.squeezed = !c.hideSide && c.paneFor(c.pane) != nil && w-side-240-40-5*gap < 280
	if c.hideSide || c.squeezed {
		c.reveal("reveal", left, top, 16, bottom-top, "Show the session list", c.toggleSide)
		left += 16 + gap
	} else {
		c.plate(left, top, side, bottom-top, c.side, false)
		c.area(left, top, side, bottom-top, func(c canvas) { c.sidebar() })
		left += side
		c.grab("side", left, top, gap, bottom-top, "Drag to change the width, double click for the usual one", c.sideWidth, 1, 170, 520, func(n int) { c.sideWidth = n }, 214)
		left += gap
	}
	// The tools at the right edge.
	const rail = 40
	c.plate(right-rail, top, rail, bottom-top, c.side, false)
	c.rail(right-rail, top, bottom-top)
	right -= rail + gap
	if c.pane != "history" {
		c.dropHistory()
	}
	if pane := c.paneFor(c.pane); pane != nil {
		width := min(max(c.paneWidth, paneLeast[c.pane]), max(240, (right-left)/2))
		c.plate(right-width, top, width, bottom-top, c.side, false)
		c.area(right-width, top, width, bottom-top, pane)
		right -= width
		c.grab("pane", right-gap, top, gap, bottom-top, "Drag to change the width", c.paneWidth, -1, 240, 760, func(n int) { c.paneWidth = n }, 320)
		right -= gap
	}
	if c.hideBar {
		c.reveal("revealbar", left, bottom-21, right-left, 21, "", c.toggleBar)
		bottom -= 21 + gap
	} else if n := c.barHeight(right - left); n > 0 {
		c.plate(left, bottom-n, right-left, n, c.side, c.barUnlocked)
		c.area(left, bottom-n, right-left, n, func(c canvas) { c.ribbon() })
		bottom -= n + gap
	}
	c.stage = image.Rect(left, top, right, bottom)
	c.tiles(left, top, right-left, bottom-top)
	c.plate(gap, h-gap-foot, w-2*gap, foot, c.bar, false)
	c.area(gap, h-gap-foot, w-2*gap, foot, func(c canvas) { c.footer() })
	c.carried()
}

// paneLeast are the panes that need more room than others.
var paneLeast = map[string]int{"history": 380, "servers": 380, "files": 460}

// reveal is the edge of something that is hidden, to bring it back.
func (c canvas) reveal(id string, x, y, w, h int, tip string, fn func()) {
	over := c.hit(id, x, y, w, h, tip, fn)
	c.plate(x, y, w, h, c.side, false)
	fg := c.sub
	if over {
		c.box(x, y, w, h, c.radius, c.hover)
		fg = c.fg
	}
	if w > h {
		const name = "Show the button bar"
		tw, _ := c.measure(name, 12, false, 0)
		c.icon("chevu", x+(w-tw-18)/2, y+5, 11, fg)
		c.small(x+(w-tw-18)/2+18, y, tw+4, h, fg, name)
	} else {
		c.icon("chevr", x+3, y+(h-11)/2, 11, fg)
	}
}

// grab is the space between two parts, which changes their size.
func (c canvas) grab(id string, x, y, w, h int, tip string, now, sign, least, most int, set func(int), usual int) {
	id = "grab-" + id
	a := c.buttons[id]
	if w < 6 { // a theme can have no room there
		x, w = x-(6-w)/2, 6
	}
	over := c.touch(id, x-1, y, w+2, h, tip, touch{
		cursor: pointer.CursorColResize,
		drag: func() {
			if a := c.buttons[id]; a != nil {
				if c.grabFrom != a.from {
					c.grabFrom, c.grabSize = a.from, now
				}
				set(min(most, max(least, c.grabSize+sign*(c.mouse.X-a.from.X))))
			}
		},
		drop:   func(bool) { c.grabFrom = image.Point{}; c.saveLook() },
		double: func() { set(usual); c.saveLook() },
	})
	if over || a != nil && a.drag {
		c.box(x+w/2-1, y+h/2-18, 3, 36, 1, c.accent)
	}
}

func (c canvas) rail(x, y, h int) {
	type tool struct{ id, icon, tip, pane string }
	list := []tool{
		{"highlighting", "eye", "Highlighting", "eye"}, {"history", "history", "Command history", "history"}, {"files", "files", "Files", "files"}, {"servers", "server", "Servers on this computer", "servers"},
		{"scripts", "script", "Scripts", ""}, {"automation", "link", "Automation", ""}, {"buttons", "edit", "Buttons and macros", ""},
	}
	at := y + 6
	for _, t := range list {
		if !c.showTool(t.id) {
			continue
		}
		c.tool("rail-"+t.id, x+4, at, 32, t.icon, joined(t.tip, c.keysFor(t.id)), t.pane != "" && t.pane == c.pane, func() { c.command(t.id) })
		at += 36
	}
	c.tool("rail-settings", x+4, y+h-38, 32, "gear", joined("Settings", c.keysFor("settings")), false, func() { c.command("settings") })
}

// joined puts a shortcut behind the text of a tip.
func joined(tip, keys string) string {
	if keys == "" {
		return tip
	}
	return tip + "   " + keys
}

func (u *UI) toggleBar() { u.hideBar = !u.hideBar; u.saveLook() }
func (u *UI) toggleSide() {
	if u.squeezed {
		u.pane = ""
		return
	}
	u.hideSide = !u.hideSide
	u.saveLook()
}

// newMenu is what can be opened. A session gets a tile of its own.
func (u *UI) newMenu(inTile bool) {
	side := ""
	var items []entry
	if inTile {
		items = append(items, u.item("new-tab"), u.item("split-right"), u.item("split-below"))
	} else {
		items = append(items, u.item("open"), u.item("new-session"))
	}
	if len(u.state.Shells) > 0 {
		items = append(items, ruleLine, heading("On this computer"))
		for i, s := range u.state.Shells {
			items = append(items, entry{name: s.Name, icon: "script", keys: firstIf(i == 0, u.keysFor("local-shell"), ""), run: func() { u.startShell(s.Name, side, false) }})
		}
		items = append(items, entry{name: commandByID["admin-shell"].name, icon: "shield", run: func() { u.adminShell(side) }})
	}
	if recent := u.recents(); len(recent) > 0 {
		items = append(items, ruleLine, heading("Recent"))
		for _, s := range recent[:min(7, len(recent))] {
			e := entry{name: first(s.Name, s.Host), icon: "server", run: func() { u.launchAt(s, false, side) }}
			if s.ID != "" {
				e.note = summary(s)
			} else {
				e.name = called(s)
			}
			items = append(items, e)
		}
	}
	items = append(items, ruleLine)
	if inTile {
		items = append(items, u.item("duplicate"), u.item("new-session"))
	} else {
		items = append(items, u.item("new-space"), u.item("import"))
	}
	u.openMenu(items...)
}

var drawings = []struct{ how, icon, tip string }{
	{"full", "layout-full", "One tile, the others wait in the bar above"}, {"cols", "layout-cols", "Columns"}, {"left", "layout-left", "One beside the others"}, {"main", "layout-main", "One over the others"}, {"grid", "layout-grid", "Grid"},
}

// arrange lays out the tiles of the workspace, one for each session. Those that
// would get too small wait in the bar above.
func (u *UI) arrange(how string) {
	w := u.ws()
	if how == "full" {
		u.fill()
		return
	}
	u.lay(w, w.inOrder(), how, smallest)
	u.selectTab(w.focus)
}

func (c canvas) topbar() {
	w := c.width()
	c.push("new", btn{pri: true, tip: "Open a session, a shell or a workspace"}, 9, 8, 80, 31, func() { c.newMenu(false) }, false)
	c.icon("plus", 20, 17, 13, c.onAccent)
	c.strong(39, 8, 32, 31, c.onAccent, "New")
	c.icon("chev", 70, 18, 10, c.onAccent)
	c.box(98, 12, 1, 23, 0, c.border)
	right := w - 9

	// Light and dark
	const mode = 146
	c.outline(right-mode, 8, mode, 31, min(c.radius, 9), c.base, c.border)
	for i, name := range []string{"Light", "Dark"} {
		x := right - mode + 3 + i*70
		on := (i == 0) == c.light()
		fg := c.sub
		if c.hit("mode"+name, x, 11, 70, 25, "", func() { c.setLight(i == 0) }) {
			fg = c.fg
		}
		if on {
			c.gradient(x, 11, 70, 25, min(c.radius, 7), c.primary)
			fg = c.onAccent
		}
		c.icon(firstIf(i == 0, "sun", "moon"), x+11, 16, 15, fg)
		c.text(x+31, 11, 37, 25, fg, name)
	}
	right -= mode + 8
	if w > 725 {
		c.push("theme", btn{tip: "Window theme"}, right-104, 8, 104, 31, c.themes, false)
		for i, col := range []ink{c.backdrop, c.accent, c.fg} {
			c.dot(right-88+i*8, 23, 7, blend(c.border, c.fg, .2))
			c.dot(right-88+i*8, 23, 6, col)
		}
		c.text(right-60, 8, 42, 31, c.fg, "Theme")
		c.icon("chev", right-20, 18, 10, c.sub)
		right -= 112
	}
	ws := c.ws()
	if c.comparing() && w > 760 {
		right -= 161
		c.push("compare-return", btn{icon: "left", name: "Back to workspace", tip: joined("Restore the terminal layout", c.keysFor("compare"))}, right, 8, 161, 31, c.hideCompare, false)
		right -= 8
	} else if w > 760 {
		now := ws.picture()
		c.outline(right-161, 8, 161, 31, min(c.radius, 9), c.base, c.border)
		for i, v := range drawings {
			x := right - 158 + i*31
			fg := c.sub
			if c.hit("layout"+v.how, x, 11, 31, 25, v.tip, func() { c.arrange(v.how) }) {
				fg = c.fg
			}
			if v.how == now {
				c.gradient(x, 11, 31, 25, min(c.radius, 7), c.primary)
				fg = c.onAccent
			}
			c.icon(v.icon, x+7, 15, 17, fg)
		}
		right -= 169
	}
	{
		label, icon, tone := "Profile unencrypted", "unlock", c.warn
		tip := "Profile unencrypted. Usernames, buttons, scripts and logs are readable on disk. Open Profile security."
		if c.profileKey.HasPassphrase() {
			label, icon, tone = "Profile encrypted", "shield", c.up
			tip = "Profile encrypted. Automatic lock is off."
			if n := c.state.Settings.VaultLockMin; n > 0 {
				tip = "Profile encrypted. Signs out after " + plural(n, "one minute", "minutes") + " of inactivity."
			}
			tip += "\nOpen Profile security to lock now or change the timeout."
			if c.profileKey.Portable() {
				label = "Portable · Encrypted"
				tip = "Portable · " + c.profileKey.PortableID() + " · " + tip
			}
			if c.security.Strict() {
				label = "STIG hardening"
				tip = "Encrypted profile. Manual lock or 10 minutes without input ends all sessions."
			}
		} else if c.profileKey.Temporary() {
			label, tip = "Temporary workspace", "Encrypted workspace. Its key is discarded when the app closes."
		} else if c.profileKey.Automatic() {
			label, tip = "No passphrase", "Storage encrypted. Anyone who selects this user can sign in. Open Profile security to add a passphrase."
			if n := c.state.Settings.VaultLockMin; n > 0 {
				tip += "\nSigns out after " + plural(n, "one minute", "minutes") + " of inactivity."
			}
		}
		if c.userRoot != "" && c.profileKey.UserName() != "" {
			name := c.profileKey.UserName()
			tip = name + " · " + tip
			if c.profileKey.Automatic() {
				label = "Insecure"
			}
			if tw, _ := c.measure(name+" · "+label, 12, false, 0); right-107 >= tw+330 {
				label = name + " · " + label
			}
		}
		tw, _ := c.measure(label, 12, false, 0)
		wide := right-107 >= tw+330
		width := firstInt(wide, tw+41, 31)
		right -= width
		bg := blend(c.base, tone, .09)
		border := blend(c.border, tone, .25)
		if c.hit("profile-security", right, 8, width, 31, tip, func() { c.settings("Profile security") }) {
			bg = blend(c.base, tone, .17)
			border = tone
		}
		c.outline(right, 8, width, 31, min(c.radius, 9), bg, border)
		col := legibleOn(tone, bg, c.fg)
		c.icon(icon, right+6, 14, 19, col)
		if icon == "shield" {
			c.icon("check", right+11, 19, 9, col)
		}
		if wide {
			c.small(right+30, 8, tw+4, 31, c.fg, label)
		}
		right -= 8
	}
	// Compare is a workspace switch. Keep it at a fixed position, even
	// when the current workspace has enough tabs to overflow.
	start := 107
	bw := firstInt(right >= 378, 100, 32)
	c.push("compare", btn{icon: "split", name: firstIf(bw > 40, "Compare", ""), pri: c.comparing(), tip: joined("Show or hide Compare", c.keysFor("compare"))}, start, 8, bw, 31, c.toggleCompare, false)
	if !c.comparing() && c.comparison != nil && c.comparison.populated() {
		c.dot(start+bw-4, 9, 4, c.accent)
	}
	start += bw + 7
	if right-start > 265 {
		wide := right-start > 464
		width := firstInt(wide, 122, 31)
		right -= width + 8
		c.push("compare-files", btn{icon: "files", name: firstIf(wide, "Compare files", ""), tip: "Compare one or two local files"}, right, 8, width, 31, func() { c.compareFiles(-1) }, false)
	}
	if right-start >= 103 {
		c.workspaces(start, right)
	} else if c.comparing() {
		c.tool("compare-return-small", start, 8, 31, "left", "Back to workspace", false, c.hideCompare)
	} else {
		c.tool("space-add", start, 8, 31, "plus", "New workspace", false, func() { c.addSpace() })
	}
}

// picture is the button of the toolbar that shows what the tiles look like.
func (w *space) picture() string {
	switch {
	case w.root == nil:
		return ""
	case w.full || len(w.wait) > 0 && w.root.dir == "":
		return "full"
	}
	return w.root.arrangement()
}

// workspaces lists them from x to right. When they do not fit, those around
// the one on screen stay and a menu has all.
func (c canvas) workspaces(x, right int) {
	const plus = 32
	widths := make([]int, len(c.spaces))
	total := 0
	for i, s := range c.spaces {
		tw, _ := c.measureFont(s.name, 13, "", 0)
		widths[i] = min(190, tw+30)
		if s.root != nil || len(c.spaces) > 1 {
			widths[i] += 18
		}
		total += widths[i] + 4
	}
	from, to := 0, len(c.spaces)
	room := right - x - plus
	if total > room {
		room -= 30
		from, to = c.space, c.space+1
		used := widths[c.space] + 4
		for {
			switch {
			case to < len(widths) && used+widths[to]+4 <= room:
				used += widths[to] + 4
				to++
				continue
			case from > 0 && used+widths[from-1]+4 <= room:
				from--
				used += widths[from] + 4
				continue
			}
			break
		}
		hidden := slices.ContainsFunc(slices.Concat(c.spaces[:from], c.spaces[to:]), func(s *space) bool { return slices.ContainsFunc(s.all(), (*tab).calls) })
		c.rest("spaces-all", right-plus-26, 11, 26, "All workspaces", hidden, func() {
			var items []entry
			for i, s := range c.spaces {
				items = append(items, entry{name: s.name, kind: 't', on: i == c.space, keys: firstIf(i < 9, c.keysFor("space-"+digits(i+1)), ""), note: callNote(s.all()...), run: func() { c.showSpace(i) }})
			}
			c.openMenu(items...)
		})
	}
	for i := from; i < to; i++ {
		s, w := c.spaces[i], min(widths[i], max(40, room))
		on := i == c.space && !c.comparing()
		closes := s.root != nil || len(c.spaces) > 1
		id := "space" + digits(i)
		var tip string
		if i < 9 {
			tip = c.keysFor("space-" + digits(i+1))
		}
		over := c.touch(id, x, 9, w-firstInt(closes, 22, 0), 30, tip, touch{click: func() { c.showSpace(i) }, double: func() { c.renameSpace(s) }, menu: func() { c.spaceMenu(s) }, middle: func() { c.closeSpace(s) }})
		if d := c.UI.carry; d != nil && d.tab != nil && !on && c.mouse.In(image.Rect(c.ox+x, c.oy, c.ox+x+w, c.oy+47)) {
			c.outline(x, 9, w, 30, min(c.radius, 7), c.active, c.accent)
			d.space = s
		} else if on {
			c.outline(x, 9, w, 30, min(c.radius, 7), c.active, blend(c.active, c.fg, .12))
		} else if over {
			c.box(x, 9, w, 30, min(c.radius, 7), c.hover)
		}
		at, fg, calls := x+14, c.sub, false
		if on {
			fg = c.fg
		} else if slices.ContainsFunc(s.all(), (*tab).calls) {
			c.box(x, 9, w, 30, min(c.radius, 7), c.warn)
			fg, calls = inkOn(c.warn), true
		} else if slices.ContainsFunc(s.all(), func(t *tab) bool { return t.alert }) {
			c.dot(at+2, 24, 4, c.warn)
			at += 12
		}
		c.strong(at, 9, x+w-at-firstInt(closes, 24, 8), 30, fg, s.name)
		if closes {
			if calls {
				c.toolOn(id+"x", x+w-23, 15, 18, "x", "Close "+s.name, fg, func() { c.closeSpace(s) })
			} else {
				c.tool(id+"x", x+w-23, 15, 18, "x", "Close "+s.name, false, func() { c.closeSpace(s) })
			}
		}
		x += w + 4
	}
	at := x + 2
	if to-from < len(c.spaces) {
		at = right - plus + 4
	}
	c.tool("space-add", at, 11, 26, "plus", joined("New workspace", c.keysFor("new-space")), false, func() { c.addSpace() })
}

func (c canvas) footer() {
	w := c.width()
	x := 4
	const h = 29
	// piece draws something at x and goes on behind it.
	piece := func(id, icon, name, tip string, fg ink, fn func(), menu ...func()) {
		tw, _ := c.measure(name, 12, false, 0)
		pw := tw + 14
		if icon != "" {
			pw += 19
		}
		if x+pw > w {
			return
		}
		more := touch{click: fn}
		if len(menu) > 0 {
			more.menu = menu[0]
		}
		if fn != nil && c.touch("foot-"+id, x, 3, pw, h-6, tip, more) {
			c.box(x, 3, pw, h-6, min(c.radius, 5), c.hover)
			fg = c.fg
		}
		at := x + 7
		if icon != "" {
			c.icon(icon, at, 8, 13, fg)
			at += 19
		}
		c.small(at, 0, tw+3, h, fg, name)
		x += pw + 2
	}
	state := func(on bool) ink {
		if on {
			return c.fg
		}
		return c.sub
	}
	if c.comparing() {
		piece("back", "left", "Return to workspace", c.keysFor("compare"), c.fg, c.hideCompare)
	} else {
		piece("side", "folder", "Sessions", joined(firstIf(c.hideSide || c.squeezed, "Show", "Hide")+" the session list", c.keysFor("sidebar")), state(!c.hideSide && !c.squeezed), c.toggleSide)
		piece("bar", "script", "Buttons", firstIf(c.hideBar, "Show", "Hide")+" the button bar", state(!c.hideBar), c.toggleBar)
		colors, tip := "Highlighting", joined(firstIf(c.pane == "eye", "Hide", "Show")+" the highlighting pane", c.keysFor("highlighting"))+"\nRight click to turn it on or off"
		if t := c.current(); c.colorless() {
			colors = "Highlighting is off"
		} else if t != nil && t.colorMode() == "off" {
			colors = "Highlighting is off here"
		} else if id := t.topSet(); id != "" && t.stack()[0].Off {
			colors = "Highlighting is off for this system"
		}
		piece("eye", "eye", colors, tip, state(c.pane == "eye"), func() { c.togglePane("eye") }, c.colorsMenu)
	}
	c.box(x+4, 7, 1, 15, 0, c.border)
	x += 11
	up, logs := 0, 0
	for _, t := range c.tabs {
		if t.info.State == "open" {
			up++
		}
		if t.info.Logging != "" {
			logs++
		}
	}
	if up > 0 {
		c.dot(x+6, 14, 3, c.up)
		x += 9
	}
	piece("up", "", digits(up)+" connected", "", c.sub, nil)
	if !c.comparing() && len(c.cast) == 0 {
		if t := c.current(); c.canCapture(t) {
			piece("capture", "split", c.captureName(), "Use the selection or last output", c.accent, c.captureCurrent)
		}
		if c.comparison != nil && c.comparison.populated() {
			piece("clear-comparison", "x", "Clear comparison", "Discard comparison snapshots and undo", c.sub, c.clearCompare)
		}
	}
	if n := len(c.cast); n > 0 {
		name := fmt.Sprintf("Typing into %d sessions. Stop", n)
		tw, _ := c.measureFont(name, 12, "", 0)
		over := c.hit("foot-cast", x+4, 4, tw+22, h-8, "Escape stops it as well", func() { c.cast = nil })
		c.box(x+4, 4, tw+22, h-8, 4, blend(c.castMarker, rgb(0xffffff), firstFloat(over, .12, 0)))
		c.label(x+14, 0, tw+10, h, 12, inkOn(c.castMarker), name, font.Medium)
		x += tw + 32
	}
	for _, t := range c.tabsInOrder() {
		if t.info.Recording {
			c.dot(x+7, 14, 3, c.palette.bad)
			x += 9
			piece("rec"+t.info.ID, "", "Recording "+t.title()+". Stop", "Makes a button of what you typed", c.fg, func() { c.record(t) })
		}
	}
	if logs > 0 {
		piece("logs", "", "Logging "+digits(logs), "", c.sub, nil)
	}
	for _, j := range c.running() {
		name := j.Name
		switch {
		case j.Kind == "paste" && j.Size > 0:
			to := ""
			if t := c.tabs[j.Tab]; t != nil {
				to = " into " + t.title()
			}
			name = fmt.Sprintf("Pasting%s, line %d of %d", to, min(j.Done+1, j.Size), j.Size)
			if strings.HasPrefix(j.File, "waiting") {
				name += ", " + j.File
			}
		case j.Size > 0:
			name += fmt.Sprintf("  %d %%", j.Done*100/j.Size)
		}
		c.dot(x+7, 14, 3, c.warn)
		x += 9
		piece("job"+j.ID, "", name, j.File, c.sub, nil)
		x -= 6
		piece("stop"+j.ID, "", "Stop", "", c.fg, func() { c.a.StopJob(j.ID) })
	}
	// Hints fill what is left, the most useful at the right edge.
	edge := w - 6
	if c.comparing() {
		if c.comparison.ready() && x+390 < w {
			c.small(w-390, 0, 380, h, c.sub, "Click a line number to ignore it   ·   Right-click for both sides")
		}
		return
	}
	for _, id := range []string{"palette", "open", "find", "broadcast", "fill"} {
		cmd := commandByID[id]
		keys := c.keysFor(id)
		if keys == "" {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(cmd.name, "…"))
		if id == "fill" {
			name = "fill the workspace"
		}
		kw, _ := c.measure(keys, 12, false, 0)
		nw, _ := c.measure(name, 12, false, 0)
		pw := kw + nw + 21
		if edge-pw < x+24 {
			break
		}
		edge -= pw
		fg, sub := c.fg, c.sub
		if !c.usable(cmd) {
			fg, sub = blend(c.panel, fg, .5), blend(c.panel, sub, .6)
		} else if c.hit("hint-"+id, edge, 3, pw, h-6, "", func() { c.command(id) }) {
			c.box(edge, 3, pw, h-6, min(c.radius, 5), c.hover)
			sub = c.fg
		}
		c.small(edge+7, 0, kw+2, h, fg, keys)
		c.small(edge+13+kw, 0, nw+2, h, sub, name)
	}
}

func (u *UI) tabsInOrder() []*tab {
	var out []*tab
	for _, w := range u.spaces {
		for _, t := range w.all() {
			if !t.blank {
				out = append(out, t)
			}
		}
	}
	return out
}

// running are the jobs that go on, without those of a broadcast, which has its
// own list.
func (u *UI) running() []job {
	var out []job
	for _, j := range u.jobs {
		if j.State == "running" && !slices.ContainsFunc(u.deliveries, func(d *delivery) bool { return d.key == j.Operation && d.key != "" }) {
			out = append(out, j)
		}
	}
	slices.SortFunc(out, func(a, b job) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// messages lie over the lower corner of the terminals, never over buttons.
func (c canvas) messages() {
	now := c.gtx.Now
	list := c.toasts[:0]
	for _, n := range c.toasts {
		if n.late { // its time begins when it can be read
			n.late, n.till = false, now.Add(n.till.Sub(n.made))
		}
		if now.Before(n.till) {
			list = append(list, n)
			c.gtx.Execute(op.InvalidateCmd{At: n.till})
		}
	}
	c.UI.toasts = list
	right, y := c.stage.Max.X-12, c.stage.Max.Y-12
	for i := len(list) - 1; i >= 0; i-- {
		n := list[i]
		if n.inFooter {
			continue
		}
		width := min(460, max(200, right-c.stage.Min.X-24))
		tw, th := c.measure(n.text, 13, false, width-46)
		w, h := tw+48, max(th, 19)+20
		aw := 0
		if n.act != "" {
			aw = c.textW(n.act) + 22
			w += aw + 6
		}
		x := right - w
		y -= h
		for i := range 6 {
			c.box(x-i*2, y+5-i, w+i*4, h+i*3, c.radius+i*2, ink{A: 24})
		}
		gone := func() { c.UI.toasts = slices.DeleteFunc(c.UI.toasts, func(o note) bool { return o.text == n.text }) }
		over := c.hit("toast"+n.text, x, y, w, h, "", func() {
			gone()
		})
		bg := c.panel
		if over {
			bg = c.hover
		}
		c.outline(x-1, y-1, w+2, h+2, min(c.radius, 9)+1, bg, c.edgeLine())
		col := c.accent
		if n.bad {
			col = c.palette.bad
		}
		c.dot(x+17, y+h/2, 4, col)
		c.para(x+31, y+10, tw+6, 13, c.fg, n.text, false)
		if n.act != "" {
			ax := x + w - aw - 8
			on := c.hit("act"+n.text, ax, y+h/2-13, aw, 26, "", func() { gone(); n.run() })
			c.outline(ax, y+h/2-13, aw, 26, min(c.radius, 6), firstInk(on, c.active, bg), c.border)
			c.label(ax+11, y+h/2-13, aw-20, 26, 13, c.accent, n.act, font.Medium)
		}
		y -= 8
	}
}

func (u *UI) setLight(light bool) {
	u.set(func(s *model.Settings) { s.Appearance = firstIf(light, "light", "dark") })
}

func since(ms int64) string {
	if ms == 0 {
		return ""
	}
	return when(time.UnixMilli(ms))
}
