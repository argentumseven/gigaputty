package desktop

import (
	"errors"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

type page struct {
	name, icon string
	body       *dialog
	draw       func(canvas)
}

func (d *dialog) addPage(name, icon string) *dialog {
	p := &page{name: name, icon: icon, body: &dialog{title: name}}
	d.pages = append(d.pages, p)
	return p.body
}

func (c canvas) book(d *dialog) {
	if c.focus == d {
		c.focus = d.firstFocus()
	}
	w, h := min(c.width()-36, 900), min(c.height()-34, 676)
	x, y, w, h := c.windowFrame(d, w, h)
	nav := 158
	if w < 780 {
		nav = 138
	}
	selected := c.pageOffset(d)
	c.box(x+18, y+55+selected, nav, 31, c.radius, c.active)
	c.box(x+18, y+62+selected, 3, 17, 1, c.accent)
	for i, p := range d.pages {
		top := y + 55 + 32*i
		over := c.hit(tag(d, i), x+18, top, nav, 31, p.name, func() { d.page = i; c.refocus() })
		if i != d.page && over {
			c.box(x+18, top, nav, 31, c.radius, c.hover)
		}
		c.icon(p.icon, x+26, top+8, 15, c.fg)
		c.text(x+51, top, nav-35, 31, c.fg, p.name)
	}
	foot := 61
	if d.problem != "" {
		foot += 34
		c.text(x+nav+38, y+h-foot, w-nav-62, 32, c.bad, d.problem)
	}
	c.area(x+nav+38, y+55, w-nav-62, h-foot-55, func(c canvas) {
		p := d.pages[d.page]
		if p.draw != nil {
			const minHeight = 382
			if c.height() >= minHeight {
				p.draw(c)
			} else {
				c.list(&p.body.list, 0, 0, c.width(), c.height(), 1, func(r canvas, _ int) int {
					r.area(0, 0, r.width()-8, minHeight, p.draw)
					return minHeight
				})
			}
		} else {
			c.fieldList(p.body, p.body.fields, 0, 0, c.width()+22, c.height(), func() { c.submit(d) })
		}
	})
	edge := x + w - 18
	btn := func(name string, size int, pri bool, fn func()) {
		edge -= size
		c.button(tag(d, name), edge, y+h-47, size, 29, "", name, "", pri, fn)
		edge -= 8
	}
	if d.busy {
		c.text(x+18, y+h-47, w-40, 29, c.sub, "Saving…")
		return
	}
	btn(d.accept, max(63, textWidth(d.accept)+22), true, func() { c.submit(d) })
	if d.connect != nil {
		btn("Connect without saving", 163, false, func() { d.connect(false) })
		btn("Connect privately", 127, false, func() { d.connect(true) })
	}
	btn("Cancel", 64, false, c.cancel)
}

// Keep supplied passwords outside the session object, even for a one-off
// connection. Only the Save button can write the draft to the profile.
func (u *UI) session(existing model.Session) {
	if s := u.sessionByID(existing.ID); existing.ID != "" && s != nil {
		existing = *s
	}
	s := clone(existing)
	s.Protocol = first(s.Protocol, "ssh")
	d := u.show(firstIf(s.ID == "", "New session", "Edit session"))
	main := d.addPage("Connection", "link")
	protocol := u.choice(main, "Protocol", s.Protocol, protocols...)
	host := main.edit("Address", s.Host, "Name or IP address")
	initialPort := ""
	if s.Port > 0 && s.Port != model.DefaultPort(s.Protocol) {
		initialPort = digits(s.Port)
	}
	port := main.edit("Port", initialPort, "")
	name := main.edit("Name", s.Name, "")
	folder := main.edit("Folder", s.Folder, "Campus/Core")
	color := u.choice(main, "Color", s.Color, "", "#c4232f", "#f0963a", "#e3bd4e", "#7ee787", "#62c6ee", "#d2a8ff")
	prod := main.toggle("Production", s.Production)
	retry := main.toggle("Connect again", s.AutoReconnect)
	notes := main.area("Notes", s.Notes, false)
	level := s.Criticality
	device := main.edit("Device", s.Serial.Device, "COM1 or /dev/ttyUSB0")
	local := main.edit("Command", s.Local.Command, "Default shell")
	protocol.change = func() {
		port.set("")
		protocol.changeFocus(u, device, local, host)
	}
	d.pages[0].draw = func(c canvas) {
		w := c.width()
		entry := func(f *field, x, y, width, height int) {
			c.text(x, y, width, 21, c.sub, f.label)
			c.input(f.editor, x, y+26, width, height, f.detail, "", func() { c.submit(d) })
		}
		choice := func(f *field, x, y, width int, value string) {
			c.text(x, y, width, 21, c.sub, f.label)
			c.outline(x, y+26, width, 31, c.radius, c.base, c.border)
			c.text(x+11, y+26, width-35, 31, c.fg, value)
			c.icon("chev", x+width-22, y+36, 11, c.sub)
			c.hit(tag(d, f), x, y+26, width, 31, f.label, f.click)
		}
		primary := w / 4
		choice(protocol, 0, 0, primary, strings.ToUpper(protocol.value()))
		switch protocol.value() {
		case "local":
			entry(local, primary+12, 0, w-primary-12, 31)
		case "serial":
			entry(device, primary+12, 0, w-primary-12, 31)
		default:
			port.detail = digits(model.DefaultPort(protocol.value()))
			entry(host, primary+12, 0, w-primary-110, 31)
			entry(port, w-86, 0, 86, 31)
		}
		width := (w - 146) / 2
		entry(name, 0, 68, width, 31)
		entry(folder, width+12, 68, width, 31)
		choice(color, w-122, 68, 122, first(color.value(), "None"))
		c.text(0, 137, w, 21, c.sub, "Criticality")
		c.outline(0, 163, w, 40, c.radius, c.base, c.border)
		for n := 0; n <= 10; n++ {
			gap := (w - 114) / 10
			x, width := 108+(n-1)*gap, gap
			if n == 0 {
				x, width = 7, 97
			}
			active := level == n
			fg := c.sub
			if c.hit(tag(d, 100+n), x, 168, width, 30, "Criticality", func() { level = n }) || active {
				c.box(x, 168, width, 30, 15, c.hover)
				fg = c.fg
			}
			label := firstIf(n == 0, "Not marked", digits(n))
			c.text(x+max(1, (width-textWidth(label))/2), 168, width, 30, fg, label)
		}
		for i, f := range []*field{prod, retry} {
			y := 211 + 32*i
			c.hit(tag(d, f), 0, y, w, 32, f.label, func() { f.check = !f.check })
			dx := 0
			bg := c.border
			if f.check {
				dx = 14
				bg = c.primary.top
			}
			c.box(0, y+7, 32, 18, 9, bg)
			c.dot(9+dx, y+16, 7, rgb(0xffffff))
			c.text(42, y, w-43, 32, c.fg, firstIf(i == 0, "Production · mark it and ask before buttons and pastes", "Connect again by itself when the connection breaks"))
		}
		entry(notes, 0, 281, w, c.height()-312)
	}
	login := d.addPage("Sign-in", "key")
	user := login.edit("Username", s.Username, "")
	cred := u.option(login, "Session", "CredentialID", s.CredentialID)
	login.note("Leave blank to keep saved secrets. Connect without saving uses supplied passwords for this connection only.")
	secret := login.password("Password")
	enable := login.password("Enable password")
	proxy := login.password("Proxy password")
	code := login.password("One-time code secret")
	var apply []func() error
	add := func(p *dialog, v any, skip ...string) { apply = append(apply, u.fields(p, v, skip...)) }
	add(d.addPage("Encryption", "shield"), &s.SSH, "Jump", "Forwards", "Command", "Env", "NoPTY")
	jump := d.addPage("Jump hosts, proxy", "split")
	add(jump, &s.Proxy)
	advanced := d.addPage("Terminal", "script")
	add(advanced, &s.Terminal)
	look := d.addPage("Look and logs", "eye")
	apply = append(apply, u.only(look, &s, "Highlight", "Logging", "ButtonBar", "Tags"))
	after := d.addPage("After sign-in", "right")
	apply = append(apply, u.only(after, &s, "LoginSteps", "KeepAlive", "Triggers"), u.only(jump, &s.SSH, "Jump", "Forwards"), u.only(after, &s.SSH, "Command", "Env", "NoPTY"))
	other := d.addPage("Device options", "settings")
	other.section("Serial console")
	add(other, &s.Serial, "Device")
	other.section("Local shell")
	add(other, &s.Local, "Command")
	other.section("Telnet and FTP")
	add(other, &s.Telnet)
	read := func() (app.Passwords, error) {
		s.Protocol = protocol.value()
		s.Name = name.value()
		s.Folder = folder.value()
		s.Color = color.value()
		s.Notes = notes.value()
		s.Criticality = level
		s.Production = prod.check
		s.AutoReconnect = retry.check
		s.Host = strings.TrimSpace(host.value())
		s.Username = user.value()
		s.CredentialID = cred()
		s.Serial.Device = device.value()
		s.Local.Command = local.value()
		s.Port = 0
		switch s.Protocol {
		case "local":
			s.Host = ""
		case "serial":
			s.Host = ""
			if strings.TrimSpace(s.Serial.Device) == "" {
				return app.Passwords{}, errors.New("Enter a serial device")
			}
		default:
			if s.Host == "" {
				return app.Passwords{}, errors.New("Enter a host or IP address")
			}
			n, err := strconv.Atoi(first(strings.TrimSpace(port.value()), digits(model.DefaultPort(s.Protocol))))
			if err != nil || n < 1 || n > 65535 {
				return app.Passwords{}, errors.New("Enter a port between 1 and 65535")
			}
			s.Port = n
		}
		for _, fn := range apply {
			if err := fn(); err != nil {
				return app.Passwords{}, err
			}
		}
		return app.Passwords{Login: entered(secret), Enable: entered(enable), Proxy: entered(proxy), Code: entered(code)}, model.CheckCriticality(s.Criticality)
	}
	d.ok(firstIf(s.ID == "", "Create", "Save"), func() error {
		passwords, err := read()
		if err != nil {
			return err
		}
		draft := clone(s)
		d.busy = true
		go func() {
			saved, err := u.a.SaveSession(draft, passwords)
			u.post(func() {
				d.busy = false
				if err != nil {
					d.problem = err.Error()
					return
				}
				u.finish(d)
				u.toast("Saved · " + saved.Name)
			})
		}()
		return nil
	})
	d.connect = func(private bool) {
		passwords, err := read()
		if err != nil {
			d.problem = err.Error()
			return
		}
		info, err := u.a.ConnectOnce(s, passwords, private)
		if err != nil {
			d.problem = err.Error()
			return
		}
		u.finish(d)
		if p := u.top(); p != nil && p.quick {
			u.finish(p)
		}
		u.add(info)
	}
	protocol.changeFocus(u, device, local, host)
}

func (f *field) changeFocus(u *UI, device, local, host *field) {
	switch f.value() {
	case "serial":
		u.focus = device.editor
	case "local":
		u.focus = local.editor
	default:
		u.focus = host.editor
	}
}
