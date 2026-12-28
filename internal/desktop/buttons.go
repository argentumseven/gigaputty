package desktop

import (
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
)

// The editor of the button bars: the buttons in the order that they have on
// screen, what the chosen one does, and its macro with a preview.

type buttonEditor struct {
	k, side, right *keep
	bar, saved     model.ButtonBar
	sel            int
	drag           int
	m              macroField
	pat            patternEditor
	pattern        string // the one of the chosen bubble
	validate       bool
	help, live     bool
	helpTab        int
	find           string
	hotkey, caught bool
	keys           bool // identity of the field for the shortcut
	shown          string
	preview        app.MacroPreview
	checked, found string // the text that was looked at for a password, and where that is
	scripts        loaded[app.ScriptList]
}

func (u *UI) editBar(bar, button string) {
	b := u.barByID(bar)
	if b == nil {
		b = u.barFor(u.current())
	}
	if b == nil {
		return
	}
	e := &buttonEditor{k: newKeep(), side: newKeep(), right: newKeep(), drag: -1}
	e.open(*b, button)
	d := u.show("Buttons")
	d.private = false
	d.paint = func(c canvas) { e.draw(c, d) }
	d.unsaved = e.dirty
	d.leave = func() bool {
		if !e.dirty() {
			return true
		}
		u.confirmDanger("Discard the changes?", "The bar "+e.bar.Name+" has changes that are not saved.", "Discard", func() { e.bar = clone(e.saved); u.finish(d) })
		return false
	}
}

func (e *buttonEditor) open(b model.ButtonBar, button string) {
	e.saved, e.bar = clone(b), clone(b)
	e.choose(max(0, slices.IndexFunc(b.Buttons, func(x model.Button) bool { return button != "" && x.ID == button })))
}

func (e *buttonEditor) choose(i int) {
	e.sel = i
	e.m.reset()
	e.pat = patternEditor{}
	e.validate = false
}

func (e *buttonEditor) dirty() bool { return !reflect.DeepEqual(e.bar, e.saved) }

func (e *buttonEditor) put(list []model.Button, at int) {
	e.bar.Buttons = list
	e.choose(min(max(at, 0), max(0, len(list)-1)))
}

func (e *buttonEditor) save(u *UI, then func()) {
	b := clone(e.bar)
	fetch(u, func() (model.ButtonBar, error) { return u.a.SaveBar(b) }, func(saved model.ButtonBar) {
		if reflect.DeepEqual(e.bar, b) {
			e.bar = clone(saved)
		} else {
			e.bar.ID = saved.ID
		}
		e.saved = clone(saved)
		u.state = u.a.State()
		u.barDraft = nil
		u.toast(saved.Name + " is saved")
		if then != nil {
			then()
		}
	})
}

// instead opens another bar, after the changes of this one were settled.
func (e *buttonEditor) instead(u *UI, fn func()) {
	if !e.dirty() {
		fn()
		return
	}
	d := u.confirm("Save the changes?", "The bar "+e.bar.Name+" has changes that are not saved.", "Save", func() { e.save(u, fn) })
	d.left = append(d.left, btn{name: "Discard", danger: true, fn: func() { u.finish(d); fn() }})
}

func (e *buttonEditor) draw(c canvas, d *dialog) {
	u := c.UI
	w, h := c.width(), c.height()
	c.wall()
	e.k.begin()
	head := []btn{
		{name: "Save", pri: true, off: !e.dirty(), fn: func() { e.save(u, nil) }},
		{name: "Close", fn: c.cancel},
	}
	if e.bar.Builtin {
		head = append(head, btn{name: "Restore the original…", fn: func() {
			u.confirmDanger("Restore "+e.bar.Name+"?", "All your changes to this bar are dropped.", "Restore", func() {
				id := e.bar.ID
				fetch(u, func() (bool, error) { return true, u.a.DeleteBar(id) }, func(bool) {
					u.state = u.a.State()
					u.barDraft = nil
					if b := u.barByID(id); b != nil {
						e.open(*b, "")
					}
				})
			})
		}})
	}
	c.benchHead(e.k, "Buttons", "Bars, macros and hotkeys", head...)
	gap := c.between
	top, bottom := 2*gap+headBar, h-gap
	nav := min(204, w/6)
	c.plate(gap, top, nav, bottom-top, c.side, false)
	c.area(gap, top, nav, bottom-top, func(c canvas) { e.bars(c) })
	left := 2*gap + nav
	n := e.ribbonHeight(w - gap - left)
	c.plate(left, top, w-gap-left, n, c.side, false)
	c.area(left, top, w-gap-left, n, func(c canvas) { e.ribbon(c) })
	top += n + gap
	if len(e.bar.Buttons) == 0 {
		c.plate(left, top, w-gap-left, bottom-top, c.side, false)
		c.text(left+18, top+14, 400, 24, c.sub, "This bar is empty. Add a button above.")
		return
	}
	e.sel = min(e.sel, len(e.bar.Buttons)-1)
	b := &e.bar.Buttons[e.sel]
	right := 0
	if b.Action == "send" || b.Action == "" {
		right = (w - gap - left) * 38 / 100
	}
	main := w - gap - left - firstInt(right > 0, right+gap, 0)
	c.plate(left, top, main, bottom-top, c.side, false)
	c.area(left, top, main, bottom-top, func(c canvas) {
		c.scrolled(e.side, "button"+e.bar.ID+digits(e.sel), 0, 0, main, bottom-top, 18, func(f *form) { e.form(f, b) })
	})
	if right == 0 {
		return
	}
	x := left + main + gap
	e.right.begin()
	if e.help {
		c.plate(x, top, right, bottom-top, c.side, false)
		c.area(x, top, right, bottom-top, func(c canvas) { e.guide(c) })
		return
	}
	half := (bottom - top - gap) * 55 / 100
	c.plate(x, top, right, half, c.side, false)
	c.area(x, top, right, half, func(c canvas) { e.sample(c, b) })
	c.plate(x, top+half+gap, right, bottom-top-half-gap, c.side, false)
	c.area(x, top+half+gap, right, bottom-top-half-gap, func(c canvas) { e.steps(c, b) })
}

