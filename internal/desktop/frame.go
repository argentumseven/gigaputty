package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gioui.org/op"

	"github.com/argentumseven/gigaputty/internal/model"
)

func (c canvas) draw() {
	w, h := c.width(), c.height()
	c.box(0, 0, w, h, 0, c.backdrop)
	// Only the gutters expose the perforations of the metal faceplate.
	side := min(c.sideWidth, w/3)
	if c.hideSide {
		side = 16
	}
	left, right, top, bottom := side+16, w-56, 63, h-100
	if c.hideBar {
		bottom += 26
	}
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
		col := blend(c.backdrop, c.fg, .09)
		for y := 4; y < h; y += 8 {
			for x := 4; x < w; x += 8 {
				if y < 8 || y > 55 && y < top || y > h-45 && y < h-8 || y > h-8 || x < 8 || x > w-8 || y >= top && y < h-45 && (x >= left-8 && x < left || x >= right && x < right+8 || y >= bottom && y < bottom+8) {
					c.dot(x, y, 1, col)
				}
			}
		}
	}
	c.plate(8, 8, w-16, 47, c.bar, false)
	c.area(8, 8, w-16, 47, func(c canvas) { c.topbar() })
	c.plate(8, top, side, h-108, c.side, false)
	if c.hideSide {
		c.icon("right", 10, (h-12)/2, 12, c.sub)
		c.hit("reveal", 8, top, side, h-108, "Show sessions", c.toggleSide)
	} else {
		c.area(8, top, side, h-108, func(c canvas) { c.sidebar() })
	}
	c.plate(w-48, top, 40, h-108, c.side, false)
	row := 0
	for _, tool := range []struct{ icon, label, id string }{
		{"eye", "Highlighting", "rules"}, {"history", "Command history", "history"}, {"files", "Files and transfers", "files"}, {"tunnel", "Tunnels", "tunnels"}, {"server", "File and syslog servers", "servers"}, {"script", "Scripts", "scripts"}, {"link", "Automation", "automation"}, {"edit", "Buttons and macros", "edit-bar"},
	} {
		if !c.showTool(tool.id) || (tool.id == "history" && c.preset == "admin") || (tool.id == "tunnels" && c.preset == "network") {
			continue
		}
		y := top + 6 + 35*row
		row++
		c.tool("rail-"+tool.id, w-44, y, 31, tool.icon, tool.label, false, func() {
			if tool.id == "edit-bar" && c.current() == nil {
				c.editBar(&c.empty)
				return
			}
			c.command(tool.id)
		})
	}
	c.tool("settings", w-44, h-82, 31, "gear", "Settings · Ctrl+,", false, c.settings)
	c.tiles(c.spaces[c.space], left, top, right-left, bottom-top)
	c.plate(left, bottom+8, right-left, h-bottom-53, c.side, false)
	if c.hideBar {
		c.hit("revealbar", left, bottom+8, right-left, 21, "Show button bar", c.toggleBar)
		c.small((left+right)/2-58, bottom+8, 150, 21, c.sub, "⌃  Show the button bar")
	} else {
		t := c.current()
		if t == nil {
			t = &c.empty
		}
		c.area(left, bottom+8, right-left, 47, func(c canvas) { c.actions(t) })
	}
	c.plate(8, h-37, w-16, 29, c.bar, false)
	c.area(8, h-37, w-16, 29, func(c canvas) { c.footer() })
	if c.message != "" && time.Now().Before(c.expires) {
		width := min(max(190, textWidth(c.message)+42), right-left-20)
		c.plate(right-width-12, bottom-59, width, 44, c.side, false)
		c.dot(right-width+5, bottom-37, 4, c.accent)
		c.text(right-width+18, bottom-59, width-41, 44, c.fg, c.message)
		c.gtx.Execute(op.InvalidateCmd{At: c.expires})
	}
}

func (u *UI) toggleBar() { u.hideBar = !u.hideBar; u.saveLook() }
func (u *UI) newMenu() {
	d := u.menu("New")
	for _, cmd := range []string{"open", "new-session", "local-shell", "serial", "new-space", "import", "palette"} {
		for _, a := range commands {
			if cmd == a.id {
				d.item(a.icon, a.name, a.chord, func() { u.finish(d); u.command(a.id) })
				break
			}
		}
	}
	d.item("folder", "New folder", "", func() { u.finish(d); u.newFolder() })
	d.item("settings", "Manage workspaces", "", func() { u.finish(d); u.workspaces() })
}

