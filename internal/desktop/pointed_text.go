package desktop

import (
	"errors"
	"fmt"
	"image"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/maker"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
)

// shellPlace is where a shell was when it got a command. What is not known is empty.
type shellPlace struct{ user, host, dir string }

// titled is how the shells of most systems name their window.
var titled = regexp.MustCompile(`^([\w.\-]+)@([\w.\-]+): ?(~|~/.*|/.*)$`)

// placeNow reads the prompt, and what the shell has told besides it since the
// last command. A prompt often has only the last part of the folder.
func (t *tab) placeNow(line string) (p shellPlace) {
	w, _, ok := history.Given(line)
	if ok && w.System != "shell" {
		return shellPlace{host: w.Host}
	}
	p.user, p.host = w.User, w.Host
	short := ok && w.Sign == ">" // fish leaves out most of the letters
	if !short && (strings.HasPrefix(w.Dir, "/") || w.Dir == "~" || strings.HasPrefix(w.Dir, "~/")) {
		p.dir = w.Dir
	}
	same := func(host string) bool { return p.host == "" || sameHost(p.host, host) }
	if at, err := url.Parse(t.told); err == nil && strings.HasPrefix(at.Path, "/") && (at.Host == "" || at.Host == "localhost" || same(at.Host)) {
		p.dir = path.Clean(at.Path)
		if p.host == "" && at.Host != "localhost" {
			p.host = at.Host
		}
		return p
	}
	if m := titled.FindStringSubmatch(t.named); m != nil && same(m[2]) && (w.Dir == "" || short || path.Base(m[3]) == path.Base(w.Dir)) {
		p = shellPlace{first(p.user, m[1]), first(p.host, m[2]), m[3]}
	}
	return p
}

// sameHost compares names of which one can be the first part only.
func sameHost(a, b string) bool {
	a, _, _ = strings.Cut(strings.ToLower(a), ".")
	b, _, _ = strings.Cut(strings.ToLower(b), ".")
	return a == b
}

// givenAt is the command that printed a row: its line, and its mark if it has
// one. On the other screen only watch tells what it runs.
func (t *tab) givenAt(row int) (line string, at int, mark *commandMark) {
	if t.vt.IsAltScreen() {
		line, _, _, _ := t.joined(0, t.wraps)
		if _, command, ok := strings.Cut(line, ": "); ok && strings.HasPrefix(line, "Every ") {
			return command, 0, nil
		}
		if !t.inTmux() {
			return "", 0, nil
		}
		for y := row - 1; y >= 0; y-- {
			line, from, _, _ := t.joined(y, t.wraps)
			if history.HasPrompt(line) {
				return strings.TrimRight(line, " "), from, nil
			}
		}
		return "", 0, nil
	}
	n := t.lineOf(row)
	for i := range t.marks {
		if m := &t.marks[i]; m.line <= n && (mark == nil || m.line > mark.line) {
			mark = m
		}
	}
	if mark == nil || t.rowOf(mark.line) < -t.vt.ScrollbackLen() {
		return "", 0, nil
	}
	// What a script has sent leaves no mark, only a prompt that is nearer.
	for y, end := row, max(t.rowOf(mark.line), row-kubeRows); y > end; {
		line, from, _, _ := t.joined(y, t.wraps)
		if from < row && from > end && history.HasPrompt(line) {
			return strings.TrimRight(line, " "), from, nil
		}
		y = from - 1
	}
	line, _, _, _ = t.joined(t.rowOf(mark.line), t.wraps)
	return strings.TrimRight(line, " "), t.rowOf(mark.line), mark
}

// tmux shows its windows in the last row.
var tmuxBar = regexp.MustCompile(`^\[[\w\-.]+\] ?\d+:\S`)

func (t *tab) inTmux() bool {
	return t.vt.IsAltScreen() && tmuxBar.MatchString(t.rowsText(t.rows-1, t.rows))
}

