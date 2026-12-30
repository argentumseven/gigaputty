package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/diff"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Windows for one open session: how it is connected, its log, its
// configuration, and other ways to copy a file.

// guard remembers a connection. It is false once another one has begun or the
// tab is gone, so that a window which is still open does nothing to that one.
func (u *UI) guard(t *tab) func() bool {
	gen := t.info.Generation
	return func() bool { return u.tabs[t.info.ID] == t && t.info.Generation == gen && t.info.State == "open" }
}

var errOtherConnection = errors.New("this connection has ended. Close this window and start again")

func (u *UI) details(t *tab) {
	d := u.show("Connection details")
	d.width = 620
	d.accept = "Done"
	var all strings.Builder
	d.body = func(f *form) {
		i := t.info
		x := i.Info
		all.Reset()
		part := func(name string) {
			f.head(name, "")
			f.gap = 7
		}
		row := func(name, value string) {
			if value == "" {
				return
			}
			fmt.Fprintf(&all, "%s: %s\n", name, value)
			f.detailRow(name, value)
		}
		state := map[string]string{"new": "Not connected yet", "connecting": "Connecting", "open": "Connected", "closed": "Disconnected"}[i.State]
		if i.State == "open" && i.Since > 0 {
			state += " since " + when(time.UnixMilli(i.Since))
		}
		part("Session")
		row("Name", t.title())
		row("State", state)
		if set := u.set1(i.Detected); set != nil {
			row("Recognized as", set.Name)
		}
		row("Marked", firstIf(i.Session.Production, "Production", ""))
		row("Safety check", i.ProductionCheck)
		row("Privacy", firstIf(i.Private, "Private: nothing about it is kept", firstIf(i.Temporary, "Not saved", "")))
		f.gap = 12
		part("Connection")
		row("Protocol", protocolName(first(x.Protocol, i.Session.Protocol)))
		row("Address", i.Endpoint)
		if x.Remote != i.Endpoint {
			row("Answered from", x.Remote)
		}
		if x.Peer != "" && x.Peer != x.Remote {
			row("Next hop", x.Peer+", which can be a proxy or a jump host")
		}
		row("From", x.Local)
		row("Software", x.ServerVersion)
		if x.Encrypted || x.KeyExchange != "" || x.CipherOut != "" || x.CipherIn != "" {
			f.gap = 12
			part(securityTitle(x))
			securityRows(x, row)
		}
		if i.State == "open" && !x.Encrypted && x.Protocol != "" && i.Session.Protocol != "serial" && i.Session.Protocol != "local" {
			f.gap = 12
			f.warns("This connection is not encrypted.")
		}
		if len(x.Weak) > 0 {
			f.gap = 12
			f.warns("Obsolete: " + strings.Join(x.Weak, ", ") + ".")
		}
		f.gap = 12
		part("Kept")
		row("Log", first(i.Logging, "Off"))
		_, cast := u.cast[i.ID]
		row("Typing goes to", firstIf(cast, "All sessions that are typed into together", "This session"))
		f.gap = 12
		if i.Deleted {
			f.warns("The saved session was deleted.")
		}
		if p := i.Pending; p != nil {
			f.warns("The saved session was changed: " + p.Name + ", " + strings.ToUpper(p.Protocol) + " to " + first(p.Host, p.Serial.Device, "this computer") + firstIf(p.Port > 0, ":"+digits(p.Port), "") + ". That counts from the next connection.")
		}
	}
	d.left = []btn{{name: "Copy", icon: "copy", fn: func() { u.copy(all.String()) }}}
}

// ---- log

func (u *UI) logTo(t *tab) {
	id := t.info.ID
	fetch(u, func() (app.LogStart, error) { return u.a.LogPlan(id) }, func(p app.LogStart) {
		d := u.show("Log " + t.title() + " to a file")
		d.width = 600
		d.body = func(f *form) {
			f.path("File", &p.Path, "Log to a file", pathSave, opt{focus: true})
			if p.Format != "cast" {
				f.seg("When the file exists", &p.Exists, options("add", "Add to it", "replace", "Replace it"))
			}
			f.pick("Content", &p.Format, logFormats)
			if p.Format != "cast" {
				f.toggled("Time before every line", p.Timestamps == "on", func(on bool) { p.Timestamps = firstIf(on, "on", "off") })
			}
			f.profileWarning("Logs and recordings are")
			if u.profileKey != nil {
				f.note("Log contents are encrypted. To use another viewer, export a readable copy in Settings → Logs.")
			}
			f.note("It holds what comes from now on, passwords that a device shows included." + firstIf(p.Format == "cast", " A file that exists is replaced.", "") + " What the log button uses without a question is in Settings, Logs.")
		}
		d.ready = func() string { return firstIf(strings.TrimSpace(p.Path) == "", "Choose a file first", "") }
		d.ok("Start logging", func() error {
			d.stay = true
			start := p
			if start.Format == "cast" {
				start.Exists = "replace"
			}
			var file string
			u.work(d, func() (err error) { file, err = u.a.StartLog(id, start); return err }, func() {
				u.finish(d)
				u.toast("The output of " + t.title() + " goes to " + file)
			})
			return nil
		})
	})
}

