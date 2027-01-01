package desktop

import (
	"image"
	"net"
	"path"
	"slices"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/op/clip"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// sideList is the list of sessions at the left.
type sideList struct {
	k      *keep
	find   string
	picked []string // keys of rows, the first one is where a range starts
	cursor string
	reveal string // a session that was just made
	rows   []treeRow
	built  string
	folds  int
	focus  bool
}

// treeRow is a folder, a session, or a connection that is not saved.
type treeRow struct {
	key    string
	depth  int
	folder string
	name   string
	s      *model.Session
	loose  *loose
	recent bool // the heading over what is not saved
}

// loose is a connection that is not saved: open, or made some time ago.
type loose struct {
	s    model.Session
	tabs []*tab
}

func (l *loose) name() string {
	if l.s.Protocol == "local" && len(l.tabs) > 0 {
		return l.tabs[0].title()
	}
	return called(l.s)
}

func (u *UI) loose() []*loose {
	var out []*loose
	seen := map[string]*loose{}
	for _, t := range u.tabsInOrder() {
		i := t.info
		if i.Private || i.Temporary || i.Deleted || u.sessionByID(i.Session.ID) != nil {
			continue
		}
		if i.Session.Protocol == model.ProtoKube { // what it shows is in the list already
			continue
		}
		k := addressOf(i.Session)
		if i.Session.Protocol == "local" {
			k = i.ID
		}
		if l := seen[k]; l != nil {
			l.tabs = append(l.tabs, t)
			continue
		}
		seen[k] = &loose{i.Session, []*tab{t}}
		out = append(out, seen[k])
	}
	for _, s := range u.recents() {
		if k := addressOf(s); s.ID == "" && seen[k] == nil {
			seen[k] = &loose{s: s}
			out = append(out, seen[k])
		}
	}
	return out
}

type folder struct {
	name, path string
	folders    []*folder
	sessions   []*model.Session
}

func treeOf(paths []string, sessions []*model.Session) *folder {
	root := &folder{}
	all := map[string]*folder{"": root}
	at := func(p string) *folder {
		f := root
		for name := range strings.SplitSeq(p, "/") {
			if name == "" {
				continue
			}
			k := path.Join(f.path, name)
			n := all[k]
			if n == nil {
				n = &folder{name: name, path: k}
				all[k] = n
				f.folders = append(f.folders, n)
			}
			f = n
		}
		return f
	}
	for _, p := range paths {
		at(p)
	}
	for _, s := range sessions {
		f := at(s.Folder)
		f.sessions = append(f.sessions, s)
	}
	for _, f := range all {
		slices.SortStableFunc(f.folders, func(a, b *folder) int { return natural(a.name, b.name) })
		slices.SortStableFunc(f.sessions, func(a, b *model.Session) int { return natural(first(a.Name, a.Host), first(b.Name, b.Host)) })
	}
	return root
}

// inFolder are the sessions of a folder and of those in it.
func (u *UI) inFolder(p string) []model.Session {
	var out []model.Session
	for _, s := range u.state.Sessions {
		if s.Folder == p || strings.HasPrefix(s.Folder, p+"/") {
			out = append(out, s)
		}
	}
	return out
}

func (u *UI) buildTree() {
	s := &u.tree
	words := strings.Fields(strings.ToLower(s.find))
	if k := digits(u.rev) + "/" + digits(s.folds) + "/" + s.find; k != s.built || s.rows == nil {
		s.built = k
		var list []*model.Session
		for i := range u.state.Sessions {
			if len(words) == 0 || fits(&u.state.Sessions[i], words) {
				list = append(list, &u.state.Sessions[i])
			}
		}
		folders := u.state.Folders
		if len(words) > 0 {
			folders = nil
		}
		s.rows = []treeRow{}
		var walk func(*folder, int)
		walk = func(f *folder, depth int) {
			for _, g := range f.folders {
				s.rows = append(s.rows, treeRow{key: "f" + g.path, depth: depth, folder: g.path, name: g.name})
				if len(words) > 0 || !u.collapsed[g.path] {
					walk(g, depth+1)
				}
			}
			for _, x := range f.sessions {
				s.rows = append(s.rows, treeRow{key: x.ID, depth: depth, name: first(x.Name, x.Host), s: x})
			}
		}
		walk(treeOf(folders, list), 0)
	}
}

const recentKey = " recent"

// treeRows are the rows on screen. What is not saved lies below the sessions.
// A long history is cut, not the open ones.
func (u *UI) treeRows() []treeRow {
	u.buildTree()
	s := &u.tree
	words := strings.Fields(strings.ToLower(s.find))
	rows := s.rows[:len(s.rows):len(s.rows)]
	head := false
	shut := u.collapsed[recentKey] && len(words) == 0
	for i, l := range u.loose() {
		if len(words) > 0 && !fits(&l.s, words) || len(words) == 0 && len(l.tabs) == 0 && i >= 12 {
			continue
		}
		if !head {
			head = true
			rows = append(rows, treeRow{key: recentKey, recent: true, name: "Recent, not saved"})
		}
		if !shut {
			k := addressOf(l.s)
			if l.s.Protocol == "local" && len(l.tabs) > 0 {
				k = l.tabs[0].info.ID
			}
			rows = append(rows, treeRow{key: "l" + k, depth: 1, name: l.name(), loose: l})
		}
	}
	return rows
}

func (u *UI) fold(p string, shut bool) {
	u.collapsed[p] = shut
	u.tree.folds++
	u.saveLook()
}

func (u *UI) tabsOf(id string) []*tab {
	var out []*tab
	for _, t := range u.tabsInOrder() {
		if id != "" && t.info.Session.ID == id {
			out = append(out, t)
		}
	}
	return out
}

// front is the tab that stands for several: a connected one, else the latest.
func front(tabs []*tab) *tab {
	for _, t := range tabs {
		if t.info.State == "open" {
			return t
		}
	}
	for _, t := range tabs {
		if t.info.State == "connecting" {
			return t
		}
	}
	if len(tabs) > 0 {
		return tabs[len(tabs)-1]
	}
	return nil
}

// goOn goes to a tab that is connected, or connects the latest one again.
func (u *UI) goOn(tabs []*tab) {
	t := front(tabs)
	u.selectTab(t)
	if t.info.State == "closed" {
		t.start()
	}
}

// chosen are the sessions that are picked, when the one that was clicked is
// among them.
func (u *UI) chosen(s *model.Session) []model.Session {
	if !slices.Contains(u.tree.picked, s.ID) {
		return []model.Session{*s}
	}
	var out []model.Session
	for _, r := range u.tree.rows {
		if r.s != nil && slices.Contains(u.tree.picked, r.key) {
			out = append(out, *r.s)
		}
	}
	return out
}

func (u *UI) enterRow(r treeRow) {
	switch {
	case r.recent:
		u.fold(recentKey, !u.collapsed[recentKey])
	case r.folder != "":
		u.fold(r.folder, !u.collapsed[r.folder])
	case r.loose != nil:
		if len(r.loose.tabs) > 0 {
			u.goOn(r.loose.tabs)
		} else {
			u.launch(r.loose.s, false)
		}
	case r.s != nil:
		list := u.chosen(r.s)
		if tabs := u.tabsOf(r.s.ID); len(list) == 1 && len(tabs) > 0 {
			u.goOn(tabs)
		} else {
			u.openAll(list, false)
		}
	}
}

func (u *UI) pickRow(rows []treeRow, r treeRow) {
	s := &u.tree
	s.cursor = r.key
	switch {
	case u.mods.Contain(key.ModShortcut) && r.s != nil:
		if i := slices.Index(s.picked, r.key); i >= 0 {
			s.picked = slices.Delete(s.picked, i, i+1)
		} else {
			s.picked = append(s.picked, r.key)
		}
	case u.mods.Contain(key.ModShift) && r.s != nil && len(s.picked) > 0:
		from := slices.IndexFunc(rows, func(v treeRow) bool { return v.key == s.picked[0] })
		to := slices.IndexFunc(rows, func(v treeRow) bool { return v.key == r.key })
		if from < 0 {
			from = to
		}
		s.picked = []string{rows[from].key}
		for i := min(from, to); i <= max(from, to); i++ {
			if rows[i].s != nil && i != from {
				s.picked = append(s.picked, rows[i].key)
			}
		}
	default:
		s.picked = []string{r.key}
		var tabs []*tab
		if r.s != nil {
			tabs = u.tabsOf(r.key)
		} else if r.loose != nil {
			tabs = r.loose.tabs
		}
		if t := front(tabs); t != nil {
			u.selectTab(t)
			return
		}
	}
	u.focus = &s.focus
}

func (u *UI) rowMenu(r treeRow) {
	u.tree.cursor = r.key
	switch {
	case r.recent:
		var gone []model.Session
		for _, l := range u.loose() {
			if len(l.tabs) == 0 {
				gone = append(gone, l.s)
			}
		}
		u.openMenu(entry{name: "Remove all that are not open", icon: "trash", danger: true, off: len(gone) == 0, run: func() { u.task(func() error { return u.a.ForgetRecent(gone) }) }})
	case r.folder != "":
		u.folderMenu(r.folder)
	case r.loose != nil:
		u.tree.picked = []string{r.key}
		u.looseMenu(r.loose)
	default:
		if !slices.Contains(u.tree.picked, r.key) {
			u.tree.picked = []string{r.key}
		}
		u.sessionMenu(u.chosen(r.s))
	}
}

func (u *UI) deleteRow(r treeRow) {
	switch {
	case r.folder != "":
		u.dropFolder(r.folder)
	case r.loose != nil:
		if r.loose.s.Protocol == "local" {
			u.closeTab(r.loose.tabs[0])
		} else {
			u.forgetLoose(r.loose)
		}
	case r.s != nil:
		u.askDelete(u.chosen(r.s))
	}
}

func (c canvas) treeKeys(rows []treeRow) {
	s := &c.UI.tree
	c.remembers(&s.focus)
	at := slices.IndexFunc(rows, func(r treeRow) bool { return r.key == s.cursor })
	move := func(i int) {
		if len(rows) == 0 {
			return
		}
		at = min(max(i, 0), len(rows)-1)
		s.cursor = rows[at].key
		s.picked = []string{s.cursor}
		s.k.scroll("tree").scrollTo(at)
	}
	for {
		e, ok := c.gtx.Event(key.FocusFilter{Target: &s.focus}, key.Filter{Focus: &s.focus, Optional: key.ModShift})
		if !ok {
			return
		}
		switch e := e.(type) {
		case key.EditEvent:
			if strings.TrimSpace(e.Text) != "" {
				ed := s.k.eds[&s.find].ed
				ed.Insert(e.Text)
				c.UI.focus = ed
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			c.typing()
			switch e.Name {
			case key.NameDownArrow:
				move(at + 1)
			case key.NameUpArrow:
				if at <= 0 {
					c.UI.focus = s.k.eds[&s.find].ed
				} else {
					move(at - 1)
				}
			case key.NameHome:
				move(0)
			case key.NameEnd:
				move(len(rows) - 1)
			case key.NameEscape:
				c.later(c.refocus)
			}
			if at < 0 || at >= len(rows) {
				continue
			}
			r := rows[at]
			switch e.Name {
			case key.NameRightArrow:
				if r.recent || r.folder != "" {
					c.later(func() { c.fold(strings.TrimPrefix(r.key, "f"), false) })
				}
			case key.NameLeftArrow:
				k := firstIf(r.recent, recentKey, r.folder)
				if k != "" && !c.collapsed[k] {
					c.later(func() { c.fold(k, true) })
					continue
				}
				for i := at - 1; i >= 0; i-- {
					if rows[i].depth < r.depth {
						move(i)
						break
					}
				}
			case key.NameReturn, key.NameEnter:
				c.later(func() { c.enterRow(r) })
			case key.NameDeleteForward:
				c.later(func() { c.deleteRow(r) })
			case key.NameF2:
				c.later(func() {
					switch {
					case r.folder != "":
						c.renameFolder(r.folder)
					case r.s != nil:
						c.session(*r.s)
					}
				})
			case key.NameF10:
				if e.Modifiers == key.ModShift {
					c.later(func() { c.rowMenu(r) })
				}
			}
		}
	}
}

func (c canvas) sidebar() {
	s := &c.UI.tree
	w, h := c.width(), c.height()
	s.k.begin()
	f := c.form(s.k, 0, 0, w)
	b := f.bind(&s.find, false, opt{})
	if s.reveal != "" {
		c.revealSession()
	}
	rows := c.treeRows()
	words := strings.Fields(strings.ToLower(s.find))
	var addr *model.Session
	if len(words) > 0 && !slices.ContainsFunc(words, levelWord.MatchString) {
		if a, err := address("ssh", s.find); err == nil {
			addr = &a
		}
	}
	// What Enter in the field opens. It is marked in the list.
	hit := -1
	var same []model.Session
	if addr != nil {
		same = c.savedAs(*addr)
	}
	switch {
	case len(words) == 0:
	case len(same) > 0:
		hit = slices.IndexFunc(rows, func(r treeRow) bool { return r.s != nil && r.s.ID == same[0].ID })
	case addr == nil || !strings.ContainsAny(s.find, "@:") && net.ParseIP(addr.Host) == nil:
		if hit = slices.IndexFunc(rows, func(r treeRow) bool { return r.s != nil && calls(*r.s, s.find) }); hit < 0 {
			hit = slices.IndexFunc(rows, func(r treeRow) bool { return r.s != nil })
		}
	default: // 10.0.0.1 does not mean 10.0.0.12
	}
	open := func() {
		switch {
		case len(words) == 0:
		case len(same) > 0: // may not be in the list, as that has no word with the user
			c.launch(same[0], false)
			s.find = ""
		case hit >= 0:
			c.launch(*rows[hit].s, false)
			s.find = ""
		case addr != nil:
			c.launch(*addr, false)
			s.find = ""
		default:
			c.toast("“" + s.find + "” is no address and no saved session.")
		}
	}
	for {
		e, ok := c.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameDownArrow}, key.Filter{Focus: b.ed, Name: key.NameEscape})
		if !ok {
			break
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			if k.Name == key.NameEscape {
				if s.find == "" {
					c.later(c.refocus)
				}
				s.find = ""
				b = f.bind(&s.find, false, opt{})
			} else if len(rows) > 0 {
				s.cursor, s.picked = rows[0].key, []string{rows[0].key}
				c.UI.focus = &s.focus
			}
		}
	}
	f.field(b.ed, 9, 9, w-77, 29, opt{hint: "Filter or address", submit: open})
	f.sync(b, &s.find)
	c.push("side-add", btn{icon: "plus", tip: "New session or folder"}, w-63, 9, 29, 29, func() {
		c.openMenu(c.item("new-session"), entry{name: "New folder…", icon: "folder", run: func() { c.newFolder("") }}, ruleLine, c.item("import"))
	}, false)
	c.tool("side-hide", w-31, 11, 25, "left", joined("Hide the session list", c.keysFor("sidebar")), false, c.toggleSide)

	top, bottom := 46, h-37
	c.treeKeys(rows)
	place := image.Rect(c.ox, c.oy+top, c.ox+w, c.oy+bottom)
	d := c.UI.carry
	if d != nil && len(d.ids) > 0 {
		d.folder = nil
		if c.mouse.In(place) {
			none := ""
			d.folder = &none
		}
	}
	c.touch("tree-ground", 0, top, w, bottom-top, "", touch{plain: true, click: func() { s.picked = nil; c.UI.focus = &s.focus }, menu: func() {
		c.openMenu(c.item("new-session"), entry{name: "New folder…", icon: "folder", run: func() { c.newFolder("") }}, c.item("import"))
	}})
	n := len(rows)
	empty := len(c.state.Sessions) == 0
	nothing := len(words) > 0 && n == 0
	extra := firstInt(empty || nothing, 1, 0)
	focused := c.gtx.Focused(&s.focus)
	c.area(6, top, w-6, bottom-top, func(c canvas) {
		defer clip.Rect{Max: c.gtx.Constraints.Max}.Push(c.gtx.Ops).Pop()
		event.Op(c.gtx.Ops, &s.focus)
	})
	c.list(s.k.scroll("tree"), 6, top, w-7, bottom-top, n+extra, func(c canvas, i int) int {
		w := w - 13
		if extra == 1 && i == 0 {
			f := c.form(s.k, 4, 2, w-8)
			switch {
			case nothing && addr != nil:
				f.note("Enter connects to " + strings.TrimSpace(s.find) + ".")
			case nothing:
				f.note("Nothing found.")
			default:
				f.note("Saved sessions appear here. Type an address above and press Enter to connect right away.")
				f.button(btn{name: "Import sessions…", icon: "folder", fn: func() { c.command("import") }})
			}
			return f.y + 8
		}
		i -= extra
		return c.treeRow(rows, i, w, i == hit, focused)
	})
	c.vaultLine(w, h)
}