func (e *buttonEditor) bars(c canvas) {
	u := c.UI
	f := c.form(e.k, 8, 9, c.width()-16)
	f.press(btn{name: "New bar", icon: "plus", fn: func() {
		e.instead(u, func() {
			u.askText("New button bar", "Name", "", func(v string) {
				if v == "" {
					return
				}
				fetch(u, func() (model.ButtonBar, error) {
					return u.a.SaveBar(model.ButtonBar{Name: v, Buttons: []model.Button{freshButton()}})
				}, func(b model.ButtonBar) {
					u.state = u.a.State()
					e.open(b, "")
				})
			})
		})
	}}, f.x, f.y, f.w, 29)
	groups := barGroups(u.state.Bars)
	c.list(e.k.scroll("bars"), 0, 46, c.width(), c.height()-50, len(groups), func(c canvas, i int) int {
		c.reach = true
		g := groups[i]
		y := 4
		if g.name != "" {
			c.small(17, 4, c.width()-24, 22, c.sub, g.name)
			y = 28
		}
		for _, b := range g.bars {
			on := b.ID == e.bar.ID
			if c.hit("eb-"+b.ID, 8, y, c.width()-16, 27, "", func() { e.instead(u, func() { e.open(*u.barByID(b.ID), "") }) }) && !on {
				c.box(8, y, c.width()-16, 27, min(c.radius, 6), c.hover)
			}
			if on {
				c.box(8, y, c.width()-16, 27, min(c.radius, 6), c.active)
			}
			c.text(17, y, c.width()-34, 27, c.fg, b.Name)
			y += 28
		}
		return y + 6
	})
}

func (e *buttonEditor) grid(w int) (cols, slot int) {
	cols = max(1, (w-24+barGap)/(barSlot+barGap))
	return cols, (w - 24 - (cols-1)*barGap) / cols
}

func (e *buttonEditor) ribbonHeight(w int) int {
	cols, _ := e.grid(w)
	lines := min(4, max(1, (len(e.bar.Buttons)+cols-1)/cols))
	return 50 + lines*(barHigh+barGap) + 6
}

func (e *buttonEditor) ribbon(c canvas) {
	w := c.width()
	list := e.bar.Buttons
	f := c.form(e.k, 12, 0, w-24)
	x := w - 12
	at := e.sel
	for _, b := range []btn{
		{name: "Button", icon: "plus", fn: func() { e.put(slices.Insert(slices.Clone(list), min(at+1, len(list)), freshButton()), at+1) }},
		{name: "Remove", off: len(list) == 0, fn: func() { e.put(slices.Delete(slices.Clone(list), at, at+1), at-1) }},
		{name: "Duplicate", off: len(list) == 0, fn: func() {
			n := list[at]
			n.ID, n.Hotkey, n.Label = "", "", n.Label+" copy"
			e.put(slices.Insert(slices.Clone(list), at+1, n), at+1)
		}},
		{name: "→", tip: "Move it to the right", off: at >= len(list)-1, fn: func() { e.put(moveTo(list, at, at+1), at+1) }},
		{name: "←", tip: "Move it to the left", off: at < 1, fn: func() { e.put(moveTo(list, at, at-1), at-1) }},
	} {
		bw := f.widthOf(b)
		x -= bw
		f.press(b, x, 9, bw, 29)
		x -= 7
	}
	left := 12
	if e.bar.Builtin {
		c.label(14, 8, 260, 31, 14, c.fg, e.bar.Name, font.Medium)
		tw, _ := c.measure(e.bar.Name, 14, false, 0)
		left += tw + 16
	} else {
		f.inline("barname", 12, 8, 190, 31, e.bar.Name, opt{}, func(s string) { e.bar.Name = s })
		left += 204
	}
	const hint = "In the order they have on screen. Drag to rearrange."
	if tw := c.textW(hint); left+tw+10 < x {
		c.text(left, 8, tw+4, 31, c.sub, hint)
	}
	cols, slot := e.grid(w)
	lines := (len(list) + cols - 1) / cols
	c.list(e.k.scroll("ribbon"), 0, 47, w, c.height()-48, lines, func(c canvas, line int) int {
		c.reach = true
		for i := line * cols; i < min(len(list), (line+1)*cols); i++ {
			x := 12 + i%cols*(slot+barGap)
			id := "ebb" + digits(i)
			over := c.touch(id, x, 2, slot, barHigh, "", touch{
				click: func() { e.choose(i) },
				drag: func() {
					if e.drag < 0 {
						e.choose(i)
						e.drag = i
					}
					to := line*cols + under(c, cols, slot)
					if to >= len(list) {
						to = len(list) - 1
					}
					if to >= 0 && to != e.drag {
						e.put(moveTo(e.bar.Buttons, e.drag, to), to)
						e.drag = to
					}
				},
				drop: func(bool) { e.drag = -1 },
			})
			c.drawButton(list[i], x, 2, slot, over, i == e.sel)
		}
		return barHigh + barGap
	})
}

