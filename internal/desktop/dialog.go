package desktop

import (
	"slices"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op"
	"gioui.org/widget"
)

// dialog is a window over the others. body draws its content from top to
// bottom, and its height follows from that.
type dialog struct {
	compareFiles *int // only a Compare file picker accepts external drops
	win          dialogWindow
	title        string
	width        int
	k            *keep
	body         func(*form)
	tall         int
	accept       string
	commit       func() error
	// ready says what is still missing before it can be accepted.
	ready func() string
	// stay closes by itself, not after commit.
	stay     bool
	danger   bool
	foot     []btn                      // beside the usual buttons
	left     []btn                      // at the left edge
	says     func() (text, more string) // at the left of the buttons
	no       string
	required bool   // cannot dismiss without successful authentication
	safe     bool   // not to accept is the better answer
	sure     bool   // the user has shown by now that accepting is right
	click    string // says why Enter alone does not accept
	cancel   func()
	// leave can keep the window open, because of changes that are not saved.
	leave   func() bool
	unsaved func() bool
	closed  func()
	pages   []*page
	side    *side // a list at the left that decides what the rest is about
	page    int
	big     bool // needs all the room there is
	paint   func(canvas)
	keys    func(canvas)
	busy    bool
	halt    func() // stops what it is busy with
	quit    bool
	private bool // goes away when the vault is locked
	askID   string
	problem string
	missing bool // problem is not a fault, something is still to be filled in
	placed  bool // the first field has the keyboard
	step    int  // another one is laid out anew
	back    *hit // the control that it was opened with
}

type page struct {
	name, group string
	body        func(*form)
	off         bool
}

func newEditor(value string, multi bool) *widget.Editor {
	e := &widget.Editor{SingleLine: !multi, Submit: !multi}
	e.SetText(value)
	n := utf8.RuneCountInString(value)
	e.SetCaret(n, n)
	return e
}

func (d *dialog) firstFocus() event.Tag {
	if e, ok := d.k.auto.(*widget.Editor); ok && e != nil {
		return e
	}
	return d
}

func (d *dialog) ok(name string, fn func() error) { d.accept, d.commit = name, fn }

func (u *UI) top() *dialog {
	if len(u.modal) > 0 {
		return u.modal[len(u.modal)-1]
	}
	return nil
}

// next lays the window out anew for another step.
func (d *dialog) next() { d.tall, d.placed = 0, false; d.step++ }

func (u *UI) show(title string) *dialog {
	u.toasts = slices.DeleteFunc(u.toasts, func(n note) bool { return n.act != "" }) // what they take back may be changed there
	d := &dialog{title: title, k: newKeep(), width: 460, private: true, back: u.by}
	u.closePopover()
	u.modal = append(u.modal, d)
	u.focus = d
	u.wake()
	return d
}

func (u *UI) finish(d *dialog) {
	for i, v := range u.modal {
		if v != d {
			continue
		}
		u.closePopover()
		u.tipHold = u.mouse
		u.modal = append(u.modal[:i], u.modal[i+1:]...)
		d.k.clear()
		if d.closed != nil {
			d.closed()
		}
		// The palette and quick connect belong to no list, and after a question of
		// a connection its terminal is what one goes on with.
		if u.shown(d.back) && u.top() != nil && i == len(u.modal) {
			u.focus = d.back
		} else if d.paint != nil || d.askID != "" {
			u.refocus()
		} else {
			u.giveBack()
		}
		u.wake()
		return
	}
}

func (u *UI) cancel() {
	d := u.top()
	if d != nil && d.busy && d.halt != nil {
		d.halt()
		return
	}
	if d == nil || d.required || d.busy || d.leave != nil && !d.leave() {
		return
	}
	u.dismiss(d)
}

func (u *UI) dismiss(d *dialog) {
	u.finish(d)
	if d.cancel != nil {
		d.cancel()
	}
}

func (u *UI) submit(d *dialog) {
	if d != u.top() || d.busy {
		return
	}
	if d.commit == nil {
		if d.accept != "" || len(d.foot) == 0 {
			u.cancel()
		}
		return
	}
	d.problem, d.missing = "", false
	if d.ready != nil {
		if why := d.ready(); why != "" {
			d.problem, d.missing = why, true
			return
		}
	}
	if err := d.k.problem(); err != nil {
		d.problem = err.Error()
		return
	}
	if err := d.commit(); err != nil {
		d.problem = sentence(err.Error())
		return
	}
	if !d.busy && !d.stay {
		u.finish(d)
	}
}