func (u *UI) switchSpace(i int) {
	u.space = i
	u.home = false
	u.cast = nil
	u.refocus()
	u.scheduleSave()
}

func (c canvas) topbar() {
	w := c.width()
	c.bevel(9, 8, 87, 31, true, c.hit("new", 9, 8, 87, 31, "New session or workspace", c.newMenu))
	c.icon("plus", 21, 17, 13, c.onAccent)
	c.text(40, 8, 31, 31, c.onAccent, "New")
	c.icon("chev", 72, 18, 11, c.onAccent)
	c.box(104, 12, 1, 22, 0, c.border)
	right := w - 9
	light := c.state.Settings.Appearance == "light"
	c.outline(right-144, 8, 144, 31, c.radius, c.base, c.border)
	for i, name := range []string{"Light", "Dark"} {
		x := right - 141 + i*70
		active := (i == 0) == light
		over := c.hit("mode"+name, x, 11, 67, 25, name, func() { c.setLight(i == 0) })
		fg := c.sub
		if active {
			c.gradient(x, 11, 67, 25, c.radius, c.primary)
			fg = c.onAccent
		} else if over {
			c.box(x, 11, 67, 25, c.radius, c.hover)
		}
		c.icon(firstIf(i == 0, "sun", "moon"), x+9, 16, 15, fg)
		c.text(x+31, 11, 37, 25, fg, name)
	}
	right -= 152
	c.bevel(right-118, 8, 118, 31, false, c.hit("theme", right-118, 8, 118, 31, "Theme and window font", c.appearance))
	for i, col := range []ink{c.base, c.accent, c.fg} {
		c.dot(right-100+i*8, 23, 6, col)
	}
	c.text(right-70, 8, 50, 31, c.fg, "Theme")
	c.icon("chev", right-22, 18, 11, c.sub)
	right -= 126
	ws := c.spaces[c.space]
	if w >= 645 {
		c.outline(right-161, 8, 161, 31, c.radius, c.base, c.border)
		for i, v := range []struct{ icon, tip, mode string }{{"full", "One tile", ""}, {"cols", "Columns", "row"}, {"left", "One beside the others", "left"}, {"main", "One above the others", "main"}, {"grid", "Grid", "grid"}} {
			x := right - 158 + i*31
			active := v.mode == ws.split && (len(ws.tabs) > 1 || c.home)
			fg := c.sub
			if c.hit("layout"+v.icon, x, 10, 31, 27, v.tip, func() { c.arrange(v.mode) }) {
				c.box(x, 10, 31, 27, c.radius, c.hover)
			}
			if active {
				c.gradient(x, 10, 31, 27, c.radius, c.primary)
				fg = c.onAccent
			}
			c.icon("layout-"+v.icon, x+7, 17, 17, fg)
		}
		right -= 168
	}
	x := 113
	maxlen := max(1, (right-x-30)/122)
	from := max(0, c.space-maxlen+1)
	for i := from; i < min(from+maxlen, len(c.spaces)); i++ {
		s := c.spaces[i]
		closeable := len(s.tabs) > 0 || len(c.spaces) > 1
		width := min(max(78, textWidth(s.name)+26), right-x-34)
		if closeable {
			width = min(width+16, right-x-34)
		}
		if width < 40 {
			break
		}
		end := width
		if closeable {
			end -= 21
		}
		over := c.hit("ws"+digits(i), x, 9, end, 30, s.name+" · Workspace options", func() {
			if i == c.space {
				c.workspaces()
			} else {
				c.switchSpace(i)
			}
		})
		if i == c.space {
			c.box(x, 9, width, 30, c.radius, c.active)
		} else if over {
			c.box(x, 9, width, 30, c.radius, c.hover)
		}
		c.strong(x+13, 9, end-13, 30, c.fg, s.name)
		if closeable {
			c.tool("closews"+digits(i), x+width-21, 15, 18, "x", "Close workspace", false, func() { c.closeWorkspace(s) })
		}
		x += width + 7
	}
	if len(c.spaces) > maxlen {
		c.tool("ws-menu", x, 11, 26, "down", "Workspaces", false, c.workspaces)
	} else {
		c.tool("addspace", x, 11, 26, "plus", "New workspace · Ctrl+4", false, c.addSpace)
	}
}