const rowHigh = 27

func (c canvas) treeRow(rows []treeRow, i, w int, hit, focused bool) int {
	s := &c.UI.tree
	r := rows[i]
	y := 0
	if r.recent {
		y = 8
	}
	id := "row" + r.key
	folds := r.recent || r.folder != ""
	var tabs []*tab
	if r.s != nil {
		tabs = c.tabsOf(r.key)
	} else if r.loose != nil {
		tabs = r.loose.tabs
	}
	t := touch{plain: true, menu: func() { c.rowMenu(r) }}
	if folds {
		t.click = func() { s.cursor, s.picked = r.key, nil; c.UI.focus = &s.focus; c.enterRow(r) }
	} else {
		t.click = func() { c.pickRow(rows, r) }
		t.double = func() { c.enterRow(r) }
	}
	if r.s != nil {
		t.drag = func() {
			if c.UI.carry != nil {
				return
			}
			list := c.chosen(r.s)
			d := &carry{name: r.name}
			if len(list) > 1 {
				d.name = digits(len(list)) + " sessions"
			}
			for _, x := range list {
				d.ids = append(d.ids, x.ID)
			}
			c.UI.carry = d
		}
		t.drop = func(ok bool) { c.dropRows(ok) }
	}
	var tip string
	if r.s != nil {
		tip = strings.TrimSpace(first(r.s.Name, r.s.Host) + "\n" + summary(*r.s) + "\n" + r.s.Notes)
	} else if r.loose != nil {
		tip = r.name + "\nNot saved"
	}
	over := c.touch(id, 0, y, w, rowHigh, tip, t)
	place := image.Rect(c.ox, c.oy+y, c.ox+w, c.oy+y+rowHigh).Intersect(c.seen)
	if d := c.UI.carry; d != nil && len(d.ids) > 0 && c.mouse.In(place) {
		to := r.folder
		if r.s != nil {
			to = r.s.Folder
		}
		if !r.recent && r.loose == nil {
			d.folder = &to
		}
		if r.folder != "" {
			c.outline(0, y, w, rowHigh, min(c.radius, 6), c.active, c.accent)
		}
	}
	picked := slices.Contains(s.picked, r.key) || hit
	switch {
	case picked:
		c.box(0, y, w, rowHigh, min(c.radius, 6), c.active)
	case over:
		c.box(0, y, w, rowHigh, min(c.radius, 6), c.hover)
	case len(tabs) > 0:
		c.box(0, y, w, rowHigh, min(c.radius, 6), blend(c.panel, c.active, .4))
	}
	if at := c.front(); at != nil && slices.Contains(tabs, at) {
		// This one gets what is typed.
		c.box(0, y+5, 3, rowHigh-10, 1, c.accent)
	}
	if focused && s.cursor == r.key && (folds || len(s.picked) > 1) {
		c.outline(0, y, w, rowHigh, min(c.radius, 6), blend(c.panel, c.active, firstFloat(picked, 1, .3)), c.accent)
	}
	x := 8 + r.depth*14
	if folds {
		shut := c.collapsed[firstIf(r.recent, recentKey, r.folder)] && s.find == ""
		c.icon(firstIf(shut, "chevr", "chev"), x-1, y+8, 11, c.sub)
		c.icon(firstIf(r.recent, "clock", "folder"), x+16, y+6, 14, c.sub)
		c.text(x+37, y, w-x-40, rowHigh, c.sub, r.name)
		return y + rowHigh
	}
	c.led(x+5, y+13, front(tabs))
	x += 18
	right := w - 7
	if r.s != nil {
		if r.s.Color != "" {
			c.box(x, y+8, 4, 11, 2, c.markerInk(r.s.Color))
			x += 10
		}
		if r.s.Criticality > 0 {
			right -= c.level(right, y, rowHigh, r.s.Criticality) + 8
		}
	}
	c.text(x, y, right-x, rowHigh, c.fg, r.name)
	return y + rowHigh
}