// looksAt finds out which command printed the line, and where it was given.
func (x *spot) looksAt() {
	t := x.t
	line, row, mark := t.givenAt(x.at.Y)
	x.from = row
	cursor, _, _, _ := t.joined(t.vt.CursorPosition().Y, t.wraps)
	cursor = strings.TrimRight(cursor, " ")
	now, waits := history.At(cursor)
	x.as = t.as
	switch {
	case mark != nil:
		x.where, x.as = mark.at, mark.as
	case line != "" && history.HasPrompt(line):
		x.where = t.placeNow(line)
	case len(t.marks) > 0:
		x.where = t.marks[len(t.marks)-1].at
	default:
		x.where = t.home
	}
	s := &t.info.Session
	x.shell = waits && now.System == "shell" || !waits && (s.Protocol == model.ProtoKube || t.info.Detected == "linux-admin")
	if w, command, ok := history.Given(line); ok {
		x.command, x.shell = command, w.System == "shell"
	} else if rest, ok := strings.CutPrefix(line, cursor+" "); ok && cursor != "" && (t.info.Detected == "" || t.info.Detected == "linux-admin") {
		x.command, x.shell = strings.TrimSpace(rest), true // behind a prompt of someone's own
	} else {
		x.command = strings.TrimLeft(line, "❯➜→λ$%#> ")
	}
	// A command that goes to another folder prints from there, and only the
	// prompt behind the last one tells which that is.
	if slices.ContainsFunc(strings.Fields(x.command), func(s string) bool { return s == "cd" || s == "pushd" || s == "popd" }) {
		x.where.dir = ""
		if at := t.placeNow(cursor); len(t.marks) > 0 && mark == &t.marks[len(t.marks)-1] && sameHost(at.host, x.where.host) {
			x.where.dir = at.dir
		}
	}
}

// home tells whether a command was given on the machine that the connection
// leads to, and not behind it, as in a container or with another ssh.
func (x *spot) home() bool {
	return x.t.info.Session.SSH.Command == "" && sameHost(x.where.host, x.t.home.host)
}

// through tells whether the connection leads to more than its terminal.
func (u *UI) through(t *tab) bool {
	s := &t.info.Session
	return !u.security.Strict() && t.info.State == "open" && s.Protocol == model.ProtoSSH && s.SSH.Command == ""
}

// place is the spot as package pointed wants it.
func (x *spot) place() *pointed.Place {
	return &pointed.Place{Line: x.line, At: x.byte, Command: x.command, Shell: x.shell, Above: func(yield func(string) bool) {
		_, y, _, _ := x.t.joined(x.at.Y, x.t.wraps)
		for y--; y > x.from && y > x.at.Y-kubeRows; {
			line, from, _, _ := x.t.joined(y, x.t.wraps)
			if !yield(strings.TrimRight(line, " ")) {
				return
			}
			y = from - 1
		}
	}}
}