// under is how far the button below the mouse is from the first one of the
// line that c draws.
func under(c canvas, cols, slot int) int {
	x, y := c.mouse.X-c.ox-12+barGap/2, c.mouse.Y-c.oy
	line := y / (barHigh + barGap)
	if y < 0 {
		line = (y - barHigh - barGap + 1) / (barHigh + barGap)
	}
	return line*cols + min(cols-1, max(0, x/(slot+barGap)))
}

// drawButton is a button of a bar as it looks while the bar is changed.
func (c canvas) drawButton(b model.Button, x, y, w int, over, on bool) {
	if on {
		c.outline(x, y, w, barHigh, min(c.radius, 7), c.active, c.accent)
	} else {
		c.bevel(x, y, w, barHigh, false, over)
	}
	c.buttonLabel(b, x, y, w, c.fg)
}

var singleAsk = options("", "In production", "always", "Always", "never", "Never")
var anyAsk = options("", "In production and for several sessions", "many", "Only for several sessions", "always", "Always", "never", "Only for production broadcasts")

func (e *buttonEditor) form(f *form, b *model.Button) {
	f.profileWarning("Buttons are")
	f.row(
		flex(1, 110, func(f *form) { f.text("Label", &b.Label) }),
		flex(2, 150, func(f *form) { f.text("Tooltip", &b.Tooltip) }),
		fix(124, func(f *form) { e.shortcut(f, b) }),
		fix(118, func(f *form) { f.marker("Marker", &b.Color) }),
	)
	e.does(f, b)
	send := b.Action == "send" || b.Action == ""
	if send {
		cur := macro.Token{Kind: "text"}
		tokens := macro.Tokens(b.Value)
		if e.m.sel >= 0 && e.m.sel < len(tokens) {
			cur = tokens[e.m.sel]
		}
		y := f.next(29)
		f.small(f.x, y, f.w-200, 29, f.sub, "Text to send"+firstIf(f.w > 420, ". Click a bubble to change it.", ""))
		x := f.x + f.w
		help := btn{name: "Help", icon: "help", pri: e.help, fn: func() { e.help = !e.help }}
		w := f.widthOf(help)
		f.press(help, x-w, y, w, 29)
		if cur.Kind != "text" {
			x -= w + 7
			b := btn{name: "Insert", icon: "plus", tip: "Shows what can be inserted after this bubble", fn: func() { e.m.sel = -1 }}
			w = f.widthOf(b)
			f.press(b, x-w, y, w, 29)
		}
		f.gap = 8
		f.macro(&e.m, b.Value, 76, func(s string) { b.Value = s })
		f.gap = 10
		if e.preview.Error != "" {
			f.fails(sentence(e.preview.Error))
		}
		e.written(f, b)
		f.gap = 14
		if cur.Kind != "text" {
			e.tag(f, b, cur)
		} else {
			e.inserts(f, b)
		}
	}
	if b.Action == "command" || b.Action == "session" {
		return
	}
	single := singleTarget(*b)
	f.row(flex(1, 220, func(f *form) {
		ask := first(b.Ask, firstIf(b.Confirm, "always", ""))
		opts := anyAsk
		if single {
			opts = singleAsk
			if ask == "many" {
				ask = "never"
			}
		}
		f.choose("Ask before it runs", ask, opts, func(v string) { b.Ask, b.Confirm = v, false })
	}), flex(1, 220, func(f *form) {
		if send {
			f.choose("Send to", firstIf(b.Target == "broadcast", "", b.Target), options("", "This terminal, or all that you type into", "single", "Only this terminal, never several", "all", "All connected sessions"), func(v string) { b.Target = v })
		}
	}))
	if b.Action == "insert" {
		e.written(f, b)
		f.note("Types one line as it is and leaves the cursor behind it. It does nothing while you type into several sessions.")
	}
}

// written warns about a password in the text.
func (e *buttonEditor) written(f *form, b *model.Button) {
	if key := b.Action + "\x00" + b.Value; key != e.checked {
		e.checked, e.found = key, app.WrittenPassword(f.a, *b)
	}
	if e.found == "" {
		return
	}
	f.fails("There seems to be a password in “" + e.found + "”. A button cannot have one, because everybody could read it here and on the screen. Take it out, and type it in the terminal.")
}