func (u *UI) dropRows(ok bool) {
	d := u.carry
	u.carry = nil
	if !ok || d == nil {
		return
	}
	if d.folder == nil {
		u.dropSessions(d)
		return
	}
	var ids []string
	for _, id := range d.ids {
		if s := u.sessionByID(id); s != nil && s.Source == "" && s.Folder != *d.folder {
			ids = append(ids, id)
		}
	}
	if len(ids) > 0 {
		u.edit(ids, app.SessionPatch{Folder: d.folder}, "")
	}
}

// revealSession shows a session that was just made and gives it the keyboard,
// so that Enter connects to it.
func (u *UI) revealSession() {
	s := &u.tree
	x := u.sessionByID(s.reveal)
	if x == nil {
		return
	}
	s.find = ""
	for p := x.Folder; p != "" && p != "."; p = path.Dir(p) {
		if u.collapsed[p] {
			delete(u.collapsed, p)
			s.folds++
		}
	}
	u.buildTree()
	for i, r := range s.rows {
		if r.key == x.ID {
			s.picked, s.cursor = []string{r.key}, r.key
			s.k.scroll("tree").scrollTo(i)
		}
	}
	s.reveal = ""
	if u.top() == nil {
		u.focus = &s.focus
	}
}

func (c canvas) vaultLine(w, h int) {
	v := c.state.Vault
	own := v.Mode == "passphrase"
	var text, tip string
	switch {
	case c.security.Volatile:
		text, tip = "Temporary logins", "This security preset blocks saved credentials"
	case v.Error != "":
		text, tip = "Vault has a problem", v.Error
	case v.Mode == "":
		text, tip = "No saved passwords", "Settings of the vault"
	case v.Locked:
		text, tip = "Vault locked", "Click to unlock it"
	case c.profileKey != nil && v.Mode == "profile":
		text, tip = "Saved passwords", "Passwords unlock with this profile. Click to manage them."
	case own:
		text, tip = "Vault unlocked", plural(v.Items, "One saved password", "saved passwords")+". Click to lock"
	default:
		text, tip = "Vault open on this computer", "Settings of the vault"
	}
	y := h - 36
	c.box(0, y-1, w, 1, 0, c.border)
	fg := c.sub
	if c.hit("vault", 0, y, w, 36, tip, func() {
		switch {
		case c.security.Volatile || v.Error != "" || !own:
			c.settings("Passwords")
		case v.Locked:
			c.unlock()
		default:
			c.problem(c.a.VaultLock())
		}
	}) {
		fg = c.fg
	}
	c.icon(firstIf(v.Locked || v.Mode == "", "lock", "unlock"), 13, y+11, 14, fg)
	tw := c.textW(text)
	c.text(35, y, w-40, 36, fg, text)
	if v.Weak {
		c.text(35+tw+9, y, w-48-tw, 36, c.warn, "weak passphrase")
	}
}

