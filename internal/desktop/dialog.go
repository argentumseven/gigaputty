package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

type field struct {
	data                      string
	kind, label, detail, icon string
	editor                    *widget.Editor
	change                    func()
	click                     func()
	check                     bool
}

func (f *field) value() string {
	if f.editor != nil {
		return f.editor.Text()
	}
	return f.detail
}

func (f *field) set(s string) {
	if f.editor != nil {
		f.editor.SetText(s)
	} else {
		f.detail = s
	}
}

type dialog struct {
	pages                                    []*page
	page                                     int
	connect                                  func(bool)
	busy                                     bool
	quick                                    bool
	compact                                  bool
	title, accept, secondary, problem, askID string
	fields                                   []*field
	query                                    *widget.Editor
	list                                     widget.List
	commit                                   func() error
	other                                    func()
	cancel                                   func()
	quit                                     bool
	wide                                     bool
	previous                                 string
	cursor                                   int
}

func (d *dialog) append(kind, icon, label, detail string, click func()) *field {
	f := &field{kind: kind, icon: icon, label: label, detail: detail, click: click}
	d.fields = append(d.fields, f)
	return f
}

func (d *dialog) item(icon, label, detail string, click func()) *field {
	return d.append("item", icon, label, detail, click)
}

func (d *dialog) note(s string) {
	if s != "" {
		d.append("note", "", s, "", nil)
	}
}

func (d *dialog) section(s string) { d.append("section", "", s, "", nil) }
func (d *dialog) toggle(name string, on bool) *field {
	f := d.append("toggle", "", name, "", nil)
	f.check = on
	return f
}

func newEditor(value string, multi bool) *widget.Editor {
	e := &widget.Editor{SingleLine: !multi, Submit: !multi}
	e.SetText(value)
	e.SetCaret(utf8.RuneCountInString(value), utf8.RuneCountInString(value))
	return e
}

func (d *dialog) edit(label, value, hint string) *field {
	f := d.append("edit", "", label, hint, nil)
	f.editor = newEditor(value, false)
	return f
}

func (d *dialog) password(label string) *field {
	f := d.edit(label, "", "")
	f.editor.Mask = '•'
	f.editor.InputHint = key.HintPassword
	return f
}

func (d *dialog) area(label, value string, read bool) *field {
	f := d.append("area", "", label, "", nil)
	f.editor = newEditor(value, true)
	f.editor.ReadOnly = read
	if read {
		f.editor.SetCaret(0, 0)
	}
	return f
}

func (d *dialog) firstFocus() event.Tag {
	if d.quick {
		return d
	}
	if len(d.pages) > 0 {
		return d.pages[d.page].body.firstFocus()
	}
	if d.query != nil {
		return d.query
	}
	for _, f := range d.fields {
		if f.editor != nil && !f.editor.ReadOnly {
			return f.editor
		}
	}
	return d
}

func (d *dialog) ok(name string, fn func() error) { d.accept = name; d.commit = fn }
func (d *dialog) alt(name string, fn func())      { d.secondary = name; d.other = fn }
func (u *UI) top() *dialog {
	if len(u.modal) > 0 {
		return u.modal[len(u.modal)-1]
	}
	return nil
}

func (u *UI) show(title string) *dialog {
	d := &dialog{title: title}
	u.modal = append(u.modal, d)
	u.focus = d
	u.wake()
	return d
}

func (u *UI) menu(title string) *dialog {
	d := u.show(title)
	d.query = newEditor("", false)
	u.focus = d.query
	return d
}

func (u *UI) finish(d *dialog) {
	for i, v := range u.modal {
		if v != d {
			continue
		}
		u.modal = append(u.modal[:i], u.modal[i+1:]...)
		fields := d.fields
		for _, p := range d.pages {
			fields = append(fields, p.body.fields...)
		}
		for _, f := range fields {
			if f.editor != nil && f.editor.Mask != 0 {
				f.editor.SetText("")
			}
		}
		u.refocus()
		u.wake()
		return
	}
}

func (u *UI) cancel() {
	if d := u.top(); d != nil && !d.busy {
		u.finish(d)
		if d.cancel != nil {
			d.cancel()
		}
	}
}

func (u *UI) submit(d *dialog) {
	if d != u.top() || d.commit == nil || d.busy {
		return
	}
	if err := d.commit(); err != nil {
		d.problem = err.Error()
		return
	}
	if !d.busy {
		u.finish(d)
	}
}

func (u *UI) info(title, text string) {
	d := u.show(title)
	d.wide = true
	if len(text) > 270 || strings.Count(text, "\n") >= 4 {
		d.area("", text, true)
	} else {
		d.note(text)
	}
}