func (e *buttonEditor) shortcut(f *form, b *model.Button) {
	y := f.named("Hotkey", 31)
	tag := &e.keys
	keysOnly(f.canvas, tag, func(k key.Event) {
		if !e.hotkey {
			return
		}
		switch {
		case k.Name == key.NameTab && k.Modifiers == 0:
			e.hotkey = false
			return
		case k.Modifiers == 0 && (k.Name == key.NameDeleteBackward || k.Name == key.NameDeleteForward):
			b.Hotkey, e.hotkey = "", false
			return
		}
		if s := chordOf(k); s != "" && (k.Modifiers&^key.ModShift != 0 || strings.HasPrefix(string(k.Name), "F")) {
			b.Hotkey, e.hotkey = s, false
		}
	})
	f.area1(f.x, y, 1, 1, func(c canvas) { event.Op(c.gtx.Ops, tag) })
	if e.hotkey && !f.gtx.Focused(tag) && f.UI.focus == nil {
		if e.caught {
			e.hotkey, e.caught = false, false
		}
	} else if e.hotkey {
		e.caught = true
	}
	edge := f.border
	if f.hit("button-hotkey", f.x, y, f.w, 31, "Click and press the keys. Delete removes them.", func() { e.hotkey, e.caught = true, false; f.UI.focus = tag }) || e.hotkey {
		edge = f.accent
	}
	f.outline(f.x, y, f.w, 31, min(f.radius, 7), f.base, edge)
	switch {
	case e.hotkey:
		f.canvas.text(f.x+10, y, f.w-14, 31, f.accent, "Press the keys")
	case b.Hotkey == "":
		f.canvas.text(f.x+10, y, f.w-14, 31, blend(f.base, f.sub, .7), "None")
	default:
		f.textFont(f.x+10, y, f.w-14, 31, 12, f.fg, b.Hotkey, monospace)
	}
	used := ""
	for i := range commands {
		if b.Hotkey != "" && f.keysFor(commands[i].id) == b.Hotkey {
			used = commands[i].name
		}
	}
	if used != "" {
		f.gap = 5
		f.warns("Also used by " + strings.TrimSuffix(used, "…"))
	}
}

// does is what a button does, and with what.
func (e *buttonEditor) does(f *form, b *model.Button) {
	u := f.UI
	f.row(flex(1, 200, func(f *form) {
		f.choose("What it does", first(b.Action, "send"), options("send", "Sends text or a macro", "insert", "Inserts text without Enter", "session", "Opens a session", "script", "Runs a script", "command", "Does something in this program", "request", "Sends a web request"), func(v string) {
			b.Action, b.Target, b.Value = v, "", firstIf(v == "send", `\r`, "")
			e.m.reset()
		})
	}), flex(2, 240, func(f *form) {
		var opts []option
		label, none := "", ""
		switch b.Action {
		case "insert":
			f.text("Text to type into this terminal", &b.Value, opt{mono: true})
			return
		case "session":
			label, none = "Session", "Save a session first."
			for _, s := range u.state.Sessions {
				opts = append(opts, option{value: s.ID, name: strings.Trim(s.Folder+"/"+s.Name, "/")})
			}
			slices.SortFunc(opts, func(a, b option) int { return natural(a.name, b.name) })
		case "script":
			label, none = "Script", "Write a script first."
			l, _ := e.scripts.get(u, u.a.Scripts)
			for _, s := range l.Files {
				opts = append(opts, option{value: s.Path, name: s.Name})
			}
		case "command":
			label = "Command"
			group := ""
			for i := range commands {
				c := &commands[i]
				if strings.HasPrefix(c.id, "space-") || slices.Contains([]string{"log-start", "log-stop", "record-stop"}, c.id) {
					continue
				}
				if c.group != group {
					group = c.group
					opts = append(opts, option{name: group, more: entry{kind: 'h'}})
				}
				opts = append(opts, option{value: c.id, name: strings.TrimSuffix(c.name, "…"), more: entry{icon: c.icon}})
			}
		case "request":
			label, none = "Web request", "Make one under Automation, Web requests."
			for _, r := range u.auto.Requests {
				opts = append(opts, option{value: r.ID, name: r.Name})
			}
		default:
			return
		}
		if len(opts) == 0 {
			f.gap = 24
			f.small(f.x, f.next(50)+22, f.w, 31, f.sub, none)
			return
		}
		if !slices.ContainsFunc(opts, func(o option) bool { return o.value == b.Value && o.more.kind == 0 }) {
			opts = append([]option{{value: b.Value, name: firstIf(b.Value == "", "Choose one", "Does not exist any more")}}, opts...)
		}
		f.choose(label, b.Value, opts, func(v string) { b.Value = v })
	}))
}

var insertions = []struct {
	name string
	list [][2]string
}{
	{"Keys", [][2]string{{"Enter", `\r`}, {"New line", `\n`}, {"Tab", `\t`}, {"Escape", `\e`}, {"Ctrl+C", `\x03`}, {"Ctrl+Z", `\x1a`}, {"Break", "{{break}}"}, {"Pause", `\p`}}},
	{"Values", [][2]string{{"Username", "{{username}}"}, {"Host", "{{host}}"}, {"Date", "{{date}}"}, {"Selection", "{{selection}}"}}},
	{"Ask", [][2]string{{"Ask for a value…", "{{?Value}}"}, {"Pick from a list…", "{{?Choose|first|second}}"}, {"Hidden value…", "{{?!Password}}"}}},
	{"Output", [][2]string{{"Wait for text…", "{{wait:text}}"}, {"Capture text…", `{{wait 5 or continue:(?<value>\S+)}}`}, {"Captured value", "{{$value}}"}, {"If / else…", "{{if:text}}{{else}}{{end}}"}}},
	{"Repeat", [][2]string{{"For each in a list…", "{{for item:a,b,c}}{{$item}}{{end}}"}, {"For a range…", "{{for n:1-4}}{{$n}}{{end}}"}}},
}