// ---- menus

func clip1(p string) string {
	var out []string
	for v := range strings.SplitSeq(p, "/") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, "/")
}

func (u *UI) newFolder(under string) {
	if under != "" {
		under += "/"
	}
	u.askText("New folder", "Name, with / for one inside another", under, func(v string) {
		if v = clip1(v); v != "" {
			u.task(func() error { return u.a.AddFolder(v) })
		}
	})
}

func (u *UI) renameFolder(p string) {
	u.askText("Rename or move the folder", "Name, with / for one inside another", p, func(v string) {
		if v = clip1(v); v != "" && v != p {
			u.task(func() error { return u.a.RenameFolder(p, v) })
		}
	})
}

func (u *UI) dropFolder(p string) {
	n := len(u.inFolder(p))
	run := func() { u.task(func() error { return u.a.DeleteFolder(p) }) }
	under := slices.ContainsFunc(u.state.Folders, func(f string) bool { return strings.HasPrefix(f, p+"/") })
	switch {
	case n == 0 && !under:
		run()
	case n == 0:
		u.confirmDanger("Delete "+p+"?", "The folders in it are deleted too.", "Delete", run)
	default:
		u.confirmDanger("Delete "+p+"?", "The "+plural(n, "session", "sessions")+" in it and the saved passwords are deleted too.", "Delete", run)
	}
}