func (u *UI) confirm(title, text, accept string, fn func()) *dialog {
	d := u.show(title)
	if len(text) > 260 {
		d.area("Review before continuing", text, true)
	} else {
		d.note(text)
	}
	d.ok(accept, func() error { fn(); return nil })
	return d
}

func (u *UI) pick(title string, options []string, chosen func(string)) {
	d := u.menu(title)
	for _, opt := range options {
		d.item("", first(opt, "Use default"), "", func() { u.finish(d); chosen(opt) })
	}
}

func (u *UI) choice(d *dialog, label, value string, opts ...string) *field {
	f := d.item("down", label, value, nil)
	f.click = func() {
		u.pick(label, opts, func(v string) {
			f.detail = v
			if f.change != nil {
				f.change()
			}
		})
	}
	return f
}

func (c canvas) dialog(d *dialog) {
	g := c.gtx
	event.Op(g.Ops, d)
	for {
		_, ok := g.Event(pointer.Filter{Target: d, Kinds: pointer.Press | pointer.Release | pointer.Scroll, ScrollY: pointer.ScrollRange{Min: -10000, Max: 10000}})
		if !ok {
			break
		}
	}
	if len(d.pages) > 0 {
		c.book(d)
		return
	}
	if d.quick {
		c.quickDialog(d)
		return
	}
	if d.compact {
		c.commandDialog(d)
		return
	}
	if c.focus == d {
		c.focus = d.firstFocus()
	}
	ww, wh := c.width(), c.height()
	c.box(0, 0, ww, wh, 0, ink{R: 2, G: 6, B: 12, A: 163})
	width := min(552, ww-40)
	if d.wide {
		width = min(780, ww-40)
	}
	var fields []*field
	needle := ""
	if d.query != nil {
		needle = strings.ToLower(strings.TrimSpace(d.query.Text()))
		if needle != d.previous {
			d.previous = needle
			d.list.Position = layout.Position{}
			d.cursor = 0
		}
	}
	size := 0
	for _, f := range d.fields {
		if needle != "" {
			text := strings.ToLower(f.label + " " + f.detail)
			if f.kind == "section" || !matches(text, needle) {
				continue
			}
		}
		fields = append(fields, f)
		size += f.height(width)
	}
	foot := 64
	header := 64
	if d.query != nil {
		header += 52
	}
	if d.problem != "" {
		foot += 48
	}
	height := min(wh-28, header+foot+max(60, size)+6)
	x, y := (ww-width)/2, (wh-height)/2
	c.plate(x, y, width, height, c.side, false)
	c.label(x+24, y+6, width-90, 52, 19, c.fg, d.title, font.Bold)
	c.tool(tag(d, "x"), x+width-51, y+13, 34, "close", "Close · Esc", false, c.cancel)
	submit := func() { c.submit(d) }
	if d.query != nil {
		submit = func() {
			if d != c.top() {
				return
			}
			cursor := d.cursor
			current := strings.TrimSpace(d.query.Text())
			if !strings.EqualFold(current, needle) {
				cursor = 0
			}
			for _, f := range d.fields {
				if current != "" && (f.kind == "section" || !matches(f.label+" "+f.detail, current)) {
					continue
				}
				if cursor == 0 {
					if f.click != nil {
						f.click()
					}
					return
				}
				cursor--
			}
		}
		c.input(d.query, x+20, y+56, width-40, 40, "Filter…", "search", submit)
	}
	c.box(x+1, y+header-6, width-2, 1, 0, c.border)
	if len(fields) == 0 {
		c.text(x+25, y+header, width-50, 50, c.muted, "No matching items")
	}
	c.fieldList(d, fields, x+12, y+header, width, height-header-foot, submit)
	fy := y + height - foot
	c.box(x+1, fy, width-2, 1, 0, c.border)
	if d.problem != "" {
		c.area(x+22, fy+4, width-44, 44, func(c canvas) {
			l := material.Label(c.theme, 13, d.problem)
			l.Color = c.bad
			l.MaxLines = 2
			l.Font.Typeface = c.uiFont
			middle(c.gtx, l.Layout)
		})
	}
	by, edge := y+height-49, x+width-20
	if d.accept != "" {
		w := buttonWidth(d.accept)
		edge -= w
		c.button(tag(d, "ok"), edge, by, w, 34, "", d.accept, "", true, func() { c.submit(d) })
		edge -= 9
	}
	label := "Close"
	if d.accept != "" {
		label = "Cancel"
	}
	c.button(tag(d, "cancel"), edge-82, by, 82, 34, "", label, "Esc", false, c.cancel)
	if d.other != nil {
		c.button(tag(d, "alt"), x+20, by, min(buttonWidth(d.secondary), edge-x-108), 34, "", d.secondary, "", false, d.other)
	}
}