// ---- configuration

// capture saves the configuration of a device, over the session that is open.
func (u *UI) capture(t *tab) {
	id := t.info.ID
	fetch(u, func() (app.ConfigPlan, error) { return u.a.PlanConfig(id) }, func(p app.ConfigPlan) {
		d := u.show("Save the configuration of " + t.title())
		d.width = 640
		valid := u.guard(t)
		read := func() *job {
			for _, j := range u.running() {
				if j.Tab == id && j.Kind == "config" {
					return &j
				}
			}
			return nil
		}
		d.body = func(f *form) {
			if d.busy {
				n := 0
				if j := read(); j != nil {
					n = int(j.Done)
				}
				f.plain("Reading, " + many(n, "line", "lines") + " so far.")
				f.note("Do not type into the session until it is done.")
				return
			}
			f.area("Command that shows it, or several, one in each line", &p.Commands, 22+19*min(5, 1+strings.Count(p.Commands, "\n")))
			f.path("File", &p.Path, "Save the configuration", pathSave)
			f.seg("When the file exists", &p.Exists, options("both", "Keep both", "replace", "Replace it", "add", "Add to it"))
			f.note("This sends the commands through the open session. Configurations can include passwords and private keys.")
			f.profileWarning("Configuration captures are")
			if u.profileKey != nil {
				f.note("GigaPuTTY encrypts this file. Open it in Compare with this profile unlocked.")
			}
		}
		d.ready = func() string {
			switch {
			case strings.TrimSpace(p.Commands) == "":
				return "Say which command shows the configuration"
			case strings.TrimSpace(p.Path) == "":
				return "Choose a file first"
			}
			return ""
		}
		d.halt = func() {
			if j := read(); j != nil {
				u.a.StopJob(j.ID)
			}
		}
		d.ok("Save", func() error {
			if !valid() {
				return errOtherConnection
			}
			d.stay = true
			var done *app.ConfigSaved
			u.work(d, func() (err error) { done, err = u.a.SaveConfig(id, p); return err }, func() {
				u.finish(d)
				u.captured(t, done)
			})
			return nil
		})
	})
}

func (u *UI) captured(t *tab, s *app.ConfigSaved) {
	differ, last := -1, ""
	if s.BeforeAt != nil {
		last = when(*s.BeforeAt)
		key, err := diff.Key(false, s.Ignore)
		if err != nil {
			key = nil
		}
		differ = 0
		for _, p := range diff.Compare(diff.Lines(s.Before), diff.Lines(s.Text), key) {
			if !p.Same {
				differ++
			}
		}
	}
	d := u.show("The configuration of " + t.title() + " is saved")
	d.width = 640
	d.body = func(f *form) {
		switch {
		case differ < 0:
			f.strongLine("The first copy of this device")
			f.note("The next one is compared with it.")
		default:
			f.strongLine(firstIf(differ == 0, "Nothing has changed", capital(many(differ, "line has changed", "lines have changed"))))
			f.note("Compared with the last copy, " + last + ". Lines that devices write anew by themselves, such as the time of the last change, do not count.")
		}
		if s.Lines <= 6 {
			f.warns("The device answered only this:")
			f.code(s.Text)
		}
		f.plain(capital(many(s.Lines, "line is", "lines are")) + " in")
		f.gap = 5
		f.code(s.Path)
	}
	d.left = []btn{{name: "Copy the path", icon: "copy", fn: func() { u.copy(s.Path) }}}
	if differ > 0 {
		d.foot = []btn{{name: "Show what changed", fn: func() {
			u.finish(d)
			u.compare(&sample{t.title() + ", " + last, s.Before}, &sample{t.title() + ", now", s.Text}, s.Ignore)
		}}}
	}
	d.accept = "Done"
}

func (f *form) strongLine(s string) {
	y := f.next(20)
	f.strong(f.x, y, f.w, 20, f.fg, s)
}

// ---- other ways to copy

// wayOf is one of the ways to copy a file without the lists of files.
type wayOf struct{ id, name, about string }

func (u *UI) waysOf(t *tab) (out []wayOf) {
	if u.security.Strict() && len(t.info.Info.Weak) > 0 {
		return nil
	}
	limited := t.files != nil && errors.Is(t.files.there.trouble, app.ErrFileChannelLimit)
	if t.info.Session.Protocol == model.ProtoSCP {
		out = append(out, wayOf{"scp", "SCP", "Copy one file by its full path on the device."})
	} else if t.info.Session.Protocol == model.ProtoSSH && !limited {
		out = append(out, wayOf{"scp", "SCP", "Use this SSH session to copy a file by path. The device must support SCP."})
	}
	if u.security.Strict() {
		return out
	}
	if !u.isOff("insecureProtocols") {
		out = append(out, wayOf{"tftp", "TFTP", "Enter the remote TFTP server address. TFTP has no authentication or encryption."})
	}
	if !model.FilesOnly(t.info.Session.Protocol) {
		out = append(out,
			wayOf{"zmodem", "ZMODEM", "Transfer through the terminal or console cable. Both ends must support ZMODEM."},
			wayOf{"ymodem", "YMODEM", "Transfer through the terminal with a YMODEM-compatible device or boot loader."},
			wayOf{"xmodem", "XMODEM", "Transfer a single file through the terminal, often used for boot loader recovery."})
	}
	return out
}