func (e *buttonEditor) insert(b *model.Button, src string) {
	b.Value = e.m.insert(src)
	e.pat, e.validate = patternEditor{}, false
}

func (e *buttonEditor) inserts(f *form, b *model.Button) {
	for _, g := range insertions {
		f.row(fix(56, func(f *form) { f.small(f.x, f.next(27), f.w, 27, f.sub, g.name) }), flex(1, 100, func(f *form) {
			widths := make([]int, len(g.list))
			for i, x := range g.list {
				widths[i] = f.textW(x[0]) + 20
			}
			for i, p := range f.flow(27, 6, widths) {
				f.press(btn{name: g.list[i][0], fn: func() { e.insert(b, g.list[i][1]) }}, p.X, p.Y, widths[i], 27)
			}
		}))
		f.gap = 7
	}
	f.gap = 14
}

// patternOf is the pattern in a tag that has one.
func patternOf(t macro.Token) (string, bool) {
	switch t.Kind {
	case "wait":
		return macro.ReadWait(t.Src).Pattern, true
	case "if":
		return macro.ReadIf(t.Src).Pattern, true
	case "ask":
		return macro.ReadAsk(t.Src).Pattern, true
	}
	return "", false
}

func withPattern(t macro.Token, p string) string {
	switch t.Kind {
	case "wait":
		w := macro.ReadWait(t.Src)
		w.Pattern = p
		return w.String()
	case "if":
		i := macro.ReadIf(t.Src)
		i.Pattern = p
		return i.String()
	}
	a := macro.ReadAsk(t.Src)
	a.Pattern = p
	return a.String()
}

// setTag puts another tag in place of the chosen one, if it is one.
func (e *buttonEditor) setTag(b *model.Button, src string) {
	list := macro.Tokens(b.Value)
	i := e.m.sel
	if i < 0 || i >= len(list) {
		return
	}
	kind := list[i].Kind
	list[i].Src = src
	next := macro.Join(list)
	if now := macro.Tokens(next); src != "" && (i >= len(now) || now[i].Src != src || now[i].Kind != kind) {
		return
	}
	b.Value = next
	if src == "" {
		e.m.sel = -1
	}
}

var word1 = regexp.MustCompile(`^\w+$`)
var name1 = regexp.MustCompile(`^[A-Za-z_]\w*$`)