func (f *field) height(w int) int {
	switch f.kind {
	case "edit":
		return 66
	case "area":
		return 216
	case "section":
		return 36
	case "toggle":
		return 42
	case "note":
		lines := 0
		limit := max(10, (w-55)/9)
		for _, p := range strings.Split(f.label, "\n") {
			lines += 1 + utf8.RuneCountInString(p)/limit
		}
		return lines*21 + 13
	}
	if f.detail != "" {
		return 54
	}
	return 40
}

func matches(haystack, query string) bool {
	for _, word := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(strings.ToLower(haystack), word) {
			return false
		}
	}
	return true
}

func (u *UI) ask(m map[string]any) {
	kind, id := m["kind"].(string), m["id"].(string)
	q := m["question"]
	d := u.show("Confirm")
	d.askID = id
	if t := u.tabs[fmt.Sprint(m["tab"])]; t != nil {
		d.section(t.title() + "  ·  " + t.info.Endpoint)
	}
	reply := func(x any) error {
		raw, err := json.Marshal(x)
		if err != nil {
			return err
		}
		return u.a.Answer(id, raw)
	}
	d.cancel = func() { _ = reply(nil) }
	switch kind {
	case "hostkey":
		var v transport.HostKeyQuestion
		decode(q, &v)
		d.title = "Verify host identity"
		if v.Changed {
			d.title = "Host identity changed"
			d.note("The saved identity does not match. Verify the fingerprint independently before continuing.")
		}
		d.note(v.Host + "   " + v.KeyType + "\n" + v.SHA256)
		if v.Weak != "" {
			d.note(v.Weak)
		}
		if len(v.Known) > 0 {
			d.note("Previously trusted\n" + strings.Join(v.Known, "\n"))
		}
		if v.Certificate != nil {
			d.area("Certificate", pretty(v.Certificate), true)
		}
		d.ok("Trust once", func() error { return reply(transport.Once) })
		d.alt("Trust and save", func() {
			u.confirm("Save this identity?", v.Host+"\n"+v.SHA256, "Save", func() { u.problem(reply(transport.Always)); u.finish(d) })
		})
	case "weak":
		var v transport.WeakQuestion
		decode(q, &v)
		d.title = "Legacy security requested"
		d.note(v.Host + "\n" + v.What + "\n" + strings.Join(v.Offered, ", "))
		d.ok("Allow once", func() error { return reply(transport.Once) })
		if v.CanSave {
			d.alt("Allow and save", func() { u.problem(reply(transport.Always)); u.finish(d) })
		}
	case "secret":
		var v transport.SecretQuestion
		decode(q, &v)
		d.title = first(v.Title, "Authentication")
		d.note(v.Wrong)
		d.note(strings.Join(v.Notes, "\n"))
		value := d.password(first(v.Prompt, "Password"))
		save := &field{}
		if v.CanSave {
			save = d.toggle("Save in vault", false)
		}
		d.ok("Continue", func() error { return reply(map[string]any{"value": value.value(), "save": save.check}) })
	case "login":
		var v transport.LoginQuestion
		decode(q, &v)
		d.title = "Sign in to " + v.Host
		name := d.edit("Username", v.Suggest, "")
		pass, save, savePass := &field{}, &field{}, &field{}
		if v.Password {
			pass = d.password("Password (optional)")
		}
		if v.CanSave {
			save = d.toggle("Remember username", false)
			if v.Password {
				savePass = d.toggle("Save password in vault", false)
			}
		}
		d.ok("Sign in", func() error {
			return reply(transport.LoginAnswer{Username: name.value(), Password: pass.value(), SaveName: save.check, SavePassword: savePass.check})
		})
	case "challenge", "macro":
		var questions []macro.Question
		if kind == "challenge" {
			var v transport.ChallengeQuestion
			decode(q, &v)
			d.title = first(v.Title, "Authentication")
			d.note(v.Instruction)
			d.note(strings.Join(v.Notes, "\n"))
			for _, p := range v.Prompts {
				questions = append(questions, macro.Question{Label: p.Text, Secret: !p.Echo, Default: p.Value})
			}
		} else {
			d.title = "Command input"
			decode(q, &questions)
		}
		var answers []*field
		for _, p := range questions {
			var a *field
			if len(p.Choices) > 0 {
				a = u.choice(d, p.Label, first(p.Default, p.Choices[0]), p.Choices...)
			} else if p.Secret {
				a = d.password(p.Label)
				a.set(p.Default)
			} else {
				a = d.edit(p.Label, p.Default, "")
			}
			answers = append(answers, a)
		}
		d.ok("Continue", func() error {
			var values []string
			for i, f := range answers {
				if p := questions[i].Pattern; p != "" {
					if msg := u.a.CheckAnswer(p, f.value()); msg != "" {
						return errors.New(msg)
					}
				}
				values = append(values, f.value())
			}
			return reply(values)
		})
	case "vault", "vault-new":
		var v struct{ Why, Problem string }
		decode(q, &v)
		d.title = "Unlock vault"
		d.note(v.Why)
		d.note(v.Problem)
		pass := d.password("Passphrase")
		if kind == "vault" {
			d.ok("Unlock", func() error { return reply(pass.value()) })
		} else {
			d.title = "Protect the vault"
			again := d.password("Repeat passphrase")
			d.ok("Create vault", func() error {
				if pass.value() == "" || pass.value() != again.value() {
					return errors.New("Enter the same passphrase twice")
				}
				return reply(vault.Protection{Passphrase: pass.value()})
			})
		}
	case "confirm":
		var v struct {
			Title, Text, Code, Ok string
			Danger                bool
		}
		decode(q, &v)
		d.title = first(v.Title, "Confirm")
		if v.Danger {
			d.section("Review the destination and command")
		}
		d.note(v.Text)
		if v.Code != "" {
			d.area("Command", v.Code, true)
		}
		d.ok(first(v.Ok, "Continue"), func() error { return reply(true) })
	case "wrong-line":
		var w app.Wrong
		decode(q, &w)
		d.title = fmt.Sprintf("Echo mismatch · line %d of %d", w.Line, w.Lines)
		d.area("Sent", w.Sent, true)
		d.area("Received", w.Came, true)
		d.ok("Retry line", func() error { return reply("again") })
		d.alt("Continue unverified", func() { u.problem(reply("on")); u.finish(d) })
	case "receive", "send":
		var v struct{ Dir string }
		decode(q, &v)
		u.finish(d)
		receive := kind == "receive"
		dlg := u.picker("Choose transfer location", v.Dir, receive, !receive, false, func(paths []string) {
			if len(paths) == 0 {
				_ = reply(nil)
			} else if receive {
				_ = reply(paths[0])
			} else {
				_ = reply(paths)
			}
		})
		dlg.askID = id
	default:
		u.cancel()
	}
}