func (u *UI) closeWorkspace(w *space) {
	closeAll := func() {
		i := slices.Index(u.spaces, w)
		if i < 0 {
			return
		}
		for _, t := range w.tabs {
			u.a.CloseTab(t.info.ID)
		}
		if len(u.spaces) > 1 {
			u.spaces = slices.Delete(u.spaces, i, i+1)
			if i < u.space {
				u.space--
			}
			u.switchSpace(min(u.space, len(u.spaces)-1))
		}
	}
	if len(w.tabs) > 0 {
		u.confirm("Close "+w.name+"?", "All sessions in this workspace will disconnect.", "Close workspace", closeAll)
	} else {
		closeAll()
	}
}

func (c canvas) footer() {
	w := c.width()
	for _, v := range []struct {
		x, width    int
		icon, label string
		active      bool
		fn          func()
	}{{8, 81, "folder", "Sessions", !c.hideSide, c.toggleSide}, {93, 76, "script", "Buttons", !c.hideBar, c.toggleBar}, {170, 99, "eye", "Highlighting", false, c.highlights}} {
		fg := c.sub
		if v.active {
			fg = c.fg
		}
		if c.hit("footer"+v.icon, v.x, 0, v.width, 29, v.label, v.fn) {
			fg = c.accent
		}
		c.icon(v.icon, v.x, 8, 13, fg)
		c.small(v.x+19, 0, v.width-16, 29, fg, v.label)
	}
	c.box(271, 7, 1, 15, 0, c.border)
	n := 0
	for _, t := range c.tabs {
		if t.info.State == "open" {
			n++
		}
	}
	x := 288
	if n > 0 {
		c.dot(x+4, 14, 4, c.up)
		x += 14
	}
	label := digits(n) + " connected"
	running := 0
	for _, j := range c.jobs {
		if j.State == "running" {
			running++
		}
	}
	if running > 0 {
		label += "  ·  " + digits(running) + " jobs"
	}
	c.small(x, 0, 144, 29, c.sub, label)
	c.hit("jobs", 280, 0, 135, 29, "Transfers and activity", c.activity)
	if len(c.cast) > 0 {
		c.button("stopcast", 422, 3, 230, 23, "", fmt.Sprintf("Typing into %d sessions. Stop", len(c.cast)), "Esc", true, func() { c.cast = nil })
		return
	}
	if c.tip != "" {
		c.small(430, 0, w-445, 29, c.accent, c.tip)
		return
	}
	edge := w - 8
	for _, v := range []struct {
		name, id string
		width    int
	}{{"Alt+Z fill the workspace, or show all tiles", "fill", 218}, {"Alt+G type into all tiles", "broadcast", 136}, {"Alt+E find in the output", "find", 142}, {"Alt+X command palette", "palette", 142}, {"Alt+Q quick connect…", "open", 135}} {
		if edge-v.width < 426 {
			continue
		}
		edge -= v.width
		c.small(edge, 0, v.width, 29, c.fg, v.name)
		c.hit("hint"+v.id, edge, 0, v.width, 29, v.name, func() { c.command(v.id) })
	}
}