// work runs something for a dialog that stays until it is done.
func (u *UI) work(d *dialog, run func() error, done func()) {
	d.busy, d.problem = true, ""
	go func() {
		err := run()
		u.post(func() {
			d.busy = false
			if err != nil {
				d.problem = sentence(err.Error())
				if err.Error() == "canceled" {
					d.problem = ""
				}
				return
			}
			if done != nil {
				done()
			}
		})
	}()
}

func (u *UI) info(title, text string) {
	d := u.show(title)
	long := len(text) > 400 || strings.Count(text, "\n") > 6
	if long {
		d.width = 680
	}
	d.body = func(f *form) {
		if long {
			f.view("", text, 300)
		} else {
			f.plain(text)
		}
	}
	d.accept = "OK"
}

func (u *UI) confirm(title, text, accept string, fn func()) *dialog {
	d := u.show(title)
	d.body = func(f *form) { f.plain(text) }
	d.ok(accept, func() error { u.later(fn); return nil })
	return d
}

// confirmDanger is for what cannot be taken back.
func (u *UI) confirmDanger(title, text, accept string, fn func()) *dialog {
	d := u.confirm(title, first(text, "This cannot be undone."), accept, fn)
	d.danger = true
	if accept == "Discard" {
		d.no = "Keep editing"
	}
	return d
}

func (u *UI) askText(title, label, value string, fn func(string)) *dialog {
	d := u.show(title)
	d.body = func(f *form) { f.text(label, &value) }
	verb := "OK"
	for start, v := range map[string]string{"New ": "Create", "Rename ": "Rename", "Copy ": "Copy"} {
		if strings.HasPrefix(title, start) {
			verb = v
		}
	}
	d.ready = func() string { return firstIf(strings.TrimSpace(value) == "", "Enter a name", "") }
	d.ok(verb, func() error { v := strings.TrimSpace(value); u.later(func() { fn(v) }); return nil })
	return d
}

// confirmDelete keeps the confirmation open on failure. The editor and
// selection only change after the operation succeeds.
func (u *UI) confirmDelete(title, text string, remove func() error, done func()) {
	d := u.show(title)
	d.danger = true
	d.body = func(f *form) { f.plain(text) }
	d.ok("Delete", func() error {
		u.work(d, remove, func() {
			u.finish(d)
			done()
		})
		return nil
	})
}

// scrolled draws a form that scrolls when it needs more room. It returns the
// height that the form has.
func (c canvas) scrolled(k *keep, name string, x, y, w, h, pad int, body func(*form)) int {
	s := k.scroll(name)
	k.begin()
	c.list(s, x, y, w, h, 1, func(c canvas, _ int) int {
		c.reach = true
		f := c.form(k, pad, pad, w-2*pad)
		f.room, f.pad = h, pad
		body(f)
		return f.y + pad
	})
	if len(s.heights) == 0 {
		return h
	}
	return s.heights[0]
}

// rest is what is left of the height of the window, at least min.
func (f *form) rest(least int) int {
	at := f.y
	if !f.fresh {
		at += f.gap
	}
	return max(least, f.room-at-f.pad)
}