func (u *UI) askDelete(list []model.Session) {
	var ids, called []string
	for _, s := range list {
		if s.Source == "" {
			ids, called = append(ids, s.ID), append(called, s.Name)
		}
	}
	if len(ids) == 0 {
		u.toast("These come from a connection to another system. Change them there.")
		return
	}
	text := "Saved passwords are removed too. What is connected stays connected."
	title := "Delete " + called[0] + "?"
	if len(ids) > 1 {
		title, text = "Delete "+digits(len(ids))+" sessions?", names(called, 8)+". "+text
	}
	u.confirmDanger(title, text, "Delete", func() { u.task(func() error { return u.a.DeleteSessions(ids) }) })
}

// tabItems is what can be done with the open tabs of an entry. Disconnecting
// keeps the tab and its output.
func (u *UI) tabItems(tabs []*tab) []entry {
	var up, down []*tab
	for _, t := range tabs {
		if t.connected() {
			up = append(up, t)
		} else {
			down = append(down, t)
		}
	}
	var out []entry
	if len(up) > 0 {
		name := firstIf(up[0].info.State == "open", "Disconnect", "Stop connecting")
		if len(up) > 1 {
			name = "Disconnect " + digits(len(up))
		}
		out = append(out, entry{name: name, icon: "x", run: func() {
			for _, t := range up {
				go u.a.Disconnect(t.info.ID)
			}
		}})
	}
	if len(down) > 0 {
		out = append(out, entry{name: firstIf(len(down) > 1, "Reconnect "+digits(len(down)), "Reconnect"), icon: "again", run: func() {
			for _, t := range down {
				t.start()
			}
		}})
	}
	if len(tabs) > 0 {
		out = append(out, entry{name: firstIf(len(tabs) > 1, "Close its "+digits(len(tabs))+" tabs", "Close its tab"), run: func() {
			if len(tabs) == 1 {
				u.closeTab(tabs[0])
				return
			}
			for _, t := range tabs {
				u.shut(t)
			}
		}})
	}
	return out
}

