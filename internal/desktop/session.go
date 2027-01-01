package desktop

import (
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// secretField is a password that belongs to a session. Nothing typed leaves
// the saved one alone.
type secretField struct {
	text   string
	saved  bool
	forget bool
}

func (s *secretField) value() *string {
	switch {
	case s.text != "":
		v := strings.Clone(s.text)
		return &v
	case s.forget:
		v := ""
		return &v
	}
	return nil
}

func (s *secretField) there() bool { return s.text != "" || s.saved && !s.forget }

func (s *secretField) draw(f *form, label, none string) {
	w := 0
	if s.saved && !s.forget && s.text == "" {
		w = f.textW("Forget it") + 32
	}
	y := f.named(label, 31)
	b := f.bind(&s.text, false, opt{secret: true})
	f.field(b.ed, f.x, y, f.w-w, 31, opt{secret: true, hint: firstIf(s.saved && !s.forget, "Saved", none)})
	f.sync(b, &s.text)
	if w > 0 {
		f.press(btn{name: "Forget it", fn: func() { s.forget = true }}, f.x+f.w-w+8, y, w-8, 31)
	}
}

// listEditor edits a list of files or addresses.
type listEditor struct {
	text string
}

func (e *listEditor) draw(f *form, label, hint string, list *[]string, name func(string) string, files string, more ...option) {
	f.caption(label)
	add := func(l ...string) {
		for _, v := range l {
			if v = strings.TrimSpace(v); v != "" && !slices.Contains(*list, v) {
				*list = append(*list, v)
			}
		}
	}
	for i, v := range *list {
		y := f.next(33)
		f.gap = 5
		f.outline(f.x, y, f.w, 33, min(f.radius, 7), blend(f.panel, f.base, .5), f.border)
		text := v
		if name != nil {
			text = name(v)
		}
		f.mono(f.x+11, y, f.w-80, 33, f.fg, text)
		f.canvas.tool(f.id("sx"), f.x+f.w-32, y+4, 25, "x", "Remove it", false, func() { *list = slices.Delete(slices.Clone(*list), i, i+1) })
		if i > 0 {
			f.canvas.tool(f.id("su"), f.x+f.w-59, y+4, 25, "up", "Move it up", false, func() {
				l := slices.Clone(*list)
				l[i-1], l[i] = l[i], l[i-1]
				*list = l
			})
		}
	}
	enter := func() { add(strings.Split(e.text, ",")...); e.text = "" }
	y := f.next(31)
	w := f.w - 66
	x := f.x + f.w - 58
	if files != "" {
		w -= 90
		x -= 90
	}
	if len(more) > 0 {
		w -= 166
		x -= 166
	}
	b := f.bind(&e.text, false, opt{})
	f.field(b.ed, f.x, y, w, 31, opt{mono: true, hint: hint, submit: enter})
	f.sync(b, &e.text)
	f.press(btn{name: "Add", why: firstIf(strings.TrimSpace(e.text) == "", "Type it into the field first.", ""), fn: enter}, x, y, 58, 31)
	x += 66
	if files != "" {
		f.press(btn{name: "Browse…", fn: func() { f.picker(files, "~/.ssh", false, true, false, func(l []string) { add(l...) }) }}, x, y, 82, 31)
		x += 90
	}
	if len(more) > 0 {
		f.dropdown("more"+label, x, y, 158, "", append([]option{{name: "Saved session…"}}, more...), func(v string) { add(v) })
	}
	f.gap = 14
}

type sessionEditor struct {
	first, x                 model.Session
	login, enable, proxy     secretField
	code                     secretField
	preview                  *app.CodePreview
	previewOf, previewBad    string
	keys, certs, jumps, envs listEditor
	cert                     certPick
	ports                    *launcher
	args                     string
	catalog                  transport.AlgorithmCatalog
}

func inherited(list []option) []option {
	return append([]option{{name: "As in the settings"}}, list...)
}

// session opens the settings of a session. Making one never connects to it.
func (u *UI) session(s model.Session) {
	e := &sessionEditor{first: clone(s), x: clone(s), catalog: u.a.Algorithms(), ports: newLauncher()}
	e.args = strings.Join(s.Local.Args, "\n")
	if e.x.Protocol == "" {
		e.x.Protocol = "ssh"
		e.first.Protocol = "ssh"
	}
	if s.ID != "" {
		has := u.a.HasPassword(s)
		e.login.saved, e.enable.saved, e.proxy.saved, e.code.saved = has["login"], has["enable"], has["proxy"], has["code"]
	}
	d := u.show(first(s.Name, "New session"))
	if s.ID == "" {
		d.title = "New session"
	}
	d.width = 920
	names := []string{"Connection", "Sign-in", "Encryption", "Jump hosts, proxy", "Terminal", "Look and logs", "After sign-in"}
	for i, body := range []func(*form){e.main, e.signIn, e.crypto, e.net, e.terminal, e.look, e.steps} {
		d.pages = append(d.pages, &page{name: names[i], body: body})
	}
	e.pages(d)
	draw := d.pages[0].body
	d.pages[0].body = func(f *form) { draw(f); e.pages(d) }
	d.unsaved = e.changed
	d.leave = func() bool {
		if !e.changed() {
			return true
		}
		u.confirmDanger("Discard the changes?", "What you changed here"+firstIf(s.ID != "", " for "+s.Name, "")+" is not saved.", "Discard", func() { u.finish(d) })
		return false
	}
	d.ready = e.missing
	d.ok(firstIf(s.ID != "", "Save", "Create"), func() error {
		saved, err := u.a.SaveSession(e.ready(), e.passwords())
		if err != nil {
			return err
		}
		u.changed()
		if s.ID != "" {
			return nil
		}
		u.tree.reveal = saved.ID
		open := slices.ContainsFunc(u.all(), func(t *tab) bool {
			x := t.info.Session
			return x.ID == saved.ID || x.ID == "" && x.Host == saved.Host && x.Username == saved.Username && saved.Protocol != model.ProtoLocal && saved.Protocol != model.ProtoKube
		})
		switch {
		case open:
			u.toast(saved.Name + " is saved.")
		case u.hideSide:
			u.toast(saved.Name + " is created. Quick connect finds it.")
		default:
			u.toast(saved.Name + " is created. Double-click it to connect.")
		}
		return nil
	})
	once := func(private bool) func() {
		return func() {
			if why := e.missing(); why != "" {
				d.problem = why
				u.turnTo(d, "Connection")
				return
			}
			info, err := u.a.ConnectOnce(e.ready(), e.passwords(), private)
			if err != nil {
				d.problem = sentence(err.Error())
				return
			}
			u.finish(d)
			u.addAt(info, "")
		}
	}
	if s.ID != "" && s.Source == "" {
		d.left = append(d.left, btn{name: "Delete…", danger: true, fn: func() {
			u.confirmDanger("Delete "+s.Name+"?", "Its saved password is removed too.", "Delete", func() {
				u.finish(d)
				u.task(func() error { return u.a.DeleteSessions([]string{s.ID}) })
			})
		}})
	}
	d.foot = append(d.foot, btn{name: "Connect privately", needs: true, tip: "Saves no password, log, commands or recent connection, and is not brought back", fn: once(true)})
	if s.ID == "" {
		d.foot = append(d.foot, btn{name: "Connect without saving", needs: true, fn: once(false)})
	}
}

func (u *UI) all() []*tab {
	var out []*tab
	for _, t := range u.tabs {
		out = append(out, t)
	}
	return out
}

func (e *sessionEditor) isNet() bool {
	return e.x.Protocol != model.ProtoSerial && e.x.Protocol != model.ProtoLocal && e.x.Protocol != model.ProtoKube
}
func (e *sessionEditor) isSSH() bool {
	return model.UsesSSH(e.x.Protocol)
}
func (e *sessionEditor) files() bool { return model.FilesOnly(e.x.Protocol) }

// pages shows those that count for the protocol.
func (e *sessionEditor) pages(d *dialog) {
	d.pages[1].off = !e.isNet() || e.x.Protocol == model.ProtoRaw
	d.pages[2].off = !e.isSSH()
	d.pages[3].off = !e.isNet()
	d.pages[4].off = e.files()
	d.pages[6].off = e.files()
}

func (e *sessionEditor) changed() bool {
	return !reflect.DeepEqual(e.x, e.first) || e.args != strings.Join(e.first.Local.Args, "\n") || e.login.value() != nil || e.enable.value() != nil || e.proxy.value() != nil || e.code.value() != nil
}

func (e *sessionEditor) missing() string {
	switch {
	case e.isNet() && strings.TrimSpace(e.x.Host) == "":
		return "Enter the address first."
	case e.x.Protocol == model.ProtoSerial && e.x.Serial.Device == "":
		return "Choose the serial port first."
	}
	return ""
}

func (e *sessionEditor) passwords() app.Passwords {
	return app.Passwords{Login: e.login.value(), Enable: e.enable.value(), Proxy: e.proxy.value(), Code: e.code.value()}
}

// ready is the session as it is saved.
func (e *sessionEditor) ready() model.Session {
	s := clone(e.x)
	s.Host, s.Proxy.Host = strings.TrimSpace(s.Host), strings.TrimSpace(s.Proxy.Host)
	s.Name = first(strings.TrimSpace(s.Name), s.Host, s.Serial.Device, "Session")
	s.Folder = clip1(s.Folder)
	s.Local.Args = nil
	if e.args != "" {
		s.Local.Args = strings.Split(e.args, "\n")
	}
	return s
}

func (e *sessionEditor) main(f *form) {
	u, x := f.UI, &e.x
	if x.Source != "" {
		for _, c := range u.auto.Connections {
			if c.ID == x.Source {
				f.note(c.Name + " keeps this session up to date. What you change here stays.")
			}
		}
	}
	kind := fix(178, func(f *form) {
		f.choose("Protocol", x.Protocol, u.protocolsFor(x.Protocol), func(v string) { x.Protocol, x.Port = v, 0; x.NormalizeDeviceLabels() })
	})
	switch {
	case x.Protocol == model.ProtoSerial:
		e.serial(f, kind)
	case x.Protocol == model.ProtoLocal:
		f.row(kind, flex(1, 220, func(f *form) {
			f.path("Program, empty for the usual shell", &x.Local.Command, "Program", pathFile)
		}))
		f.path("Start in this folder", &x.Local.Dir, "Start in this folder", pathDir, opt{hint: "Your home folder"})
		f.area("Its arguments, one in each line", &e.args, 62)
	case x.Protocol == model.ProtoKube:
		e.workload(f)
	default:
		port := model.DefaultPort(x.Protocol)
		f.row(kind, flex(1, 210, func(f *form) {
			f.text("Address", &x.Host, opt{mono: true, hint: "Name or IP address", focus: e.first.ID == "" && x.Host == ""})
		}), fix(86, func(f *form) {
			f.port("Port", &x.Port, opt{hint: firstIf(port > 0, digits(port), "")})
		}))
	}
	f.row(flex(1, 200, func(f *form) {
		f.text("Name", &x.Name, opt{hint: first(x.Host, x.Serial.Device)})
	}), flex(1, 200, func(f *form) {
		y := f.named("Folder", 31)
		edge := f.border
		if f.hit(f.id("folder"), f.x, y, f.w, 31, "", func() { u.folderChoice(x.Folder, func(p string) { x.Folder = p }) }) {
			edge = f.accent
		}
		f.outline(f.x, y, f.w, 31, min(f.radius, 7), f.base, edge)
		col := f.fg
		if x.Folder == "" {
			col = f.sub
		}
		f.text1(f.x+10, y, f.w-34, 31, col, first(x.Folder, "No folder"))
		f.icon("chev", f.x+f.w-20, y+10, 11, f.sub)
	}), fix(140, func(f *form) { f.marker("Color", &x.Color) }))
	if x.HasDevice() {
		f.scale(&x.Criticality)
		f.toggle("Production: mark it, and ask before buttons and before pastes with a line break", &x.Production)
	}
	f.toggle("Connect again by itself when the connection breaks", &x.AutoReconnect)
	f.area("Notes", &x.Notes, 76)
	f.profileWarning("Session details and notes are")
}

func (e *sessionEditor) serial(f *form, kind cell) {
	s := &e.x.Serial
	l := e.ports
	l.port = first(s.Device, "-") // the choice is made here, not by the search
	f.serialPorts(l)
	var opts []option
	listed := false
	for _, p := range l.ports {
		var about []string
		for _, v := range []string{p.Name, p.Product, p.USB, p.SerialNumber} {
			if v != "" {
				about = append(about, v)
			}
		}
		listed = listed || p.Name == s.Device
		opts = append(opts, option{value: p.Name, name: strings.Join(about, ", ")})
	}
	if s.Device == "" {
		opts = append([]option{{name: firstIf(l.known && len(l.ports) == 0, "No port found", "Choose the port")}}, opts...)
	} else if !listed {
		opts = append(opts, option{value: s.Device, name: s.Device + firstIf(l.known, ", not plugged in", "")})
	}
	f.row(kind, flex(1, 200, func(f *form) {
		f.choose("Port", s.Device, opts, func(v string) { s.Device = v })
	}), fix(92, func(f *form) {
		f.press(btn{name: "Another…", fn: func() {
			f.UI.askText("Serial port", "Name of the port", s.Device, func(v string) { s.Device = strings.TrimSpace(v) })
		}}, f.x, f.next(53)+22, f.w, 31)
	}))
	f.fails(l.trouble)
	baud := firstInt(s.Baud == 0, 9600, s.Baud)
	bits := firstInt(s.DataBits == 0, 8, s.DataBits)
	hardware := strings.HasPrefix(s.Flow, "rtscts")
	f.row(flex(1, 100, func(f *form) {
		f.choose("Speed", digits(baud), speeds(baud), func(v string) { s.Baud, _ = strconv.Atoi(v) })
	}), flex(1, 76, func(f *form) {
		f.choose("Data bits", digits(bits), plain("5", "6", "7", "8"), func(v string) { s.DataBits, _ = strconv.Atoi(v) })
	}), flex(1, 86, func(f *form) {
		f.choose("Parity", first(s.Parity, "none"), options("none", "None", "even", "Even", "odd", "Odd", "mark", "Mark", "space", "Space"), func(v string) { s.Parity = v })
	}), flex(1, 76, func(f *form) {
		f.choose("Stop bits", first(s.StopBits, "1"), plain("1", "1.5", "2"), func(v string) { s.StopBits = v })
	}), flex(1.6, 130, func(f *form) {
		f.choose("Flow control", first(s.Flow, "none"), options("none", "None", "xonxoff", "XON/XOFF", "rtscts", "RTS/CTS", "rtscts+xonxoff", "RTS/CTS and XON/XOFF"), func(v string) {
			s.Flow = v
			if strings.HasPrefix(v, "rtscts") {
				s.NoRTS = false
			}
		})
	}))
	f.toggled("Raise DTR when the port is opened", !s.NoDTR, func(on bool) { s.NoDTR = !on })
	if hardware {
		f.note("The driver sets RTS with this flow control.")
	} else {
		f.toggled("Raise RTS when the port is opened", !s.NoRTS, func(on bool) { s.NoRTS = !on })
	}
}

func (e *sessionEditor) signIn(f *form) {
	u, x := f.UI, &e.x
	if len(u.state.Credentials) > 0 {
		opts := options("", "Its own user name and password")
		for _, c := range u.state.Credentials {
			opts = append(opts, option{value: c.ID, name: c.Name + ", " + c.Username})
		}
		f.pick("Login", &x.CredentialID, opts)
	}
	if x.CredentialID == "" {
		f.row(flex(1, 190, func(f *form) { f.text("User name", &x.Username, opt{mono: true, hint: "Asked for when empty"}) }),
			flex(1, 220, func(f *form) { e.login.draw(f, "Password", "Asked for when needed") }))
	}
	if !e.files() {
		f.row(fix(360, func(f *form) { e.enable.draw(f, "Enable password, for the steps after sign-in", "None") }))
	}
	if !e.isSSH() {
		return
	}
	s := &x.SSH
	f.head("Keys and certificates", "They are tried before the password. Files of keys on a security key work as well.")
	e.keys.draw(f, "Key files", "The usual ones in ~/.ssh, or a path", &s.IdentityFiles, nil, "Key files")
	e.certs.draw(f, "Certificates for them, X.509 or made by ssh-keygen -s", "NAME-cert.pub beside the key is found by itself", &s.Certificates, nil, "Certificates")
	e.cert.draw(f, &s.StoreKey)
	if s.StoreKey != "" || len(s.Certificates) > 0 || s.X509 != "" {
		f.row(fix(420, func(f *form) {
			f.pick("An X.509 certificate signs in", &s.X509, options("", "As a certificate, then as a plain key", "only", "Only as a certificate", "never", "Only as a plain key"))
		}))
	}
	if !u.security.Strict() {
		f.toggled("Use the key agent", !s.NoAgent, func(on bool) { s.NoAgent = !on })
	}
	f.toggled("Offer keys at all", !s.NoPublicKey, func(on bool) { s.NoPublicKey = !on })
	if u.security.Strict() {
		f.note("STIG hardening disables the SSH agent and automatic codes. Enter a code only when the server requests it.")
		return
	}
	f.head("Second factor", "For servers that ask for a code after the password or the key.")
	e.code.draw(f, "Secret of the authenticator app, or the otpauth:// address of its QR code", "Codes are asked for when none is saved")
	e.codeNow(f)
	if e.code.there() {
		f.toggle("Answer with the code by itself", &s.SendCodes)
		f.warns("With the password and this secret in one vault, whoever opens the vault has both factors. Where that matters, leave the secret in the app on your phone.")
	}
}

// codeNow shows the code that a new secret gives, to compare it with the app.
func (e *sessionEditor) codeNow(f *form) {
	now := time.Now()
	if e.code.text == "" {
		e.preview, e.previewOf, e.previewBad = nil, "", ""
		return
	}
	if e.previewOf != e.code.text || e.preview != nil && now.Unix() >= e.preview.Until {
		e.previewOf, e.preview, e.previewBad = e.code.text, nil, ""
		c, err := f.a.TryCode(e.code.text)
		if err != nil {
			e.previewBad = sentence(err.Error())
		} else {
			e.preview = &c
		}
	}
	f.warns(e.previewBad)
	if c := e.preview; c != nil {
		left := int(math.Ceil(time.Unix(c.Until, 0).Sub(now).Seconds()))
		f.plain("The code now is " + c.Code + ", for " + digits(left) + " s" + firstIf(c.Issuer+c.Name != "", ", "+strings.TrimSpace(c.Issuer+" "+c.Name), "") + ". It has to be the one your app shows.")
		f.wakeAt(now.Add(time.Second))
	}
}

var cipherChoices = [][3]string{
	{"", "As in the settings", "Uses the choice made for all sessions."},
	{"modern", "Modern", "Strong algorithms only. Never falls back to weak ones."},
	{"standard", "Standard", "Strong ones. Asks before it uses a weak one."},
	{"legacy", "Everything", "For old equipment: DES, group1, DSA, MD5, SSH-1."},
	{"custom", "My own choice", "Only what is ticked below, in this order."},
}

func (e *sessionEditor) crypto(f *form) {
	if f.security.Strict() {
		f.head("Modern SSH only", "STIG hardening ignores saved algorithm exceptions. Host key verification is required.")
		if !slices.Contains(app.MachineRestrictions(f.UI.a), "oldEncryption") {
			f.note("For older equipment, use Quick connect and select Request a one-time SSH maintenance exception.")
		}
		return
	}
	s := &e.x.SSH
	half := (f.w - 12) / 2
	if f.w < 480 {
		half = f.w
	}
	for i := 0; i < len(cipherChoices); i += 2 {
		var cells []cell
		for _, c := range cipherChoices[i:min(i+2, len(cipherChoices))] {
			cells = append(cells, fix(half, func(f *form) { f.card(c[1], c[2], s.Algorithms == c[0], func() { s.Algorithms = c[0] }) }))
		}
		f.row(cells...)
		f.gap = 8
	}
	f.gap = 14
	own := s.Algorithms == "custom"
	kinds := []struct {
		name string
		all  []transport.AlgorithmInfo
		list *[]string
	}{{"Key exchange", e.catalog.KeyExchanges, &s.Custom.KeyExchanges}, {"Ciphers", e.catalog.Ciphers, &s.Custom.Ciphers}, {"Integrity", e.catalog.MACs, &s.Custom.MACs}, {"Host keys", e.catalog.HostKeys, &s.Custom.HostKeys}}
	beside := 2
	if f.w < 620 {
		beside, half = 1, f.w
	}
	for i := 0; i < len(kinds); i += beside {
		var cells []cell
		for _, k := range kinds[i : i+beside] {
			cells = append(cells, fix(half, func(f *form) {
				use := *k.list
				if !own || len(use) == 0 {
					use = nil
					for _, a := range k.all {
						if s.Algorithms == "legacy" || !a.Weak {
							use = append(use, a.Name)
						}
					}
				}
				f.algorithms(k.name, k.all, use, own, func(l []string) {
					*k.list = l
					s.Algorithms = "custom"
				})
			}))
		}
		f.row(cells...)
	}
	if len(s.Allow) > 0 {
		f.box(func(f *form) {
			f.row(flex(1, 200, func(f *form) { f.plain("You allowed " + strings.Join(s.Allow, ", ") + " for this server.") }),
				fix(110, func(f *form) { f.button(btn{name: "Take that back", fn: func() { s.Allow = nil }}) }))
		})
	}
	f.toggle("Forward the key agent", &s.ForwardAgent)
	if s.ForwardAgent {
		f.warns("An administrator of the server can sign in elsewhere with your keys while you are connected. A jump host does the same job without that risk.")
	}
	f.toggle("Forward X11", &s.ForwardX11)
	if s.ForwardX11 {
		f.row(fix(300, func(f *form) {
			f.text("X11 display, empty for the usual one", &s.X11Display, opt{mono: true, hint: "localhost:0"})
		}))
	}
}

// algorithms lists those of a kind. The ones in use come first, in the order
// in which they are preferred.
func (f *form) algorithms(name string, all []transport.AlgorithmInfo, use []string, own bool, change func([]string)) {
	info := map[string]transport.AlgorithmInfo{}
	list := slices.Clone(use)
	for _, a := range all {
		info[a.Name] = a
		if !slices.Contains(use, a.Name) {
			list = append(list, a.Name)
		}
	}
	y := f.next(22)
	f.canvas.label(f.x, y, f.w, 22, 14, f.fg, name, font.Medium)
	f.gap = 5
	h := min(len(list), 9)*28 + 8
	y = f.next(h)
	f.outline(f.x, y, f.w, h, min(f.radius, 7), f.base, f.border)
	id := f.id("al:" + name)
	f.canvas.list(f.k.scroll("al:"+name), f.x+1, y+4, f.w-2, h-8, len(list), func(c canvas, i int) int {
		n := list[i]
		at := slices.Index(use, n)
		var fn func()
		if at < 0 {
			fn = func() { change(append(slices.Clone(use), n)) }
		} else if len(use) > 1 {
			fn = func() { change(slices.Delete(slices.Clone(use), at, at+1)) }
		}
		tip := firstIf(info[n].Weak, "Obsolete, for old devices only", firstIf(info[n].PQ, "Includes a post-quantum algorithm", ""))
		note := firstIf(info[n].Weak, "weak", firstIf(info[n].PQ, "post-quantum", ""))
		nw, _ := c.measure(note, 12, false, 0)
		if tw, _ := c.measure(n, 12, true, 0); tw > f.w-77-nw {
			tip = strings.TrimSpace(n + "\n" + tip)
		}
		if c.touch(id+n, 0, 0, f.w-34, 28, tip, touch{click: fn}) && fn != nil {
			c.box(4, 0, f.w-10, 28, 5, blend(c.base, c.fg, .06))
		}
		c.check("", 11, 6, at >= 0, nil)
		col := firstInk(info[n].Weak, c.warn, c.up)
		fg := c.fg
		if at < 0 {
			fg = c.sub
		}
		c.mono(35, 0, f.w-35-nw-42, 28, fg, n)
		c.small(f.w-nw-36, 0, nw+4, 28, col, note)
		if own && at > 0 {
			c.tool(id+"up"+n, f.w-30, 3, 22, "up", "Prefer it", false, func() {
				l := slices.Clone(use)
				l[at-1], l[at] = l[at], l[at-1]
				change(l)
			})
		}
		return 28
	})
}

var proxyKinds = options("", "None", "socks5", "SOCKS 5", "socks4", "SOCKS 4", "http", "HTTP", "https", "HTTPS")

func proxyPort(kind string) string {
	switch kind {
	case "http":
		return "8080"
	case "https":
		return "443"
	}
	return "1080"
}

func (e *sessionEditor) net(f *form) {
	u, x := f.UI, &e.x
	if u.security.Strict() {
		f.head("Direct connections only", "STIG hardening blocks proxies and jump hosts. Only protocol keepalives are sent.")
		if x.Proxy.Kind != "" || len(x.SSH.Jump) > 0 {
			f.button(btn{name: "Remove proxy and jump hosts", fn: func() { x.Proxy, x.SSH.Jump = model.ProxyOptions{}, nil }})
		}
		return
	}
	if e.isSSH() {
		f.head("Jump hosts", "The connection goes through them, the outermost first. None of them can read it.")
		var more []option
		for _, s := range u.state.Sessions {
			if s.Protocol == model.ProtoSSH && s.ID != x.ID {
				more = append(more, option{value: s.ID, name: s.Name})
			}
		}
		e.jumps.draw(f, "Saved sessions or addresses", "user@bastion.example.com", &x.SSH.Jump, func(j string) string {
			for _, s := range u.state.Sessions {
				if s.ID == j {
					return s.Name
				}
			}
			return j
		}, "", more...)
	}
	f.head("Proxy", "")
	p := &x.Proxy
	cells := []cell{fix(120, func(f *form) {
		f.choose("Kind", p.Kind, proxyKinds, func(v string) {
			if v == "" {
				*p = model.ProxyOptions{}
			}
			p.Kind = v
		})
	})}
	if p.Kind != "" {
		cells = append(cells, flex(1, 170, func(f *form) { f.text("Address", &p.Host, opt{mono: true}) }),
			fix(76, func(f *form) { f.port("Port", &p.Port, opt{hint: proxyPort(p.Kind)}) }),
			flex(1, 110, func(f *form) { f.text("User", &p.Username, opt{mono: true}) }))
	}
	f.row(cells...)
	if p.Username != "" && p.Kind != "socks4" && p.Kind != "" {
		f.row(fix(330, func(f *form) { e.proxy.draw(f, "Password of the proxy", "Asked for when needed") }))
		if p.Kind != "https" {
			f.warns("This kind of proxy gets its password without encryption. HTTPS encrypts it, if the proxy offers that.")
		}
	}
	f.head("Keep the connection open", "Some firewalls and devices drop connections that are idle.")
	keep := []cell{flex(1, 200, func(f *form) {
		now := firstIf(x.KeepAlive.Seconds == 0, "", digits(x.KeepAlive.Seconds))
		f.choose("When it is idle", now, withNow(now, inherited(options("30", "Send something every 30 s", "60", "Every minute", "300", "Every 5 minutes", "-1", "Do nothing"))), func(v string) { x.KeepAlive.Seconds, _ = strconv.Atoi(v) })
	})}
	if !e.files() {
		keep = append(keep, flex(1, 240, func(f *form) {
			f.text("Send this, empty for a packet nobody sees", &x.KeepAlive.Send, opt{mono: true})
		}))
	}
	f.row(keep...)
	if x.Protocol == model.ProtoTelnet {
		f.toggle("Wait until the server begins to negotiate", &x.Telnet.Passive)
	}
	if (x.Protocol == model.ProtoTelnetS || x.Protocol == model.ProtoFTPS) && !u.isOff("oldEncryption") {
		f.toggle("Allow obsolete TLS versions and ciphers for old equipment", &x.Telnet.LegacyTLS)
		f.toggle("Accept any certificate", &x.Telnet.NoTLSAuth)
		if x.Telnet.NoTLSAuth {
			f.warns("Then nobody checks that this is the right server.")
		}
	}
}

var pauseList = func(list ...int) []option {
	var out []option
	for _, n := range list {
		out = append(out, option{value: digits(n), name: firstIf(n == 0, "None", digits(n)+" ms")})
	}
	return out
}

func (e *sessionEditor) terminal(f *form) {
	u, t := f.UI, &e.x.Terminal
	f.row(flex(1, 150, func(f *form) {
		f.pick("Terminal type", &t.Type, inherited(plain("xterm-256color", "xterm", "vt220", "vt100", "linux", "ansi")))
	}), flex(1, 150, func(f *form) {
		f.pick("Character set", &t.Encoding, inherited(charsets))
	}), flex(1, 130, func(f *form) {
		f.choose("Lines kept", firstIf(t.Scrollback == 0, "", digits(t.Scrollback)), inherited(numbers(float64(t.Scrollback), 2000, 10000, 20000, 50000, 200000)), func(v string) { t.Scrollback, _ = strconv.Atoi(v) })
	}))
	f.head("Keys", "Old devices sometimes need other ones.")
	f.row(flex(1, 140, func(f *form) {
		f.pick("Backspace sends", &t.Backspace, inherited(options("del", "Delete, 127", "bs", "Ctrl+H, 8")))
	}), flex(1, 110, func(f *form) {
		f.pick("Enter sends", &t.EnterSends, options("", "What fits", "cr", "CR", "lf", "LF", "crlf", "CR LF"))
	}), flex(1, 170, func(f *form) {
		if f.security.Strict() {
			f.note("STIG hardening disables local echo to avoid displaying passwords.")
		} else {
			f.pick("Show what is typed", &t.LocalEcho, options("", "When the server does not", "on", "Always", "off", "Never"))
		}
	}), flex(1, 140, func(f *form) {
		f.pick("LF also returns", &t.ImplicitCR, inherited(onOff))
	}))
	f.head("Pasting and macros", "Consoles lose characters when a text comes too fast.")
	pace := first(t.Pace, firstIf(t.LineDelayMs != 0 || t.CharDelayMs != 0 || t.PromptPattern != "", "fixed", ""))
	f.row(fix(330, func(f *form) {
		f.choose("Texts of several lines", pace, options("", "As in the settings", "strict", "Strict", "echo", "Best effort", "fixed", "With pauses", "fast", "All at once"), func(v string) {
			if t.Pace = v; v != "fixed" {
				t.LineDelayMs, t.CharDelayMs, t.PromptPattern = 0, 0, ""
			}
		})
	}))
	if pace == "fixed" {
		f.row(flex(1, 130, func(f *form) {
			f.choose("Pause after a line", digits(t.LineDelayMs), pauseList(0, 20, 50, 100, 250, 500, 1000), func(v string) { t.LineDelayMs, _ = strconv.Atoi(v) })
		}), flex(1, 140, func(f *form) {
			f.choose("Pause after a character", digits(t.CharDelayMs), pauseList(0, 1, 2, 5, 10, 25, 50), func(v string) { t.CharDelayMs, _ = strconv.Atoi(v) })
		}), flex(2, 260, func(f *form) {
			f.text("Wait for this before the next line, a pattern", &t.PromptPattern, opt{mono: true, hint: "[>#] ?$"})
		}))
	}
	if u.isOff("commandHistory") {
		f.head("Command history", "The administrator of this computer has turned this off.")
		return
	}
	f.head("Command history", "What you type into network devices. Linux and Windows keep their own.")
	f.row(fix(330, func(f *form) { f.pick("Keep the commands", &t.Commands, inherited(u.keepCommands())) }))
}

func (e *sessionEditor) look(f *form) {
	u, x := f.UI, &e.x
	if !e.files() {
		f.row(flex(1, 230, func(f *form) {
			now := x.Highlight.Mode
			if now == "sets" && len(x.Highlight.Sets) > 0 {
				now = "set:" + x.Highlight.Sets[0].ID
			} else if now != "off" {
				now = ""
			}
			opts := options("", "Recognize the device", "off", "Off")
			for _, g := range setGroups(u.rules.Sets) {
				opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
				for _, s := range g.sets {
					opts = append(opts, option{value: "set:" + s.ID, name: s.Name})
				}
			}
			f.choose("Highlighting", now, opts, func(v string) {
				x.Highlight = model.HighlightOptions{}
				if id, ok := strings.CutPrefix(v, "set:"); ok {
					x.Highlight = model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: id}}}
				} else if v == "off" {
					x.Highlight.Mode = "off"
				}
			})
		}), flex(1, 200, func(f *form) {
			opts := options("", "Fits the device")
			for _, g := range barGroups(u.state.Bars) {
				opts = append(opts, option{name: g.name, more: entry{kind: 'h'}})
				for _, b := range g.bars {
					opts = append(opts, option{value: b.ID, name: b.Name})
				}
			}
			f.pick("Button bar", &x.ButtonBar, opts)
		}))
		g := u.state.Settings.Terminal
		f.row(flex(1, 230, func(f *form) {
			f.font("Font", x.Terminal.FontFamily, first(g.FontFamily, terminalFonts[0]), func(n string) { x.Terminal.FontFamily = n })
		}), flex(1, 200, func(f *form) {
			size := x.Terminal.FontSize
			opts := append([]option{{name: "As in the settings, " + number1(firstFloat(g.FontSize == 0, 13, g.FontSize))}}, numbers(size, 8, 9, 10, 11, 12, 13, 14, 15, 16, 18, 20, 24, 28)...)
			f.choose("Size", firstIf(size == 0, "", number1(size)), opts, func(v string) { x.Terminal.FontSize, _ = strconv.ParseFloat(v, 64) })
		}))
	}
	f.head("Log", "")
	f.profileWarning("Session logs and recordings are")
	l := &x.Logging
	f.row(flex(1, 130, func(f *form) {
		f.pick("Log to a file", &l.Auto, inherited(options("on", "Always", "off", "Never by itself")))
	}), flex(1, 190, func(f *form) { f.pick("Content", &l.Format, inherited(logFormats)) }),
		flex(1, 140, func(f *form) { f.pick("Time before every line", &l.Timestamps, inherited(onOff)) }))
	f.text("File, empty for the one in the settings", &l.Path, opt{mono: true, hint: u.state.Settings.Logging.Path})
}