func (u *UI) dismissAsk(id string) {
	for _, d := range u.modal {
		if d.askID == id {
			u.finish(d)
			return
		}
	}
}

func pretty(x any) string { b, _ := json.MarshalIndent(x, "", "  "); return string(b) }

func (c canvas) fieldList(d *dialog, fields []*field, x, y, width, height int, submit func()) {
	c.list(&d.list, x, y, width-24, height, len(fields), func(r canvas, i int) int {
		f := fields[i]
		h, w := f.height(width), width-24
		id := tag(d, f)
		switch f.kind {
		case "section":
			r.heading(12, 4, w-20, h-5, r.accent, f.label)
		case "note":
			r.area(12, 4, w-24, h-7, func(r canvas) {
				l := material.Label(r.theme, 14, f.label)
				l.Color = r.sub
				l.Font.Typeface = r.uiFont
				middle(r.gtx, l.Layout)
			})
		case "edit", "area":
			dy := 4
			if f.label != "" {
				r.small(12, 0, w-20, 23, r.sub, f.label)
				dy = 23
			}
			r.input(f.editor, 10, dy, w-20, h-dy-7, f.detail, "", submit)
		case "toggle":
			if r.hit(id, 2, 1, w-4, h-2, f.label, func() {
				f.check = !f.check
				if f.change != nil {
					f.change()
				}
			}) {
				r.box(2, 1, w-4, h-2, 6, r.hover)
			}
			r.text(12, 0, w-76, h, r.fg, f.label)
			bg, fg, off := r.hover, r.sub, 0
			if f.check {
				bg, fg, off = r.accent, r.onAccent, 14
			}
			r.box(w-47, h/2-10, 34, 20, 10, bg)
			r.dot(w-37+off, h/2, 7, fg)
		case "item":
			if d.query != nil && i == d.cursor {
				r.box(2, 1, w-4, h-2, 5, r.active)
			}
			r.row(id, 2, 0, w-4, h, f.icon, f.label, f.detail, f.detail, f.click)
			if f.click != nil {
				r.icon("right", w-23, (h-16)/2, 16, r.muted)
			}
		}
		return h
	})
}