func (c canvas) sidebar() {
	w, h := c.width(), c.height()
	q := strings.TrimSpace(c.filter.Text())
	var matchesList []model.Session
	for _, s := range c.state.Sessions {
		if matches(s.Name+" "+s.Host+" "+s.Username+" "+s.Folder+" "+strings.Join(s.Tags, " "), q) {
			matchesList = append(matchesList, s)
		}
	}
	c.input(&c.filter, 9, 9, w-83, 29, "Filter or address", "", func() {
		if len(matchesList) > 0 {
			c.launch(matchesList[0], c.private)
			return
		}
		s, err := address("ssh", c.filter.Text())
		if err != nil {
			c.problem(err)
			return
		}
		c.launch(s, c.private)
		c.filter.SetText("")
	})
	c.button("sideadd", w-69, 9, 29, 29, "plus", "", "Add session or folder", false, c.newMenu)
	c.tool("sidebar", w-36, 9, 29, "left", "Hide sessions · Alt+S", false, c.toggleSide)
	y := 49
	if len(c.state.Sessions) == 0 && len(c.state.Folders) == 0 && q == "" {
		for i, line := range []string{"Saved sessions appear here.", "Type an address above and", "press Enter to connect right", "away."} {
			c.text(14, 64+19*i, w-21, 19, c.sub, line)
		}
		c.button("import", 14, 158, min(148, w-25), 29, "folder", "Import sessions…", "Import", false, c.importDialog)
		y = 194
	}
	type entry struct {
		folder  string
		session *model.Session
		recent  bool
	}
	var list []entry
	folders := slices.Clone(c.state.Folders)
	for _, s := range matchesList {
		if s.Folder != "" && !slices.Contains(folders, s.Folder) {
			folders = append(folders, s.Folder)
		}
	}
	slices.Sort(folders)
	for _, f := range append([]string{""}, folders...) {
		if f != "" && q == "" {
			list = append(list, entry{folder: f})
			if c.collapsed[f] {
				continue
			}
		}
		for i, s := range matchesList {
			if s.Folder == f {
				list = append(list, entry{session: &matchesList[i]})
			}
		}
	}
	const recent = "Recent, not saved"
	added := false
	for _, t := range c.spaces[c.space].tabs {
		x := t.info
		if x.Session.ID != "" || x.Private || x.Temporary || x.Session.Protocol != "local" || !matches(x.Session.Name, q) {
			continue
		}
		if !added {
			list = append(list, entry{folder: recent, recent: true})
			added = true
		}
		if !c.collapsed[recent] || q != "" {
			list = append(list, entry{session: &x.Session, recent: true})
		}
	}
	for _, r := range c.state.Recent {
		if r.ID != "" || r.Session == nil || !matches(r.Session.Name+" "+r.Session.Host, q) {
			continue
		}
		if !added {
			list = append(list, entry{folder: recent, recent: true})
			added = true
		}
		if !c.collapsed[recent] || q != "" {
			list = append(list, entry{session: r.Session, recent: true})
		}
	}
	c.list(&c.sideList, 6, y, w-12, h-y-42, len(list), func(c canvas, i int) int {
		e := list[i]
		key := "side" + digits(i)
		if e.session == nil {
			icon := "folder"
			if e.recent {
				icon = "clock"
			}
			c.icon(firstIf(c.collapsed[e.folder], "right", "chev"), 7, 9, 11, c.sub)
			c.icon(icon, 26, 7, 14, c.sub)
			c.text(48, 0, w-78, 28, c.sub, e.folder)
			c.hit(key, 0, 0, w-40, 28, e.folder, func() { c.collapsed[e.folder] = !c.collapsed[e.folder]; c.saveLook() })
			if !e.recent {
				c.tool(key+"edit", w-40, 1, 26, "more", "Manage folder", false, func() { c.folder(e.folder) })
			}
			return 28
		}
		s := *e.session
		var open *tab
		for _, t := range c.spaces[c.space].tabs {
			v := t.info.Session
			if !t.info.Private && (s.ID != "" && s.ID == v.ID || s.ID == "" && v.ID == "" && s.Protocol == v.Protocol && s.Name == v.Name && summary(s) == summary(v)) {
				open = t
				break
			}
		}
		if open != nil && open == c.current() {
			c.box(0, 0, w-12, 27, 6, c.active)
		}
		if c.hit(key, 0, 0, w-39, 27, summary(s), func() {
			if open != nil {
				c.selectTab(slices.Index(c.spaces[c.space].tabs, open))
			} else {
				c.launch(s, c.private)
			}
		}) {
			c.box(0, 0, w-12, 27, 6, c.hover)
		}
		offset := 10
		if s.Folder != "" || e.recent {
			offset = 28
		}
		col := c.sub
		if open != nil && open.online() {
			col = c.up
		}
		c.led(offset, 13, col, open != nil)
		c.text(offset+12, 0, w-offset-47, 27, c.fg, s.Name)
		if s.Production {
			c.box(1, 3, 3, 21, 1, c.bad)
		}
		if !e.recent {
			c.tool(key+"opts", w-39, 1, 25, "more", "Edit session", false, func() { c.sessionOptions(s) })
		}
		return 27
	})
	c.box(0, h-38, w, 1, 0, c.border)
	vault := c.state.Vault
	label := fmt.Sprintf("%d saved passwords", vault.Items)
	if vault.Items == 0 {
		label = "No saved passwords"
	} else if vault.Locked {
		label = "Unlock vault"
	}
	c.icon("lock", 13, h-25, 14, c.fg)
	c.text(35, h-37, w-41, 37, c.fg, label)
	c.hit("vault", 0, h-37, w, 37, "Password vault", c.vaultDialog)
}

func (c canvas) led(x, y int, col ink, on bool) {
	if on {
		for r := 9; r > 4; r-- {
			c.dot(x, y, r, ink{R: col.R, G: col.G, B: col.B, A: 13})
		}
		c.dot(x, y, 4, col)
	} else {
		c.dot(x, y, 4, col)
		c.dot(x, y, 3, c.panel)
	}
}