// tag edits the chosen bubble.
func (e *buttonEditor) tag(f *form, b *model.Button, t macro.Token) {
	set := func(src string) { e.setTag(b, src) }
	title := func(s string) func(*form) {
		return func(f *form) {
			y := f.next(29)
			f.canvas.label(f.x, y, f.w-90, 29, 15, f.fg, s, font.Medium)
			d := btn{name: "Remove", fn: func() { set("") }}
			w := f.widthOf(d)
			f.press(d, f.x+f.w-w, y, w, 29)
		}
	}
	pattern := func(label string, names bool) {
		p, _ := patternOf(t)
		e.pattern = p
		f.pattern(&e.pat, label, &e.pattern, names)
		f.later(func() {
			if e.pattern != p {
				set(withPattern(t, e.pattern))
			}
		})
	}
	f.canvas.box(f.x, f.next(1), f.w, 1, 0, f.border)
	at := digits(e.m.sel)
	switch t.Kind {
	case "wait":
		w := macro.ReadWait(t.Src)
		title("Wait for output")(f)
		times := []int{5, 10, 30, 60, 90, 300, w.Seconds}
		slices.Sort(times)
		var opts []option
		for _, n := range slices.Compact(times) {
			opts = append(opts, option{value: digits(n), name: "Up to " + digits(n) + " seconds"})
		}
		f.row(fix(190, func(f *form) {
			f.choose("How long", digits(w.Seconds), opts, func(v string) { w.Seconds, _ = strconv.Atoi(v); set(w.String()) })
		}), fix(190, func(f *form) {
			f.choose("If it does not come", firstIf(w.Soft, "y", ""), options("y", "Carry on", "", "Stop the macro"), func(v string) { w.Soft = v != ""; set(w.String()) })
		}))
		pattern("Until it has", true)
	case "if":
		i := macro.ReadIf(t.Src)
		title("If")(f)
		cells := []cell{fix(190, func(f *form) {
			f.choose("What to test", i.Of, options("output", "The output", "captured", "A captured value", "answer", "An answer"), func(v string) {
				i.Of, i.Name = v, firstIf(v == "output", "", first(i.Name, "value"))
				set(i.String())
			})
		})}
		if i.Of != "output" {
			cells = append(cells, fix(150, func(f *form) {
				f.inlineNamed("Its name", i.Name, opt{mono: true}, func(s string) {
					if s != "" {
						i.Name = s
						set(i.String())
					}
				})
			}))
		}
		f.row(cells...)
		pattern("Contains", true)
	case "ask":
		a := macro.ReadAsk(t.Src)
		plain := func(s string) string {
			return strings.Map(func(r rune) rune { return firstRune(strings.ContainsRune("|{}", r), -1, r) }, s)
		}
		title("Ask before sending")(f)
		widths := []int{200}
		if len(a.Choices) == 0 && !a.Secret {
			widths = append(widths, 160)
		}
		for range a.Choices {
			widths = append(widths, 120)
		}
		if !a.Secret {
			widths = append(widths, 92)
		}
		for i, p := range f.flow(50, 10, widths) {
			field := func(id, label, value string, mono bool, fn func(string)) {
				f.small(p.X, p.Y-3, widths[i], 20, f.sub, label)
				f.inline(id+at, p.X, p.Y+19, widths[i], 31, value, opt{mono: mono}, fn)
			}
			k := i - 1
			switch {
			case i == 0:
				field("q", "Question", a.Label, false, func(s string) {
					if s != "" {
						a.Label = plain(s)
						set(a.String())
					}
				})
			case !a.Secret && i == len(widths)-1:
				f.press(btn{name: "Choice", icon: "plus", fn: func() {
					if len(a.Choices) > 0 {
						a.Choices = append(slices.Clone(a.Choices), "another")
					} else {
						a.Choices = []string{first(a.Default, "first"), "second"}
					}
					a.Default = ""
					set(a.String())
				}}, p.X, p.Y+19, widths[i], 31)
			case len(a.Choices) == 0:
				field("d", "Filled in already", a.Default, true, func(s string) { a.Default = plain(s); set(a.String()) })
			default:
				field("c"+digits(k), firstIf(k == 0, "First choice", "Choice "+digits(k+1)), a.Choices[k], true, func(s string) {
					l := slices.Clone(a.Choices)
					l[k] = plain(s)
					if s == "" && len(l) > 2 {
						l = slices.Delete(l, k, k+1)
					}
					a.Choices = l
					set(a.String())
				})
			}
		}
		f.toggled("Hide what is typed", a.Secret, func(on bool) {
			if a.Secret = on; on {
				a.Choices = nil
			}
			set(a.String())
		})
		f.toggled("Only accept answers that match a pattern", a.Pattern != "" || e.validate, func(on bool) {
			if e.validate = on; !on {
				set(withPattern(t, ""))
			}
		})
		if a.Pattern != "" || e.validate {
			pattern("The whole answer is", false)
		}
	case "for":
		l := macro.ReadFor(t.Src)
		title("Repeat")(f)
		f.row(flex(2, 200, func(f *form) {
			f.inlineNamed("For each value of", l.List, opt{mono: true, hint: "1-8,12 or Gi1/0/1-4"}, func(s string) {
				if s != "" {
					l.List = s
					set(l.String())
				}
			})
		}), flex(1, 110, func(f *form) {
			f.inlineNamed("Call it", l.Name, opt{mono: true}, func(s string) {
				if name1.MatchString(s) {
					l.Name = s
					set(l.String())
				}
			})
		}))
		f.note("Everything up to the next End is repeated. The value is the bubble with its name.")
	case "pause":
		ms := macro.ReadPause(t.Src)
		title("Pause")(f)
		f.slide(strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64)+" seconds", min(max(ms/100, 1), 100), 1, 100, func(n int) { set(macro.Pause(n * 100)) })
	case "captured":
		title("Captured value")(f)
		f.row(fix(190, func(f *form) {
			f.inlineNamed("Its name", strings.TrimSuffix(strings.TrimPrefix(t.Src, "{{$"), "}}"), opt{mono: true}, func(s string) {
				if word1.MatchString(s) {
					set("{{$" + s + "}}")
				}
			})
		}))
		f.note("What a Wait or an If kept under this name.")
	default:
		title(t.Label(patternWords))(f)
		if text := macro.ValueText(t.Src); t.Kind == "value" && text != "" {
			f.plain(text)
			if now := f.current(); now != nil {
				f.note(app.ValueSource(f.a, now.info.ID, macro.ValueName(t.Src)))
			}
		}
		switch t.Kind {
		case "end":
			f.note("Closes the nearest If or Repeat.")
		case "else":
			f.note("What follows runs when the If above does not apply.")
		default:
			f.row(fix(110, func(f *form) { f.small(f.x, f.next(20), f.w, 20, f.sub, "Written as") }), flex(1, 60, func(f *form) { f.canvas.mono(f.x, f.next(20), f.w, 20, f.fg, t.Src) }))
		}
	}
}

func firstRune(ok bool, a, b rune) rune {
	if ok {
		return a
	}
	return b
}

// lines are the output to try a pattern on.
func (e *buttonEditor) lines(u *UI) []string {
	if t := u.current(); e.live && t != nil && t.vt != nil {
		if l := t.lastLines(14); len(l) > 0 {
			return l
		}
	}
	if l := buttonSamples[e.bar.ID]; l != nil {
		return l
	}
	return buttonSamples["cisco-ios"]
}

