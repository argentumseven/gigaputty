package desktop

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Web requests: any HTTP API behind a button.

type requestEditor struct {
	x, was model.Request
	secret secretField
	fresh  bool
	busy   bool
	paper  *paper
}

var requestTags = [][2]string{{"Session", "{{session}}"}, {"Address", "{{host}}"}, {"Selection", "{{selection}}"}, {"Date", "{{date}}"}, {"Ask…", "{{?Reason}}"}, {"Choose…", "{{?Minutes|15|60|240}}"}}

func blankRequest() model.Request {
	return model.Request{Name: "New request", Method: "POST", Body: `{ "host": "{{session}}", "note": "{{?Reason}}" }`, Confirm: true}
}

func (w *automationWindow) request(v *app.RequestView) {
	r := &requestEditor{paper: w.u.newPaper("network-common", "automation")}
	if w.req != nil {
		w.req.paper.stop()
	}
	if v == nil {
		r.x, r.fresh = blankRequest(), true
	} else {
		r.x, r.secret.saved = clone(v.Request), v.Secret
	}
	r.was = clone(r.x)
	w.req = r
}

func (r *requestEditor) changed() bool {
	return r.secret.text != "" || r.secret.forget || !sameJSON(r.x, r.was) || r.fresh && r.x.URL != ""
}