func (c canvas) dialog(d *dialog) {
	g := c.gtx
	event.Op(g.Ops, d)
	for {
		if _, ok := g.Event(pointer.Filter{Target: d, Kinds: pointer.Press | pointer.Release | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000}}); !ok {
			break
		}
	}
	if d.keys != nil {
		d.keys(c)
	} else if d == c.top() {
		// Enter is the answer when no field has the keyboard. Questions that come
		// by themselves are left out: a key that was meant for a terminal must not
		// answer them.
		if c.UI.focus == nil && c.pop == nil && c.gtx.Focused(nil) {
			c.UI.focus = d // what had the keyboard is gone
		}
		keysOf(c, d, func(e key.Event) {
			if d.side != nil && d.side.key(c.UI, e.Name) {
				return
			}
			if (e.Name == key.NameReturn || e.Name == key.NameEnter) && d.askID == "" {
				c.later(func() {
					switch {
					case d.safe:
						c.cancel()
					case d.click != "" && !e.Modifiers.Contain(key.ModShortcut):
						d.problem = d.click
					default:
						c.submit(d)
					}
				})
			}
		})
	}
	if d.paint != nil {
		d.paint(c)
		return
	}
	const pad, head = 18, 44
	ww, wh := c.width(), c.height()
	width := min(d.width, ww-32)
	foot := 60
	room := width - 2*pad
	lines := c.footerLines(d, room)
	foot += (lines - 1) * 37
	if d.missing && d.problem != "" {
		if d.ready != nil {
			d.problem = d.ready()
		}
	}
	d.missing = d.missing && d.problem != ""
	if d.problem != "" {
		_, h := c.measure(d.problem, 13, false, room)
		foot += h + 12
	}
	var height int
	switch {
	case d.big:
		width, height = min(max(d.width, 1180), ww-32), wh-32
	case len(d.pages) > 0:
		width = min(max(d.width, 860), ww-32)
		height = min(firstInt(len(d.pages) > 8, 772, 660), wh-32)
	default:
		if d.tall == 0 {
			dry := c
			dry.gtx = g.Disabled()
			dry.gtx.Ops = new(op.Ops)
			d.k.begin()
			f := dry.form(d.k, pad, pad, room-d.side.width(width))
			f.room, f.pad = wh, pad
			d.body(f)
			d.tall = f.y + pad
		}
		height = min(head+max(d.tall, d.side.height())+foot, wh-32)
	}
	x, y, width, height := c.windowFrame(d, width, height)
	inner := height - head - foot
	if len(d.pages) > 0 {
		c.book(d, x, y+head, width, inner)
	} else {
		nav := d.side.width(width)
		if d.side != nil {
			d.side.draw(c, x, y+head, nav, inner)
		}
		tall := c.scrolled(d.k, "body", x+nav, y+head, width-nav, inner, pad, d.body)
		if tall != d.tall {
			d.tall = tall
			g.Execute(op.InvalidateCmd{})
		}
	}
	fy := y + head + inner
	c.box(x+1, fy, width-2, 1, 0, c.border)
	fy += 15
	if d.problem != "" {
		fy += c.para(x+pad, fy-2, width-2*pad, 13, firstInk(d.missing, c.sub, c.bad), d.problem, false) + 12
	}
	c.reach = true
	c.footer1(d, x+pad, fy, width-2*pad)
	if !d.placed {
		d.placed = true
		if c.UI.focus == event.Tag(d) && len(d.pages) == 0 {
			c.UI.focus = d.firstFocus()
		}
	}
}

func (c canvas) footerButtons(d *dialog) []btn {
	no := d.no
	if no == "" && !d.required {
		no = firstIf(d.commit != nil || d.accept == "" && len(d.foot) > 0, "Cancel", "")
	}
	if d.busy && d.halt != nil {
		no = "Stop"
	}
	var list []btn
	if no != "" {
		list = append(list, btn{name: no, fn: c.cancel, pri: d.safe && !d.sure})
	}
	for _, b := range d.foot {
		if b.needs && d.ready != nil {
			b.why = d.ready()
		}
		list = append(list, b)
	}
	if d.accept != "" {
		b := btn{name: d.accept, pri: !d.safe || d.sure, tip: firstIf(d.k.lines, shortcut("Ctrl+Enter"), ""), fn: func() { c.submit(d) }}
		if d.danger && !d.safe {
			b.alarm = true
		}
		if d.ready != nil {
			b.why = d.ready()
		}
		list = append(list, b)
	} else if len(list) == 0 {
		list = append(list, btn{name: "Done", pri: true, fn: c.cancel})
	}
	if d.safe && no != "" { // the better answer stands last
		list = append(list[1:], list[0])
	}
	for i := range list {
		list[i].off = list[i].off || d.busy && list[i].name != no
	}
	return list
}

func (c canvas) footerLines(d *dialog, w int) int {
	f := form{canvas: c}
	total := -8
	for _, b := range append(c.footerButtons(d), d.left...) {
		total += f.widthOf(b) + 8
	}
	if total > w && len(d.left) > 0 {
		return 2
	}
	return 1
}