func (u *UI) transfer(t *tab) {
	u.transferFile(t, "", "send", "", "")
}

func (u *UI) transferFile(t *tab, method, send, from, dir string) {
	ways := u.waysOf(t)
	if method != "" {
		ways = slices.DeleteFunc(ways, func(w wayOf) bool { return w.id != method })
	}
	if len(ways) == 0 {
		u.toast("There is no other way with this connection")
		return
	}
	id, valid := t.info.ID, u.guard(t)
	way := ways[0].id
	dir = first(dir, first(u.lastDir, app.Downloads()))
	to, host, remote, blocks := "", t.info.Session.Host, "", "xmodem"
	title := "Transfer files over the terminal"
	if method != "" {
		title = ways[0].name + " · " + t.title()
	}
	d := u.show(title)
	d.width = 600
	through := func() bool { return strings.HasSuffix(way, "modem") }
	d.body = func(f *form) {
		f.seg("", &send, options("send", "To the device", "fetch", "From the device"))
		var opts []option
		about := ""
		for _, w := range ways {
			opts = append(opts, option{value: w.id, name: w.name})
			if w.id == way {
				about = w.about
			}
		}
		if method == "" {
			f.pick("Way", &way, opts)
		}
		f.gap = 7
		f.note(about)
		f.gap = 14
		if way == "tftp" {
			f.text("Address of the TFTP server", &host, opt{mono: true, width: 300, hint: "host or host:69"})
		}
		switch {
		case send == "send":
			f.path("File on this computer", &from, "File to send", pathFile, opt{focus: true})
			if !through() {
				f.text("Name on the device", &remote, opt{mono: true, hint: first(base(from), firstIf(way == "scp", "flash:image.bin", "startup-config"))})
			} else if way == "xmodem" {
				f.seg("Blocks", &blocks, options("xmodem", "128 bytes", "xmodem-1k", "1024 bytes"))
			}
		case way == "xmodem":
			f.path("Save as", &to, "Save the received file as", pathSave)
		case through():
			f.path("Folder on this computer", &dir, "Save files in", pathDir)
		default:
			f.text("File on the device", &remote, opt{mono: true, focus: true, hint: firstIf(way == "scp", "flash:image.bin", "startup-config"), done: func(v string) {
				if to == "" && v != "" {
					to = filepath.Join(dir, base(v))
				}
			}})
			f.path("Save as", &to, "Save as", pathSave)
		}
		if through() {
			f.note(firstIf(send == "send", "Start the receiver on the device first, such as rz or a copy command that waits for "+strings.ToUpper(way)+".", "Start the sender on the device first, such as sz with the name of the file.") + " Do not type into the session until it is done.")
		}
	}
	d.ready = func() string {
		switch {
		case way == "tftp" && strings.TrimSpace(host) == "":
			return "Enter the address of the server"
		case send == "send" && strings.TrimSpace(from) == "":
			return "Choose the file to send"
		case send == "send":
		case !through() && strings.TrimSpace(remote) == "":
			return "Enter the file on the device"
		case through() && way != "xmodem" && strings.TrimSpace(dir) == "":
			return "Choose a folder"
		case (!through() || way == "xmodem") && strings.TrimSpace(to) == "":
			return "Say where to save it"
		}
		return ""
	}
	d.ok("Copy", func() error {
		if way != "tftp" && !valid() {
			return errOtherConnection
		}
		name := first(strings.TrimSpace(remote), base(from))
		d.stay = true
		u.work(d, func() error {
			switch {
			case way == "scp" && send == "send":
				return u.a.ScpUpload(id, from, name)
			case way == "scp":
				return u.a.ScpDownload(id, name, to)
			case way == "tftp" && send == "send":
				return u.a.TFTPPut(strings.TrimSpace(host), from, name)
			case way == "tftp":
				return u.a.TFTPGet(strings.TrimSpace(host), name, to)
			case send == "send":
				return u.a.SendFiles(id, firstIf(way == "xmodem", blocks, way), []string{from})
			case way == "xmodem":
				return u.a.ReceiveFiles(id, way, to)
			}
			return u.a.ReceiveFiles(id, way, dir)
		}, func() { u.finish(d) })
		return nil
	})
}

// base is the name of a file in the ways that computers and devices write
// paths.
func base(p string) string {
	p = strings.TrimSpace(p)
	if i := strings.LastIndexAny(p, `/\:`); i >= 0 {
		p = p[i+1:]
	}
	return p
}