func (w *automationWindow) requests(c canvas, width, h int) {
	u := w.u
	if w.req == nil {
		if len(u.auto.Requests) > 0 {
			w.request(&u.auto.Requests[0])
		} else {
			w.request(nil)
		}
	}
	r, k := w.req, w.keep("page")
	x := &r.x
	t := u.current()
	id := ""
	if t != nil && !t.blank {
		id = t.info.ID
	}
	save := func(then func(id string)) {
		if !r.changed() {
			if then != nil {
				then(x.ID)
			}
			return
		}
		y := clone(*x)
		y.Headers = slices.DeleteFunc(y.Headers, func(h model.Header) bool { return strings.TrimSpace(h.Name) == "" })
		secret := r.secret.value()
		if y.Auth == "" {
			secret = nil
			if r.secret.saved {
				none := ""
				secret = &none
			}
		}
		r.busy = true
		fetchOr(u, func() (model.Request, error) { return u.a.SaveRequest(y, secret) }, func(s model.Request, err error) {
			r.busy = false
			if err != nil {
				u.problem(err)
				return
			}
			u.refreshAutomation()
			r.x, r.was, r.fresh = clone(s), clone(s), false
			r.secret = secretField{saved: y.Auth != "" && (secret != nil && *secret != "" || secret == nil && r.secret.saved)}
			if then != nil {
				then(s.ID)
			}
		})
	}
	send := func() {
		if x.URL == "" || r.busy {
			return
		}
		save(func(request string) {
			r.busy = true
			delete(u.answers, request)
			go func() {
				_, err := u.a.SendRequest(request, id) // the answer comes as an event
				u.post(func() {
					if r.busy = false; u.answers[request].Error == "" {
						u.problem(err)
					}
				})
			}()
		})
	}
	var list []btn
	if x.ID != "" {
		list = append(list, btn{name: "Delete…", off: r.busy, fn: func() {
			gone := x.ID
			text := "This removes the saved request and its credentials. Buttons that use it will stop working."
			if r.changed() {
				text += " Unsaved edits will be lost."
			}
			u.confirmDelete("Delete "+r.was.Name+"?", text, func() error { return u.a.DeleteRequest(gone) }, func() {
				delete(u.answers, gone)
				r.paper.stop()
				w.req = nil
				u.refreshAutomation()
			})
		}})
	}
	list = append(list, btn{name: "Add to a button bar…", off: x.URL == "" || r.busy, fn: func() {
		save(func(request string) {
			var items []entry
			for _, b := range u.state.Bars {
				items = append(items, entry{name: b.Name, run: func() {
					b := clone(b)
					b.Buttons = append(b.Buttons, model.Button{Label: x.Name, Action: "request", Value: request})
					fetch(u, func() (model.ButtonBar, error) { return u.a.SaveBar(b) }, func(b model.ButtonBar) { u.toast("Added to " + b.Name) })
				}})
			}
			u.openMenu(items...)
		})
	}}, btn{name: "Save", off: !r.changed() || x.URL == "" || r.busy, fn: func() { save(nil) }}, btn{name: "Send", pri: true, off: r.busy, why: firstIf(x.URL == "", "Enter an address first", ""), fn: send})
	top := w.head(c, width, "Web requests", "Put any HTTP API behind a button", false, list...)
	half := min(max(230, (h-top)*60/100), 470)
	c.scrolled(k, "body", 1, top, width-2, half, 14, func(f *form) {
		var tabs []btn
		for i := range u.auto.Requests {
			v := &u.auto.Requests[i]
			tabs = append(tabs, btn{name: v.Name, pri: v.ID == x.ID, fn: func() {
				if v.ID != x.ID {
					w.guard(func() { w.request(v) })
				}
			}})
		}
		if x.ID == "" {
			tabs = append(tabs, btn{name: first(x.Name, "New request"), pri: true, fn: func() {}})
		} else {
			tabs = append(tabs, btn{name: "Request", icon: "plus", tip: "New web request", fn: func() { w.guard(func() { w.request(nil) }) }})
		}
		f.buttons(tabs...)
		f.row(flex(1, 170, func(f *form) { f.text("Name", &x.Name) }), fix(100, func(f *form) {
			f.pick("Method", &x.Method, options("GET", "GET", "POST", "POST", "PUT", "PUT", "PATCH", "PATCH", "DELETE", "DELETE", "HEAD", "HEAD"))
		}), flex(3, 300, func(f *form) {
			f.text("Address", &x.URL, opt{mono: true, hint: "https://monitor.example.net/api/maintenance", submit: send})
		}))
		if x.Method != "GET" && x.Method != "HEAD" {
			y := f.next(26)
			f.small(f.x, y, 60, 26, f.sub, "Body")
			at := f.x + f.w
			for i := len(requestTags) - 1; i >= 0; i-- {
				v := requestTags[i]
				b := btn{name: v[0], tip: "Puts " + v[1] + " into the body", fn: func() {
					if b := k.eds[&x.Body]; b != nil {
						b.ed.Insert(v[1])
						u.focus = b.ed
					}
				}}
				bw := f.widthOf(b)
				at -= bw
				f.press(b, at, y, bw, 25)
				at -= 6
			}
			f.gap = 7
			f.area("", &x.Body, 116)
			f.gap = 14
		}
		for i := range x.Headers {
			v := &x.Headers[i]
			y := f.next(31)
			one := min(230, f.w*35/100)
			b := f.bind(&v.Name, false, opt{mono: true})
			f.field(b.ed, f.x, y, one, 31, opt{mono: true, hint: "Header"})
			f.sync(b, &v.Name)
			b = f.bind(&v.Value, false, opt{mono: true})
			f.field(b.ed, f.x+one+8, y, f.w-one-8-32, 31, opt{mono: true, hint: "Its value"})
			f.sync(b, &v.Value)
			f.tool(f.id("nohead"), f.x+f.w-26, y+3, 25, "x", "Remove the header", false, func() { x.Headers = slices.Delete(x.Headers, i, i+1) })
		}
		cells := []cell{fix(230, func(f *form) {
			f.choose("Signs in with", x.Auth, options("", "Nothing", "bearer", "A token", "basic", "User name and password", "header", "A token in its own header"), func(v string) {
				x.Auth, x.AuthName = v, firstIf(v == "header", "X-API-Key", "")
			})
		})}
		if x.Auth == "basic" || x.Auth == "header" {
			cells = append(cells, flex(1, 170, func(f *form) {
				f.text(firstIf(x.Auth == "basic", "User name", "Name of the header"), &x.AuthName, opt{mono: true})
			}))
		}
		if x.Auth != "" {
			cells = append(cells, flex(1, 230, func(f *form) {
				r.secret.draw(f, firstIf(x.Auth == "basic", "Password", "Token"), "Asked for when needed")
			}))
		}
		f.row(cells...)
		f.toggle("Ask before sending", &x.Confirm)
		f.buttons(btn{name: "Header", icon: "plus", fn: func() { x.Headers = append(x.Headers, model.Header{}) }})
		if id != "" {
			f.note("Values like {{session}} come from " + t.title() + ".")
		} else {
			f.note("Values like {{session}} come from the open session.")
		}
	})
	// The answer
	c.box(1, top+half, width-2, 1, 0, c.border)
	y := top + half + 1
	c.gradient(1, y, width-2, 36, 0, surface{blend(c.panel, c.base, .25), blend(c.panel, c.base, .25)})
	c.box(1, y+36, width-2, 1, 0, c.border)
	c.label(14, y, 100, 36, 13, c.fg, "Answer", font.Medium)
	text, say, col := "", firstIf(r.busy, "Waiting for the answer…", "The answer appears here."), c.sub
	if a, ok := u.answers[x.ID]; ok && !r.busy {
		switch {
		case a.Error != "":
			say, col = sentence(a.Error), c.palette.bad
		case a.Answer != nil:
			text, say = a.Answer.Body, "The answer is empty."
			var out bytes.Buffer
			if len(text) < 1<<20 && json.Indent(&out, []byte(text), "", "  ") == nil {
				text = out.String()
			}
			s := a.Answer.Text + ", " + digits(int(a.Answer.Ms)) + " ms" + firstIf(a.Answer.Cut, ", only its beginning", "")
			ink := c.up
			if a.Answer.Status >= 400 {
				ink = c.palette.bad
			}
			c.small(80, y, width-170, 36, ink, s)
		}
	}
	if text == "" {
		c.para(14, y+48, width-28, 13, col, say, false)
		return
	}
	hk := w.keep("answer")
	hk.begin()
	f := c.form(hk, 0, 0, width)
	bw := f.widthOf(btn{name: "Copy"})
	f.press(btn{name: "Copy", fn: func() { u.copy(text) }}, width-bw-10, y+4, bw, 27)
	r.paper.draw(c, 1, y+37, width-2, h-y-38, text, false)
}