func devicesOnly(list []model.Session) []model.Session {
	var out []model.Session
	for _, s := range list {
		if s.HasDevice() {
			out = append(out, s)
		}
	}
	return out
}

func (u *UI) sessionMenu(list []model.Session) {
	if len(list) == 0 {
		return
	}
	s, one := list[0], len(list) == 1
	name := s.Name
	if !one {
		name = digits(len(list)) + " sessions"
	}
	var ids []string
	var tabs []*tab
	fixed := true
	for _, x := range list {
		ids = append(ids, x.ID)
		tabs = append(tabs, u.tabsOf(x.ID)...)
		fixed = fixed && x.Source != ""
	}
	at := u.anchor
	var items []entry
	if one {
		if len(tabs) > 0 {
			items = append(items, entry{name: "Go to it", icon: "chevr", keys: "Enter", run: func() { u.goOn(tabs) }},
				entry{name: "Connect a second time", icon: "copy", run: func() { u.launch(s, false) }})
		} else {
			items = append(items, entry{name: "Connect", icon: "chevr", keys: "Enter", run: func() { u.launch(s, false) }})
		}
		items = append(items, entry{name: "Open beside", icon: "right2", run: func() { u.launchAt(s, false, sideRight) }},
			entry{name: "Open as a tab of the focused tile", icon: "plus", run: func() { u.launchAt(s, false, sideCenter) }})
	} else {
		items = append(items, entry{name: "Open " + name, icon: "chevr", keys: "Enter", run: func() { u.openAll(list, false) }})
	}
	items = append(items, entry{name: "Open in a new workspace", icon: "split", run: func() { u.openAll(list, true) }})
	if one && s.Protocol == model.ProtoKube && s.Kube.Workload != "" {
		items = append(append(items, ruleLine), append(u.workloadItems(s), ruleLine)...)
	}
	items = append(items, u.tabItems(tabs)...)
	items = append(items, ruleLine)
	if one {
		items = append(items, entry{name: "Settings…", icon: "gear", keys: "F2", run: func() { u.session(s) }},
			entry{name: "Copy as a new session…", icon: "copy", run: func() {
				x := s
				x.ID, x.Source, x.Name = "", "", x.Name+" copy"
				u.session(x)
			}})
	}
	mark := u.border
	if s.Color != "" {
		mark = u.markerInk(s.Color)
	}
	items = append(items,
		entry{name: "Color…", color: mark, run: func() {
			u.askColor("Color of "+name, s.Color, func(v string) { u.edit(ids, app.SessionPatch{Color: &v}, "") })
		}})
	if devices := devicesOnly(list); len(devices) > 0 {
		items = append(items, entry{name: "Criticality…", icon: "gauge", run: func() { u.askCriticality(list, name) }})
		// kubectl signs in to a cluster by itself.
		if !slices.ContainsFunc(devices, func(s model.Session) bool { return s.Protocol == model.ProtoKube }) {
			items = append(items, entry{name: "Login…", icon: "key", run: func() { u.anchor = at; u.loginMenu(devices) }})
		}
	}
	if !fixed {
		items = append(items, entry{name: "Move to a folder…", icon: "folder", run: func() {
			u.anchor = at
			u.folderChoice(s.Folder, func(p string) { u.edit(ids, app.SessionPatch{Folder: &p}, "") })
		}})
	}
	items = append(items, ruleLine)
	if one && s.Host != "" {
		items = append(items, entry{name: "Copy the address", run: func() { u.copy(s.Host) }})
		if model.UsesSSH(s.Protocol) {
			items = append(items, entry{name: "Copy as an SSH command", run: func() { u.copy(plainly(s)) }})
		}
	}
	if !fixed {
		items = append(items, ruleLine, entry{name: "Delete…", icon: "trash", keys: "Delete", danger: true, run: func() { u.askDelete(list) }})
	}
	u.openMenu(items...)
}