func (e *buttonEditor) sample(c canvas, b *model.Button) {
	u, w := c.UI, c.width()
	tokens := macro.Tokens(b.Value)
	p, has := "", false
	var t macro.Token
	if e.m.sel >= 0 && e.m.sel < len(tokens) {
		t = tokens[e.m.sel]
		p, has = patternOf(t)
		has = has && (p != "" || e.validate || t.Kind != "ask")
	}
	c.strong(14, 0, w-150, 38, c.fg, "Try it on "+firstIf(e.live, "this session", "sample output"))
	f := c.form(e.right, 14, 0, w-28)
	if u.current() != nil {
		bn := btn{name: firstIf(e.live, "Use the sample", "Use this session"), fn: func() { e.live = !e.live }}
		bw := f.widthOf(bn)
		f.press(bn, w-bw-7, 6, bw, 27)
	}
	c.box(0, 38, w, 1, 0, c.border)
	h := c.height() - 38 - 36
	c.box(1, 39, w-2, h-1, 0, c.base)
	lines := e.lines(u)
	value := p
	c.scrolled(e.right, "sample", 0, 39, w, h-1, 13, func(f *form) { f.sampleLines(&e.pat, lines, &value) })
	c.later(func() {
		if value == p {
			return
		}
		if has {
			e.setTag(b, withPattern(t, value))
		} else {
			e.insert(b, "{{wait 5 or continue:"+value+"}}")
			e.pat = patternEditor{sel: 99}
		}
	})
	y := c.height() - 36
	c.box(0, y, w, 1, 0, c.border)
	x := 14
	say := func(col ink, s string) {
		if tw := c.textW(s); x < w-20 {
			c.text(x, y, min(tw+3, w-x-10), 36, col, s)
			x += tw + 14
		}
	}
	if has && p != "" {
		found, names := captured(p, lines)
		say(firstInk(found, c.up, c.warn), firstIf(found, "Found", "Nothing here matches"))
		for _, n := range names {
			say(c.sub, n[0]+" is "+n[1])
		}
	}
	hint := firstIf(has, "Click words to add bubbles", "Click words to wait for them")
	if tw := c.textW(hint); w-tw-14 > x {
		c.text(w-tw-14, y, tw+3, 36, c.sub, hint)
	}
}

// captured tells whether a pattern matches, and what it keeps.
func captured(p string, lines []string) (found bool, names [][2]string) {
	re, err := rx.Compile(p, false)
	if err != nil {
		return false, nil
	}
	list := re.All(strings.Join(lines, "\n"), 1)
	if len(list) == 0 {
		return false, nil
	}
	s := strings.Join(lines, "\n")
	for _, g := range list[0].Groups {
		if g.Name != "" && g.Start >= 0 {
			names = append(names, [2]string{g.Name, s[g.Start:g.End]})
		}
	}
	return true, names
}

var stepTone = map[string]string{"ask": "info", "wait": "warn", "secret": "info", "if": "keyword", "else": "keyword", "for": "route"}

func (e *buttonEditor) steps(c canvas, b *model.Button) {
	if key := e.bar.ID + digits(e.sel) + "\x00" + b.Value; key != e.shown {
		e.shown = key
		e.preview = c.a.PreviewMacro(b.Value, map[string]string{})
	}
	c.strong(14, 0, c.width()-28, 38, c.fg, "What it does, step by step")
	c.box(0, 38, c.width(), 1, 0, c.border)
	c.scrolled(e.right, "steps", 0, 39, c.width(), c.height()-40, 13, func(f *form) {
		f.gap = 5
		step := func(name, tone, text string, depth int) {
			col := f.sub
			if tone != "" {
				col = f.tone(tone)
			}
			y := f.next(0)
			f.canvas.text(f.x, y, 58, 20, col, name)
			x := f.x + 62 + depth*14
			f.y = y + max(20, f.para(x, y+2, f.x+f.w-x, 12, f.fg, text, true))
		}
		for _, q := range e.preview.Questions {
			step("Ask", "info", q.Label, 0)
		}
		sec := func(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64) + " s" }
		for _, s := range e.preview.Steps {
			text := s.Text
			name := capital(s.Kind)
			switch s.Kind {
			case "secret":
				name, text = "Send", withEnter(text)+", once the device asks for a password"
			case "wait":
				text = "up to " + sec(s.Ms) + " for " + patternWords(s.Text) + firstIf(s.Soft, ", then carry on", "")
			case "sleep":
				text = sec(s.Ms)
			case "if":
				of, rest, ok := strings.Cut(s.Text, "› ")
				switch {
				case !ok || !strings.HasPrefix(of, "‹"):
					text = "the output has " + patternWords(s.Text)
				case rest == ".":
					text = of + "› was found"
				default:
					text = of + "› is " + patternWords(rest)
				}
			}
			step(name, stepTone[s.Kind], text, s.Depth)
		}
		if len(e.preview.Steps) == 0 && e.preview.Error == "" {
			f.note("Nothing yet.")
		}
	})
}

func withEnter(line string) string {
	if s := strings.TrimRight(line, "\r\n"); s != line {
		return s + " and Enter"
	}
	return line
}