var pagingSteps = [][2]string{{"Cisco IOS", "terminal length 0"}, {"Junos", "set cli screen-length 0"}, {"Huawei VRP", "screen-length 0 temporary"}}

const reattach = "tmux new -A -s main"

func (e *sessionEditor) steps(f *form) {
	f.profileWarning("Login steps are")
	x := &e.x
	if x.Protocol == model.ProtoLocal {
		f.head("Steps", "This shell asks before sending each step. Declining stops the remaining steps.")
	} else {
		f.head("Steps", "Each step waits for output and sends a macro. {{username}}, {{password}} and {{enable}} are those of this session. A password is sent only when the device asks for one.")
	}
	for i := range x.LoginSteps {
		s := &x.LoginSteps[i]
		f.row(flex(1, 170, func(f *form) { f.stepField("Wait for, a pattern", i, &s.Expect) }),
			flex(1, 170, func(f *form) { f.stepField("Then send", i, &s.Send) }),
			fix(82, func(f *form) {
				f.press(btn{name: "Remove", fn: func() { x.LoginSteps = slices.Delete(slices.Clone(x.LoginSteps), i, i+1) }}, f.x, f.next(53)+22, f.w, 31)
			}))
		f.gap = 8
	}
	f.gap = 14
	add := func(command string) func() {
		return func() {
			x.LoginSteps = append(slices.Clone(x.LoginSteps), model.LoginStep{Expect: firstIf(command == "", `[>#$] ?$`, `[>#] ?$`), Send: command + `\r`})
		}
	}
	list := []btn{{name: "Step", icon: "plus", fn: add("")}}
	if x.Protocol != model.ProtoLocal {
		for _, p := range pagingSteps {
			list = append(list, btn{name: "No paging on " + p[0], tip: p[1], fn: add(p[1])})
		}
	}
	f.buttons(list...)
	if !e.isSSH() {
		return
	}
	s := &x.SSH
	f.head("On the server", "")
	f.text("Run this in place of the shell", &s.Command, opt{mono: true, hint: reattach})
	if s.Command == "" || s.Command == reattach {
		f.toggled("Create or reattach to the tmux session “main” on this server", s.Command != "", func(on bool) {
			s.Command = firstIf(on, reattach, "")
			if on {
				s.NoPTY = false
			}
		})
	}
	e.envs.draw(f, "Environment variables, if the server accepts them", "NAME=value", &s.Env, nil, "")
}

// stepField is a field for an entry of a list that can grow and shrink.
func (f *form) stepField(label string, i int, p *string) {
	y := f.named(firstIf(i == 0, label, ""), 31)
	f.inline(label+digits(i), f.x, y, f.w, 31, *p, opt{mono: true}, func(v string) { *p = v })
}