// folderChoice offers the folders there are, and a new one.
func (u *UI) folderChoice(now string, run func(string)) {
	items := []entry{{name: "No folder", kind: 't', on: now == "", run: func() { run("") }}}
	all := slices.Clone(u.state.Folders)
	for _, s := range u.state.Sessions {
		for p := s.Folder; p != "" && p != "."; p = path.Dir(p) {
			if !slices.Contains(all, p) {
				all = append(all, p)
			}
		}
	}
	slices.SortFunc(all, natural)
	for _, p := range all {
		items = append(items, entry{name: p, kind: 't', icon: "folder", on: p == now, run: func() { run(p) }})
	}
	items = append(items, ruleLine, entry{name: "New folder…", icon: "plus", run: func() {
		u.askText("New folder", "Name, with / for one inside another", "", func(v string) {
			if v = clip1(v); v != "" {
				run(v)
			}
		})
	}})
	u.openMenu(items...)
}

func (u *UI) loginMenu(list []model.Session) {
	var ids []string
	same := true
	for _, s := range list {
		ids = append(ids, s.ID)
		same = same && s.CredentialID == list[0].CredentialID
	}
	use := func(id, name string) {
		who := list[0].Name + " uses "
		if len(list) > 1 {
			who = digits(len(list)) + " sessions use "
		}
		u.edit(ids, app.SessionPatch{CredentialID: &id}, who+name+". This counts from the next connection on.")
	}
	var items []entry
	for _, c := range u.state.Credentials {
		items = append(items, entry{name: c.Name, note: c.Username, kind: 't', on: same && c.ID == list[0].CredentialID, run: func() { use(c.ID, c.Name) }})
	}
	items = append(items, entry{name: "User name and password of its own", kind: 't', on: same && list[0].CredentialID == "", run: func() { use("", "a user name and password of its own") }},
		ruleLine, entry{name: "Edit logins…", icon: "edit", run: func() { u.settings("Logins") }})
	u.openMenu(items...)
}