func (c canvas) footer1(d *dialog, x, y, w int) {
	f := form{canvas: c, k: d.k}
	at := x
	for _, b := range d.left {
		bw := f.widthOf(b)
		f.press(b, at, y, bw, 30)
		at += bw + 8
	}
	if c.footerLines(d, w) > 1 {
		y += 37
	}
	list := c.footerButtons(d)
	if d.says != nil {
		text, more := d.says()
		room := w - 20
		for _, b := range list {
			room -= max(f.widthOf(b), 66) + 8
		}
		// A floating confirmation can intercept the next click in a small
		// Settings window. Use its status area for the latest short success.
		// Warnings, errors and Undo retain their own controls.
		fg := c.sub
		if d == c.top() {
			for i := range c.toasts {
				n := &c.toasts[i]
				if n.act == "" && !n.bad && c.gtx.Now.Before(n.till) && !strings.Contains(n.text, "\n") && c.textW(n.text)+4 <= room {
					n.inFooter = true
					text, fg = n.text, c.fg
				}
			}
		}
		c.hit(d.k.id+".says", x, y, room, 30, more, nil)
		c.small(x, y, room, 30, fg, text)
	}
	at = x + w + 8
	places := make([]int, len(list))
	for i, b := range slices.Backward(list) {
		at -= max(f.widthOf(b), 66) + 8
		places[i] = at
	}
	draw := func(i int) { f.press(list[i], places[i], y, max(f.widthOf(list[i]), 66), 30) }
	// Tab goes in this order. The harmless button is first: whoever types Tab and
	// Enter in a terminal when a question comes must not agree to it.
	first := 0
	if d.safe {
		first = len(list) - 1
	}
	draw(first)
	for i := range list {
		if i != first {
			draw(i)
		}
	}
}

// book is a window with pages, listed at the left.
func (c canvas) book(d *dialog, x, y, w, h int) {
	nav := 168
	if w < 640 {
		nav = 132
	}
	c.gradient(x, y, nav, h, 0, surface{blend(c.panel, c.base, .35), blend(c.panel, c.base, .35)})
	c.box(x+nav, y, 1, h, 0, c.border)
	at, group := 9, ""
	top := make([]int, len(d.pages))
	for i, p := range d.pages {
		if p.off {
			continue
		}
		if p.group != group {
			group = p.group
			at += firstInt(at > 9, 10, 0)
			if group != "" {
				at += 25
			}
		}
		top[i] = at
		at += 32
	}
	// A shortcut can open a page below the fold. Reveal it on entry and
	// resize, then leave the list free to scroll independently of selection.
	s := d.k.scroll("nav")
	if !d.placed || s.view != c.p(h) {
		s.total = c.p(at + 9)
		start := top[d.page]
		s.off = max(float32(c.p(start+32+9)-c.p(h)), min(s.off, float32(c.p(start-9))))
	}
	c.list(s, x, y, nav, h, 1, func(c canvas, _ int) int {
		c.reach = true
		c.box(8, c.slidePage(d, top[d.page]), nav-16, 31, min(c.radius, 7), c.active)
		group := ""
		for i, p := range d.pages {
			if p.off {
				continue
			}
			if p.group != group {
				group = p.group
				if group != "" {
					c.small(18, top[i]-25, nav-24, 24, c.sub, group)
				}
			}
			if c.hit(d.k.id+".page"+digits(i), 8, top[i], nav-16, 31, "", func() { c.turn(d, i) }) && i != d.page {
				c.box(8, top[i], nav-16, 31, min(c.radius, 7), c.hover)
			}
			weight := font.Normal
			if i == d.page {
				weight = font.Medium
			}
			c.label(19, top[i], nav-34, 31, 13, c.fg, p.name, weight)
		}
		return at + 9
	})
	p := d.pages[d.page]
	c.scrolled(d.k, "page:"+p.name, x+nav+1, y, w-nav-1, h, 20, p.body)
}

func (u *UI) turn(d *dialog, i int) {
	if d.k.problem() != nil {
		d.problem = d.k.problem().Error()
		return
	}
	d.problem = ""
	d.page = i
	d.k.auto, d.placed = nil, false
	u.focus = d
}

func (u *UI) turnTo(d *dialog, name string) {
	for i, p := range d.pages {
		if p.name == name && !p.off {
			d.page = i
			d.placed = false
		}
	}
}

// matches finds all words of a query, in any order.
func matches(haystack, query string) bool {
	haystack = strings.ToLower(haystack)
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(haystack, word) {
			return false
		}
	}
	return true
}

func firstIf(ok bool, a, b string) string {
	if ok {
		return a
	}
	return b
}