// guide explains the tags.
func (e *buttonEditor) guide(c canvas) {
	w := c.width()
	all := c.a.MacroHelp()
	c.strong(14, 0, w-60, 40, c.fg, "How macros work")
	c.tool("help-close", w-34, 7, 26, "x", "Close the help", false, func() { e.help = false })
	c.box(0, 40, w, 1, 0, c.border)
	b := &e.bar.Buttons[e.sel]
	c.scrolled(e.right, "help"+digits(e.helpTab)+firstIf(e.find != "", "f", ""), 0, 41, w, c.height()-42, 14, func(f *form) {
		f.text("", &e.find, opt{hint: "Search, for example: wait", icon: "search"})
		var widths []int
		for _, s := range all {
			widths = append(widths, f.textW(s.Title)+20)
		}
		f.gap = 9
		for i, p := range f.flow(27, 6, widths) {
			f.press(btn{name: all[i].Title, pri: e.find == "" && i == e.helpTab, fn: func() { e.helpTab, e.find = i, "" }}, p.X, p.Y, widths[i], 27)
		}
		var list []macro.HelpEntry
		for i, s := range all {
			for _, x := range s.Entries {
				if e.find == "" && i == e.helpTab || e.find != "" && matches(x.Syntax+" "+x.Text+" "+x.Example+" "+x.Result, e.find) {
					list = append(list, x)
				}
			}
		}
		for _, x := range list {
			f.gap = 12
			y := f.next(1)
			f.canvas.box(f.x, y, f.w, 1, 0, blend(f.panel, f.border, .7))
			f.gap = 9
			y = f.next(0)
			room := f.w
			if x.Example != "" {
				room -= 62
				f.press(btn{name: "Insert", fn: func() { e.insert(b, x.Example) }}, f.x+f.w-54, y, 54, 25)
			}
			f.y = y + max(firstInt(x.Example != "", 25, 0), f.para(f.x, y+3, room, 12, f.tone("info"), x.Syntax, true)+3)
			f.gap = 5
			f.plain(x.Text)
			if x.Example != "" {
				f.gap = 7
				f.box(func(f *form) {
					f.code(x.Example)
					f.gap = 5
					f.note(x.Result)
				})
			}
		}
		if len(list) == 0 {
			f.note("Nothing found.")
		}
	})
}

var buttonSamples = func() map[string][]string {
	linux := []string{"root@web-02:~# systemctl is-active nginx", "failed", "root@web-02:~# ss -tln", "LISTEN  0  511  127.0.0.1:8080  0.0.0.0:*", "root@web-02:~#"}
	windows := []string{`PS C:\Users\svc-admin> Get-Service Spooler,MSSQLSERVER`, "Running  Spooler            Print Spooler", "Stopped  MSSQLSERVER        SQL Server (MSSQLSERVER)", `PS C:\Users\svc-admin>`}
	junos := []string{"admin@fw> show interfaces terse ge-0/0/2", "Interface               Admin Link Proto    Local", "ge-0/0/2.0              up    down inet     10.0.2.1/24", "admin@fw>"}
	return map[string][]string{
		"cisco-ios":        {"sw#show mac address-table | include 7c2e", "  10  0050.56a1.7c2e  DYNAMIC  Gi1/0/14", "  20  0050.56a1.9f07  DYNAMIC  Te1/1/1", "sw#show interfaces Gi1/0/14 | include line", "GigabitEthernet1/0/14 is up, line protocol is up (connected)", "sw#"},
		"cisco-nxos":       {"nx-01# show mac address-table | include 7c2e", "*   10     0050.56a1.7c2e   dynamic  0         F      F    Eth1/14", "nx-01# show interface Eth1/14 brief", "Eth1/14       10      eth  access up      none                       10G(D) --", "nx-01#"},
		"cisco-iosxr":      {"RP/0/RP0/CPU0:pe-01#show ipv4 interface brief", "Interface                      IP-Address      Status          Protocol Vrf-Name", "TenGigE0/0/0/0                 10.0.0.1        Up              Up       default", "RP/0/RP0/CPU0:pe-01#"},
		"cisco-ios-router": {"rt#show interfaces Gi0/0/0 | include line protocol|drops", "GigabitEthernet0/0/0 is up, line protocol is up", "  Input queue: 0/375/0/0 (size/max/drops/flushes); Total output drops: 14", "rt#"},
		"cisco-asa":        {"fw-01# show nameif", "Interface                Name                     Security", "GigabitEthernet0/0       outside                    0", "GigabitEthernet0/1       inside                   100", "fw-01# show conn count", "1284 in use, 9120 most used", "fw-01#"},
		"arista":           {"leaf-01#show interfaces status", "Port       Name        Status       Vlan     Duplex Speed  Type", "Et1        srv-01      connected    10       full   10G    10GBASE-SR", "leaf-01#"},
		"juniper":          junos, "juniper-srx": junos,
		"linux": linux, "linux-debian": linux, "linux-redhat": linux, "linux-other": linux, "sonic": linux, "general": linux,
		"windows": windows, "active-directory": windows,
		"hermes-agent": {"❯ /status", "Session", "Model   llama3.2", "❯ "},
		"ollama-chat":  {">>> /show info", "  Model", "    architecture        llama", ">>> "},
		"llama-cli":    {"available commands:", "  /regen    regenerate the last response", "> "},
		"ai-shell":     {"$ ollama list", "NAME           ID              SIZE", "hermes3:8b     123456789abc    4.7 GB", "$ "},
	}
}()