func (u *UI) looseMenu(l *loose) {
	s := l.s
	s.ID = ""
	local := s.Protocol == "local"
	var items []entry
	if len(l.tabs) > 0 {
		items = append(items, entry{name: "Go to it", icon: "chevr", keys: "Enter", run: func() { u.goOn(l.tabs) }},
			entry{name: firstIf(local, "Open another one", "Connect a second time"), icon: "copy", run: func() { u.launch(s, false) }})
	} else {
		items = append(items, entry{name: "Connect", icon: "chevr", keys: "Enter", run: func() { u.launch(s, false) }})
	}
	items = append(items, u.tabItems(l.tabs)...)
	items = append(items, ruleLine, entry{name: "Save as a session…", icon: "plus", run: func() {
		if t := front(l.tabs); t != nil {
			u.session(t.toSave())
			return
		}
		u.session(s)
	}})
	if s.Host != "" {
		items = append(items, entry{name: "Copy the address", run: func() { u.copy(s.Host) }})
		if model.UsesSSH(s.Protocol) {
			items = append(items, entry{name: "Copy as an SSH command", run: func() { u.copy(plainly(s)) }})
		}
	}
	if !local {
		items = append(items, ruleLine, entry{name: "Remove from the list", icon: "trash", keys: "Delete", danger: true, run: func() { u.forgetLoose(l) }})
	}
	u.openMenu(items...)
}

func (u *UI) forgetLoose(l *loose) {
	up := 0
	for _, t := range l.tabs {
		if t.info.State == "open" {
			up++
		}
	}
	run := func() {
		for _, t := range l.tabs {
			u.shut(t)
		}
		u.task(func() error { return u.a.ForgetRecent([]model.Session{l.s}) })
	}
	if up == 0 {
		run()
		return
	}
	u.confirmDanger("Remove "+l.name()+"?", firstIf(up > 1, "Its "+digits(up)+" open connections are closed.", "Its open connection is closed."), "Remove", run)
}

func (u *UI) folderMenu(p string) {
	all := u.inFolder(p)
	at := u.anchor
	var ids []string
	for _, s := range all {
		ids = append(ids, s.ID)
	}
	var items []entry
	if len(all) > 0 {
		items = append(items, entry{name: "Open its " + plural(len(all), "session", "sessions"), icon: "chevr", run: func() { u.openAll(all, false) }},
			entry{name: "Open in a new workspace", icon: "split", run: func() { u.openAll(all, true) }}, ruleLine)
	}
	items = append(items, entry{name: "New session here…", icon: "plus", run: func() { u.session(model.Session{Protocol: "ssh", Folder: p}) }},
		entry{name: "New folder here…", icon: "folder", run: func() { u.newFolder(p) }},
		ruleLine, entry{name: "Rename or move…", icon: "edit", keys: "F2", run: func() { u.renameFolder(p) }})
	if devices := devicesOnly(all); len(devices) > 0 {
		items = append(items, entry{name: "Criticality of devices…", icon: "gauge", run: func() { u.askCriticality(all, p) }},
			entry{name: "Login of devices…", icon: "key", run: func() { u.anchor = at; u.loginMenu(devices) }})
	}
	if len(all) > 0 {
		items = append(items, entry{name: "Color of everything in it…", icon: "dropper", run: func() {
			u.askColor("Color of "+p, "", func(v string) { u.edit(ids, app.SessionPatch{Color: &v}, "") })
		}})
	}
	items = append(items, ruleLine, entry{name: "Delete…", icon: "trash", keys: "Delete", danger: true, run: func() { u.dropFolder(p) }})
	u.openMenu(items...)
}