func shortened(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

func (u *UI) copies(name, text, note string) entry {
	return entry{name: name, note: note, icon: "copy", run: func() { u.copy(text) }}
}

// ---- links and ports

// local tells to which port of its own machine a link leads.
func local(link string) (host string, port int, ok bool) {
	x, err := url.Parse(link)
	if err != nil {
		return "", 0, false
	}
	port = firstInt(x.Scheme == "https", 443, 80)
	if s := x.Port(); s != "" {
		port, _ = strconv.Atoi(s)
	}
	host = x.Hostname()
	a, err := netip.ParseAddr(host)
	if strings.EqualFold(host, "localhost") || err == nil && (a.IsLoopback() || a.IsUnspecified()) {
		return "localhost", port, true
	}
	return host, port, false
}

// openLink opens what a link means where it was printed: localhost is there,
// and not here.
func (u *UI) openLink(t *tab, link string) {
	if _, _, ok := local(link); ok && u.through(t) {
		u.openThrough(t, link)
		return
	}
	u.OpenURL(link)
}

func (u *UI) openThrough(t *tab, link string) {
	x, err := url.Parse(link)
	if err != nil {
		u.problem(err)
		return
	}
	host, port, _ := local(link)
	id := t.info.ID
	fetch(u, func() (string, error) { return u.a.LeadTo(id, host, port) }, func(at string) {
		x.Host = at
		u.toast(at + " leads to " + hostPort(host, port) + " of " + t.title() + " until you disconnect.")
		u.OpenURL(x.String())
	})
}

func (u *UI) readLink(x *spot) []entry {
	l := x.t.linkAt(x.at)
	if l == "" {
		return nil
	}
	open, copied := entry{name: "Open the link", icon: "link", run: func() { u.OpenURL(l) }}, u.copies("Copy the link", l, "")
	if u.through(x.t) {
		through := entry{name: "Open the link through SSH", icon: "link", run: func() { u.openThrough(x.t, l) }}
		host, _, there := local(l)
		if there {
			return []entry{through, copied}
		}
		if a, err := netip.ParseAddr(host); err == nil && (a.IsPrivate() || a.IsLinkLocalUnicast()) {
			return []entry{open, through, copied}
		}
	}
	return []entry{open, copied}
}

// Ports at which programs show a page.
func isWeb(port int) bool {
	return slices.Contains([]int{80, 443, 3000, 3001, 4000, 4200, 5000, 5173, 5601, 7860, 9000, 9090, 9093, 9443, 15672, 16686, 19999}, port) || port >= 8000 && port < 9000
}

// openPort names the machine too, if it is another one than the server.
func (u *UI) openPort(t *tab, host string, port int, name string) entry {
	what := firstIf(host == "localhost", "port "+strconv.Itoa(port), hostPort(host, port))
	if isWeb(port) {
		scheme := firstIf(port == 443 || port%1000 == 443 || port == 8006, "https", "http")
		return entry{name: "Open " + what + " in the browser", note: "through SSH", icon: "tunnel", run: func() { u.openThrough(t, scheme+"://"+hostPort(host, port)) }}
	}
	return entry{name: "Tunnel to " + what + firstIf(name != "", " of "+name, ""), note: "through SSH", icon: "tunnel", run: func() {
		id := t.info.ID
		fetch(u, func() (string, error) { return u.a.LeadTo(id, host, port) }, func(at string) {
			u.copy(at)
			u.toast(at + " leads to " + hostPort(host, port) + " of " + t.title() + " until you disconnect.")
		})
	}}
}

// ---- containers and the ports of programs

func (u *UI) readRow(x *spot) (items []entry) {
	if !u.through(x.t) || !x.home() {
		return nil
	}
	c, ok := x.place().Row()
	if !ok {
		return nil
	}
	if c.Kind == pointed.Listener {
		// Another machine in the line is what someone means who points at it.
		if w, ok := pointed.Read(x.word, true); ok && w.Kind == pointed.Address && w.Text != c.Host {
			return nil
		}
		return []entry{u.openPort(x.t, c.Host, c.Ports[0], "")}
	}
	if as, ok := x.asThere(c); ok {
		if c.On {
			items = append(items, u.container(x.t, "Shell in ", c, as, false))
		}
		items = append(items, u.container(x.t, "Follow the logs of ", c, as, true))
	}
	for _, n := range c.Ports[:min(3, len(c.Ports))] {
		items = append(items, u.openPort(x.t, "localhost", n, c.Text))
	}
	return items
}

// turned tells how the shell at a place became that of its user, counted from
// the user of the connection. The command behind the prompt before it tells
// what was done, and is not kept.
func (t *tab) turned(at shellPlace) []pointed.Turn {
	switch {
	case !sameHost(at.host, t.home.host): // in a container, or on another computer for now
		return t.as
	case at.user == t.home.user:
		return nil
	case at.user == "": // not told
		return t.as
	}
	for i, x := range t.as {
		if x.User == at.user { // went back with exit
			return t.as[:i+1]
		}
	}
	how := pointed.Turn{User: at.user}
	for i := len(t.marks) - 1; i >= 0; i-- {
		y := t.rowOf(t.marks[i].line)
		if y < -t.vt.ScrollbackLen() {
			break
		}
		line, _, _, _ := t.joined(y, t.wraps)
		// The answers to sudo and su stand behind a question, not behind a prompt.
		if w, command, ok := history.Given(strings.TrimRight(line, " ")); ok && command != "" {
			if w.Host == "" || sameHost(w.Host, t.home.host) {
				how = pointed.Became(command, at.user)
			}
			break
		}
	}
	// Root becomes anyone without a password, whoever was in between.
	as, root := t.as, t.home.user == "root"
	if i := slices.IndexFunc(as, func(x pointed.Turn) bool { return x.User == "root" }); root || i >= 0 {
		if as = as[:i+1]; how.By != "sudo" {
			how.By, how.Login = "su", how.Login || how.By == ""
		}
	}
	return append(slices.Clip(as), how)
}

// asThere tells how to become the user who gave the command, and whether that
// is known. Only the way to root can be left to the server.
func (x *spot) asThere(c pointed.Thing) (as []pointed.Turn, ok bool) {
	me, there := x.t.home.user, x.where.user
	as = x.as
	switch {
	case there == me || there == "":
		as = nil
		// Steps after the sign-in can have changed the user before the first prompt.
		if login := x.t.info.Session.Username; there == "root" && login != "" && login != "root" {
			as = []pointed.Turn{{User: "root"}}
		}
	case len(as) == 0 || as[len(as)-1].User != there:
		as = []pointed.Turn{{User: there}}
	}
	if c.As != nil {
		as = append(slices.Clip(as), *c.As)
	}
	return as, !slices.ContainsFunc(as, func(t pointed.Turn) bool { return t.By == "" && t.User != "root" })
}

func (u *UI) container(t *tab, does string, c pointed.Thing, as []pointed.Turn, logs bool) entry {
	return entry{name: does + c.Text, icon: firstIf(logs, "note", "server"), run: func() {
		id := t.info.ID
		fetch(u, func() (app.TabInfo, error) { return app.Container(u.a, id, c.Tool, as, c.Text, logs) }, func(i app.TabInfo) { u.add(i) })
	}}
}

// ---- files

// whole is a path from the root or from the home folder, if that is known.
func (x *spot) whole(file string) (string, bool) {
	if !strings.HasPrefix(file, "/") && file != "~" && !strings.HasPrefix(file, "~/") {
		if x.where.dir == "" {
			return "", false
		}
		file = path.Join(x.where.dir, file)
	}
	// The home folder is that of who is connected.
	if file[0] == '~' && x.where.user != x.t.home.user {
		return "", false
	}
	return file, true
}

// fileEntries leads to a file on the server.
func (u *UI) fileEntries(x *spot, named string) (items []entry) {
	t := x.t
	s := t.info.Session.Protocol
	if !t.info.Files || u.security.Strict() || t.info.State != "open" || s != model.ProtoSSH && s != model.ProtoKube || !x.home() {
		return nil
	}
	file, ok := x.whole(named)
	if !ok {
		return nil
	}
	name, id := path.Base(file), t.info.ID
	shown := shortened(name, 40)
	me, there := first(t.info.Session.Username, t.home.user), x.where.user
	other := me != "" && there != "" && there != me
	do := func(read bool, fn func(app.RemoteFile)) func() {
		return func() {
			fetch(u, func() (app.RemoteFile, error) {
				r, err := u.a.FindRemote(id, file, read)
				if other && errors.Is(err, os.ErrPermission) {
					err = fmt.Errorf("no permission to read %s. Files come over the connection, which is signed in as %s, also while the terminal goes on as %s", name, me, there)
				}
				return r, err
			}, fn)
		}
	}
	if name != "/" && name != "~" {
		items = append(items, entry{name: "Download " + shown, icon: "download", run: do(true, func(r app.RemoteFile) {
			if err := u.a.Download(id, []string{r.Path}, app.Downloads(), "rename"); err != nil {
				u.problem(err)
				return
			}
			u.toast("Downloading " + name + " to " + app.Downloads())
		})})
	}
	if u.showTool("files") {
		items = append(items, entry{name: "Show " + shown + " in Files", icon: "files", run: do(false, func(r app.RemoteFile) { u.showFile(t, r.Path) })})
	}
	return items
}

// readFile finds files also without their folder, as ls prints them.
func (u *UI) readFile(x *spot) []entry {
	if c, ok := x.place().File(); ok {
		return u.fileEntries(x, c.Text)
	}
	return nil
}

// ---- several at once

// readSelection is for more than a word.
func (u *UI) readSelection(x *spot) (items []entry) {
	text := strings.TrimSpace(x.t.selection())
	if text == "" || x.picked != "" || len(text) > 1<<20 {
		return nil
	}
	if a, b := x.t.ends(); before(x.at, a) || before(b, x.at) {
		return nil
	}
	var macs []string
	var hosts []model.Session
	seen := map[string]bool{}
	for _, w := range pointed.Words(text) {
		c, _ := pointed.Read(w, x.shell)
		key := c.Text
		if c.Kind == pointed.MAC {
			key = strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(key))
		}
		if c.Kind != pointed.MAC && c.Kind != pointed.Address || seen[key] || key == x.t.info.Session.Host {
			continue
		}
		seen[key] = true
		if c.Kind == pointed.MAC {
			macs = append(macs, c.Text)
		} else {
			hosts = append(hosts, u.sessionFor(x.t, c.Text))
		}
	}
	if len(macs) > 1 {
		items = append(items, entry{name: fmt.Sprintf("Vendors of %d MAC addresses…", len(macs)), icon: "search", run: func() { u.showMakers(macs) }})
	}
	if n := len(hosts); n > 1 && n <= kubeMost {
		items = append(items, entry{name: fmt.Sprintf("Connect to these %d addresses", n), note: "in tiles", icon: "plus", run: func() {
			for _, h := range hosts {
				u.launch(h, x.t.info.Private)
			}
		}})
	}
	return items
}

func (u *UI) showMakers(macs []string) {
	var b strings.Builder
	for _, m := range macs {
		fmt.Fprintf(&b, "%-17s  %s\n", m, first(maker.Of(m), "not registered"))
	}
	text := strings.TrimRight(b.String(), "\n")
	d := u.show("Vendors")
	d.width, d.no = 620, "Close"
	d.body = func(f *form) {
		f.view("", text, max(90, min(460, 24+18*len(macs), f.room-60)))
		f.buttons(btn{name: "Copy", icon: "copy", fn: func() { u.copy(text) }})
		f.note("From the public list of the IEEE, which is part of GigaPuTTY. Nothing is sent.")
	}
}

// sessionFor is the saved session with an address, or a new one.
func (u *UI) sessionFor(t *tab, host string) model.Session {
	for _, s := range u.state.Sessions {
		if strings.EqualFold(s.Host, host) && model.UsesSSH(s.Protocol) && !model.FilesOnly(s.Protocol) {
			return s
		}
	}
	s, _ := address("ssh", firstIf(strings.Contains(host, ":"), "["+host+"]", host))
	s.Username = t.info.Session.Username
	return s
}

// outputAt is the number of the output that a place belongs to.
func (t *tab) outputAt(p image.Point) (id outputID, ok bool) {
	for _, s := range t.outputSpans() {
		if p.Y >= s.from && p.Y < s.end {
			return s.id, true
		}
	}
	return id, false
}
