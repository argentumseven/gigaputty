package desktop

import (
	"errors"
	"fmt"
	"image"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/widget"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Files on this computer and on the server of a session, side by side. It is
// the same over SFTP, FTP and FTPS. Devices without them get SCP, TFTP and the
// transfers through the terminal.

// fileSide is one of the two lists.
type fileSide struct {
	list    app.Listing
	read    bool
	at      string // in the field, before Enter
	trouble error
	busy    bool
	seq     int
	picked  []string
	cursor  string
	order   []string // the names as they stand
	focus   bool     // a place for the keyboard
	place   image.Rectangle
	want    string // to go to when the list comes
	show    bool   // the cursor is to be in view
}

type filesState struct {
	ui          *UI
	t           *tab
	gen         int
	k           *keep
	here, there fileSide
	protocol    string // selected transfer method, separate from the terminal protocol
	asked       bool   // the server was asked for its files
	policy      string
	hidden      bool
	ended       int
	drag        *fileSide
}

func (u *UI) filesPane(t *tab) *filesState {
	if t.files == nil {
		t.files = &filesState{ui: u, t: t, k: newKeep(), policy: "rename", ended: u.ended}
		t.files.open(&t.files.here, u.lastDir)
	}
	s := t.files
	if s.gen != t.info.Generation {
		// Another connection has to be asked again.
		s.gen, s.asked = t.info.Generation, false
		s.there = fileSide{seq: s.there.seq + 1}
		s.protocol = ""
	}
	if s.protocol == "" {
		switch proto := t.info.Session.Protocol; {
		case model.FilesOnly(proto) || proto == model.ProtoKube:
			s.protocol = proto
		case proto == model.ProtoSSH || u.security.Strict():
			s.protocol = model.ProtoSFTP
		default:
			s.protocol = "zmodem"
		}
	}
	return s
}

// visit asks the server for a folder. A terminal session never does that by
// itself: some devices log it, refuse it or hang up.
func (s *filesState) visit(dir string) {
	s.asked = true
	s.open(&s.there, dir)
}

// goTo marks an entry of a list, or opens it if it is a folder.
func (s *filesState) goTo(x *fileSide, name string) {
	i := slices.IndexFunc(x.list.Entries, func(e app.Entry) bool { return e.Name == name })
	switch {
	case i < 0:
		if name != "/" {
			s.ui.toast(name + " is not in " + x.list.Path)
		}
	case x.list.Entries[i].Dir:
		s.open(x, s.join(x, name))
	default:
		if strings.HasPrefix(name, ".") {
			s.hidden = true
		}
		x.picked, x.cursor, x.show = []string{name}, name, true
	}
}

func (s *filesState) mine(x *fileSide) bool { return x == &s.here }

func (s *filesState) open(x *fileSide, dir string) {
	x.seq++
	x.busy = true
	u, seq, mine, id, read := s.ui, x.seq, s.mine(x), s.t.info.ID, x.read
	go func() {
		var l app.Listing
		var err error
		if mine {
			l, err = u.a.ListLocal(dir)
			if err != nil && dir != "" && !read {
				l, err = u.a.ListLocal("")
			}
		} else {
			l, err = u.a.ListRemote(id, dir)
		}
		u.post(func() {
			if seq != x.seq {
				return
			}
			x.busy, x.trouble = false, err
			if err != nil {
				return
			}
			if l.Path != x.list.Path {
				x.picked, x.cursor = nil, ""
				s.k.scroll("t:" + s.table(x)).top()
			}
			x.read, x.list, x.at = true, l, l.Path
			has := func(n string) bool {
				return slices.ContainsFunc(l.Entries, func(e app.Entry) bool { return e.Name == n })
			}
			x.picked = slices.DeleteFunc(x.picked, func(n string) bool { return !has(n) })
			if want := x.want; want != "" {
				x.want = ""
				s.goTo(x, want)
			}
			if mine {
				u.lastDir = l.Path
			}
		})
	}()
}

func (s *filesState) table(x *fileSide) string { return firstIf(s.mine(x), "here", "there") }

func (s *filesState) again(x *fileSide) {
	if x.read {
		s.open(x, x.list.Path)
	}
}

func (s *filesState) join(x *fileSide, name string) string {
	if s.mine(x) {
		return s.ui.a.JoinLocal(x.list.Path, name)
	}
	return path.Join(x.list.Path, name)
}

func (s *filesState) paths(x *fileSide) []string {
	var out []string
	for _, n := range x.picked {
		out = append(out, s.join(x, n))
	}
	return out
}

func (s *filesState) entry(x *fileSide, name string) *app.Entry {
	for i := range x.list.Entries {
		if x.list.Entries[i].Name == name {
			return &x.list.Entries[i]
		}
	}
	return nil
}

// copy starts to copy what is chosen on one side to the folder of the other.
func (s *filesState) copy(from *fileSide) {
	if s.t.info.State != "open" {
		return
	}
	if s.mine(from) && s.single() {
		s.transfer("send")
		return
	}
	if !s.browsing() {
		return
	}
	u, id, list := s.ui, s.t.info.ID, s.paths(from)
	remote, local, policy := s.there.list.Path, s.here.list.Path, s.policy
	if len(list) == 0 || !s.here.read || !s.there.read {
		return
	}
	if s.mine(from) {
		u.task(func() error { return u.a.Upload(id, list, remote, policy) })
	} else {
		u.task(func() error { return u.a.Download(id, list, local, policy) })
	}
}

// change does something on the server and reads the folder again.
func (s *filesState) change(work func() error) {
	u := s.ui
	go func() {
		err := work()
		u.post(func() {
			u.problem(err)
			s.again(&s.there)
			s.again(&s.here)
		})
	}()
}

func (s *filesState) enter(x *fileSide, name string) {
	e := s.entry(x, name)
	switch {
	case e == nil:
	case e.Dir:
		s.open(x, s.join(x, name))
	default:
		x.picked = []string{name}
		s.copy(x)
	}
}

func (s *filesState) newFolder(x *fileSide) {
	u := s.ui
	u.askText("New folder on "+s.name(x), "Name", "", func(v string) {
		if v == "" {
			return
		}
		at := s.join(x, v)
		s.change(func() error {
			if s.mine(x) {
				return u.a.MakeLocalDir(at)
			}
			return u.a.MakeRemoteDir(s.t.info.ID, at)
		})
	})
}

func (s *filesState) name(x *fileSide) string {
	return firstIf(s.mine(x), "this computer", s.t.title())
}

func (s *filesState) rename(name string) {
	u := s.ui
	from := s.join(&s.there, name)
	d := u.askText("Rename "+name, "New name", name, func(v string) {
		if v != "" && v != name {
			to := s.join(&s.there, v)
			s.change(func() error { return u.a.RenameRemote(s.t.info.ID, from, to) })
		}
	})
	if stem := strings.TrimSuffix(name, path.Ext(name)); stem != "" && stem != name {
		body, once := d.body, sync.Once{}
		d.body = func(f *form) { // typing replaces the name and leaves its ending
			body(f)
			once.Do(func() {
				if ed, ok := f.k.auto.(*widget.Editor); ok {
					ed.SetCaret(len([]rune(stem)), 0)
				}
			})
		}
	}
}

func (s *filesState) remove() {
	u, list := s.ui, s.paths(&s.there)
	if len(list) == 0 {
		return
	}
	what := path.Base(list[0])
	if len(list) > 1 {
		what = digits(len(list)) + " entries"
	}
	folder := slices.ContainsFunc(list, func(p string) bool { e := s.entry(&s.there, path.Base(p)); return e != nil && e.Dir })
	text := "It is on " + s.t.title() + " and cannot be brought back."
	if len(list) > 1 {
		text = "They are on " + s.t.title() + " and cannot be brought back."
	}
	if folder {
		text += firstIf(len(list) == 1, " Everything in this folder is deleted too.", " Everything in the folders is deleted too.")
	}
	u.confirmDanger("Delete "+what+"?", text, "Delete", func() {
		s.change(func() error { return u.a.DeleteRemote(s.t.info.ID, list) })
	})
}

// fileMode reads permissions such as -rw-r--r-- as the number 644.
func fileMode(text string) int {
	if len(text) < 9 {
		return 0
	}
	n := 0
	for i, c := range text[len(text)-9:] {
		// s and t stand for an x with something more, S and T for none.
		if c != '-' && c != 'S' && c != 'T' {
			n |= 1 << (8 - i)
		}
		if strings.ContainsRune("sStT", c) {
			n |= 0o1000 << (2 - i/3)
		}
	}
	return n
}

func (s *filesState) permissions(e app.Entry) {
	u := s.ui
	at := s.join(&s.there, e.Name)
	mode := fileMode(e.Mode)
	text := fmt.Sprintf("%03o", mode)
	d := u.show("Permissions of " + e.Name)
	d.width = 440
	d.body = func(f *form) {
		if n, err := strconv.ParseInt(text, 8, 32); err == nil && n >= 0 {
			mode = int(n)
		}
		const first, step = 150, 76
		y := f.next(20)
		for i, n := range []string{"Read", "Write", "Run"} {
			f.small(f.x+first+i*step, y, step, 20, f.sub, firstIf(e.Dir && i == 2, "Enter", n))
		}
		f.gap = 6
		for r, who := range []string{"Owner", "Group", "Everyone else"} {
			y := f.next(26)
			f.text1(f.x, y, first, 26, f.fg, who)
			for i := range 3 {
				bit := 1 << (8 - r*3 - i)
				f.check(f.id("bit"), f.x+first+i*step+7, y+5, mode&bit != 0, func() {
					mode ^= bit
					text = fmt.Sprintf("%03o", mode)
				})
			}
		}
		f.gap = 14
		f.row(fix(120, func(f *form) { f.text("As a number", &text, opt{mono: true, focus: true}) }))
		var more []string
		for _, k := range []struct {
			bit          int
			file, folder string
		}{{0o4000, "runs as its owner", ""}, {0o2000, "runs as its group", "new files get its group"}, {0o1000, "", "only owners delete in it"}} {
			if s := firstIf(e.Dir, k.folder, k.file); mode&k.bit != 0 && s != "" {
				more = append(more, s)
			}
		}
		if len(more) > 0 {
			f.note("The first digit: " + strings.Join(more, ", ") + ".")
		}
	}
	d.ok("Set them", func() error {
		n, err := strconv.ParseInt(strings.TrimSpace(text), 8, 32)
		if err != nil || n < 0 || n > 0o7777 {
			return errors.New("the number has three or four digits from 0 to 7, for example 644")
		}
		s.change(func() error { return u.a.ChmodRemote(s.t.info.ID, at, strings.TrimSpace(text)) })
		return nil
	})
}

// edit changes a small text file on the original connection.
func (s *filesState) edit(name string) {
	u, id, at := s.ui, s.t.info.ID, s.join(&s.there, name)
	generation := s.t.info.Generation
	fetch(u, func() (string, error) { return u.a.ReadRemote(id, at) }, func(old string) {
		// The field works with plain line breaks. The file keeps its own.
		windows := strings.Contains(old, "\r\n") && strings.Count(old, "\n") == strings.Count(old, "\r\n")
		shown := old
		if windows {
			shown = strings.ReplaceAll(old, "\r\n", "\n")
		}
		text := shown
		d := u.show(at)
		d.width = 860
		d.body = func(f *form) {
			if b := f.k.eds[&text]; b != nil {
				f.indents(b.ed, "\t")
			}
			f.area("", &text, max(200, min(560, f.room-60)))
			note := many(strings.Count(strings.TrimSuffix(text, "\n"), "\n")+1, "line", "lines")
			if windows {
				note += ", with the line breaks of Windows, which it keeps"
			}
			if model.UsesSSH(s.t.info.Session.Protocol) {
				note += ". Atomic replacement creates a new file. Hard links and custom access rules may change."
			}
			f.note(note)
		}
		d.unsaved = func() bool { return text != shown }
		d.leave = func() bool {
			if text == shown {
				return true
			}
			u.confirmDanger("Discard the changes?", at+" is not saved.", "Discard", func() { u.finish(d) })
			return false
		}
		d.ready = func() string { return firstIf(text == shown, "Nothing was changed", "") }
		d.ok("Save on "+s.t.title(), func() error {
			now := text
			if windows {
				now = strings.ReplaceAll(text, "\n", "\r\n")
			}
			d.stay = true
			u.work(d, func() error { return u.a.WriteRemoteAt(id, generation, at, old, now) }, func() {
				u.finish(d)
				u.toast("Saved " + at)
				s.again(&s.there)
			})
			return nil
		})
	})
}

// menu are the things that can be done with what is chosen, or with a folder.
func (s *filesState) menu(x *fileSide) {
	u := s.ui
	list := s.paths(x)
	one := ""
	var e app.Entry
	if len(x.picked) == 1 {
		one = x.picked[0]
		if v := s.entry(x, one); v != nil {
			e = *v
		}
	}
	title := s.name(x)
	if one != "" {
		title = one
	} else if len(list) > 1 {
		title = plural(len(list), "entry", "entries")
	}
	items := []entry{heading(firstIf(title == "this computer", capital(title), title))}
	ready := s.here.read && (s.there.read && s.browsing() || s.single() && len(list) == 1 && !e.Dir)
	if s.mine(x) {
		items = append(items, entry{name: "Upload", icon: "up", off: !ready || len(list) == 0, run: func() { s.copy(x) }})
	} else {
		items = append(items,
			entry{name: "Download", icon: "down", off: !ready || len(list) == 0, run: func() { s.copy(x) }},
			entry{name: "Edit…", icon: "edit", off: one == "" || e.Dir || s.protocol == model.ProtoKube, run: func() { s.edit(one) }},
			entry{name: "Rename…", off: one == "", keys: "F2", run: func() { s.rename(one) }},
			entry{name: "Permissions…", icon: "lock", off: one == "", run: func() { s.permissions(e) }},
		)
	}
	items = append(items, entry{name: "Copy the path", icon: "copy", off: len(list) == 0, run: func() { u.copy(strings.Join(list, "\n")) }})
	if !s.mine(x) {
		items = append(items, entry{name: "Delete…", icon: "trash", danger: true, off: len(list) == 0, keys: "Delete", run: s.remove})
	}
	items = append(items, ruleLine, entry{name: "New folder…", icon: "folder", off: !x.read, run: func() { s.newFolder(x) }},
		entry{name: "Read again", icon: "again", run: func() { s.again(x) }},
		entry{name: "Show hidden files", kind: 't', on: s.hidden, run: s.toggleHidden})
	u.openMenu(items...)
}

// toggleHidden also drops hidden files from what is chosen: nobody would see
// that they are deleted or copied along.
func (s *filesState) toggleHidden() {
	if s.hidden = !s.hidden; s.hidden {
		return
	}
	for _, x := range []*fileSide{&s.here, &s.there} {
		x.picked = slices.DeleteFunc(x.picked, func(n string) bool { return strings.HasPrefix(n, ".") })
		if strings.HasPrefix(x.cursor, ".") {
			x.cursor = ""
		}
	}
}

// Methods are explicit. Choosing a protocol never probes a device or sends
// credentials. Only an SSH terminal can share its connection with SFTP/SCP.
func (s *filesState) methods() []option {
	if s.t.info.Session.Protocol == model.ProtoKube {
		return options(model.ProtoKube, "kubectl")
	}
	opts := options("sftp", "SFTP", "scp", "SCP")
	if !s.ui.security.Strict() {
		opts = append(opts, option{value: "ftps", name: "FTP over TLS"})
	}
	if !s.ui.security.Strict() && !s.ui.isOff("insecureProtocols") {
		opts = append(opts, option{value: "ftp", name: "FTP"})
	}
	for _, w := range s.ui.waysOf(s.t) {
		if w.id != model.ProtoSCP {
			opts = append(opts, option{value: w.id, name: w.name})
		}
	}
	return opts
}

func (s *filesState) browsing() bool {
	p := s.t.info.Session.Protocol
	return s.protocol != model.ProtoSCP && (p == s.protocol || p == model.ProtoSSH && s.protocol == model.ProtoSFTP)
}

func (s *filesState) single() bool {
	if s.t.info.State != "open" {
		return false
	}
	return slices.ContainsFunc(s.ui.waysOf(s.t), func(w wayOf) bool { return w.id == s.protocol })
}

func (s *filesState) transfer(direction string) {
	if !s.single() {
		return
	}
	from := ""
	if direction == "send" && len(s.here.picked) != 0 {
		if len(s.here.picked) != 1 {
			s.ui.say("Choose one file to send", true)
			return
		}
		name := s.here.picked[0]
		if e := s.entry(&s.here, name); e == nil || e.Dir {
			s.ui.say("Choose a file to send", true)
			return
		}
		from = s.join(&s.here, name)
	}
	s.ui.transferFile(s.t, s.protocol, direction, from, s.here.list.Path)
}

func (s *filesState) connectFiles(x model.Session) {
	u, private := s.ui, s.t.info.Private
	x.Name = s.t.title() + " · " + strings.ToUpper(x.Protocol)
	// A terminal's commands and tunnels must not run a second time.
	x.LoginSteps, x.SSH.Forwards, x.SSH.Env = nil, nil, nil
	x.SSH.Command, x.SSH.ForwardX11, x.SSH.ForwardAgent = "", false, false
	x.AutoReconnect, x.Logging.Auto = false, "off"
	fetch(u, func() (app.TabInfo, error) { return u.a.ConnectOnce(x, app.Passwords{}, private) }, func(i app.TabInfo) {
		u.add(i)
	})
}

func (s *filesState) alone() {
	old, proto := s.t.info.Session, s.protocol
	if model.UsesSSH(old.Protocol) && model.UsesSSH(proto) {
		old.Protocol = proto
		s.connectFiles(old)
		return
	}
	// Never carry SSH keys, credentials or a port to a different service.
	x := model.Session{Host: old.Host, Username: old.Username, Protocol: proto, Port: model.DefaultPort(proto)}
	d := s.ui.show("Connect over " + strings.ToUpper(proto))
	d.body = func(f *form) {
		f.text("Host", &x.Host, opt{focus: true})
		f.port("Port", &x.Port, opt{})
		f.text("Username", &x.Username)
		if proto == model.ProtoFTP {
			f.warns("FTP sends your password and files without encryption.")
		}
	}
	d.ready = func() string {
		if strings.TrimSpace(x.Host) == "" {
			return "Enter a host"
		}
		if x.Port < 1 || x.Port > 65535 {
			return "Enter a port from 1 to 65535"
		}
		return ""
	}
	d.ok("Connect", func() error { s.connectFiles(x); return nil })
}

func (c canvas) filesPane() {
	t := c.current()
	c.paneHead("Files", "")
	if t == nil {
		f := c.form(newKeep(), 13, paneTop+13, c.width()-26)
		f.note("Open a session to see its files.")
		return
	}
	c.area(0, paneTop, c.width(), c.height()-paneTop, func(c canvas) { c.filesOf(t) })
}

func (c canvas) filesOf(t *tab) {
	if c.security.Strict() && len(t.info.Info.Weak) > 0 {
		f := c.form(newKeep(), 13, 13, c.width()-26)
		f.warns("This maintenance exception is for terminal access only. Reconnect with modern SSH to transfer files.")
		return
	}
	u := c.UI
	s := u.filesPane(t)
	s.k.begin()
	if !s.asked && t.info.Files && t.info.State == "open" && t.info.Session.Protocol == model.ProtoKube {
		s.visit("") // a cluster does not mind, other than some devices
	}
	if s.ended != u.ended {
		// A transfer that has ended changes one of the lists.
		s.ended = u.ended
		s.again(&s.here)
		if s.browsing() {
			s.again(&s.there)
		}
	}
	w, h := c.width(), c.height()
	// Protocol and sign-in belong to the remote side. Only a live pair
	// of folder listings shares the selection and collision controls.
	jobs := c.transfers()
	jobH := 0
	if len(jobs) > 0 {
		jobH = min(len(jobs)*41+10, max(60, h*26/100))
	}
	room := h - jobH
	const actionsH = 49
	if s.browsing() && s.there.read && t.info.State == "open" {
		room -= actionsH
		c.box(0, room, w, 1, 0, c.border)
		s.actions(c.form(s.k, 11, room+10, w-22))
	}
	if w >= 720 {
		half := w / 2
		c.area(0, 0, half, room, func(c canvas) { s.column(c, &s.here) })
		c.box(half, 0, 1, room, 0, c.border)
		c.area(half+1, 0, w-half-1, room, func(c canvas) { s.column(c, &s.there) })
	} else {
		// Keep the local list still when the remote method changes.
		half := max(0, (h-jobH-actionsH)/2)
		c.area(0, 0, w, half, func(c canvas) { s.column(c, &s.here) })
		c.box(0, half, w, 1, 0, c.border)
		c.area(0, half+1, w, room-half-1, func(c canvas) { s.column(c, &s.there) })
	}
	if jobH > 0 {
		c.box(0, h-jobH, w, 1, 0, c.border)
		c.list(s.k.scroll("jobs"), 0, h-jobH+1, w-2, jobH-1, len(jobs)+1, func(c canvas, i int) int {
			if i == len(jobs) {
				return 8
			}
			return c.transferRow(s.k, jobs[i], w)
		})
	}
}

func (s *filesState) actions(f *form) {
	y := f.next(29)
	x := f.x
	why := func(from *fileSide) string {
		switch {
		case s.t.info.State != "open":
			return "Not connected"
		case !s.there.read:
			return "Open the files of " + s.t.title() + " first"
		case len(from.picked) == 0:
			return "Choose files on " + s.name(from) + " first"
		}
		return ""
	}
	list := []btn{
		{name: "Upload", icon: "up", pri: true, tip: "To " + s.t.title(), why: why(&s.here), fn: func() { s.copy(&s.here) }},
		{name: "Download", icon: "down", pri: true, tip: "To this computer", why: why(&s.there), fn: func() { s.copy(&s.there) }},
	}
	if f.widthOf(list[0])+f.widthOf(list[1])+16+106 > f.w {
		for i := range list {
			list[i].name, list[i].tip = "", list[i].name+" · "+list[i].tip
		}
	}
	for _, b := range list {
		w := f.widthOf(b)
		f.press(b, x, y, w, 29)
		x += w + 8
	}
	f.dropdown("policy", x, y-1, min(190, f.x+f.w-x), s.policy, options("rename", "Keep both", "overwrite", "Replace files", "skip", "Skip files"), func(v string) { s.policy = v })
}

func (s *filesState) column(c canvas, x *fileSide) {
	u := s.ui
	w, h := c.width(), c.height()
	x.place = image.Rect(c.ox, c.oy, c.ox+w, c.oy+h)
	f := c.form(s.k, 11, 7, w-22)
	f.gap = 7
	head := f.next(31)
	if s.mine(x) {
		f.icon("computer", f.x, head+7, 16, c.accent)
		f.label(f.x+22, head, f.w-22, 31, 14, c.fg, "This computer", font.Medium)
	} else {
		s.remoteHeader(f, head)
		if !x.read || !s.browsing() {
			y := f.y + f.gap
			c.list(s.k.scroll("file-connect"), 0, y, w, h-y, 1, func(c canvas, _ int) int {
				body := c.form(s.k, 11, 2, w-22)
				s.closed(body, x)
				return body.y + 10
			})
			return
		}
	}
	y := f.next(29)
	at, right := f.x, f.w-70
	narrow := right-35 < 90
	if narrow {
		right = f.w - 35
	}
	f.press(btn{icon: "chevu", tip: "The folder above", off: x.list.Parent == x.list.Path || !x.read, fn: func() { s.open(x, x.list.Parent) }}, at, y, 29, 29)
	b := f.bind(&x.at, false, opt{mono: true})
	f.field(b.ed, at+35, y, f.x+right-at-35, 29, opt{mono: true, submit: func() { s.open(x, strings.TrimSpace(x.at)) }})
	f.sync(b, &x.at)
	if !narrow {
		f.press(btn{icon: "again", tip: "Read it again", fn: func() { s.open(x, x.list.Path) }}, f.x+f.w-64, y, 29, 29)
	}
	f.press(btn{icon: "more", tip: "More", fn: func() { s.menu(x) }}, f.x+f.w-29, y, 29, 29)
	if x.trouble != nil {
		f.fails(sentence(x.trouble.Error()) + ".")
	}
	s.keys(c, x)
	var rows []app.Entry
	for _, e := range x.list.Entries {
		if s.hidden || !strings.HasPrefix(e.Name, ".") {
			rows = append(rows, e)
		}
	}
	cols := []col{
		{name: "Name", w: 110, fr: 1, draw: func(c canvas, i, w int) {
			c.icon(firstIf(rows[i].Dir, "folder", "note"), 0, 7, 14, firstInk(rows[i].Dir, c.accent, c.sub))
			tw, _ := c.measure(rows[i].Name, 13, false, 0)
			c.text(22, 0, w-22, 28, c.fg, rows[i].Name)
			if rows[i].Link && tw+44 < w {
				c.text(22+tw+6, 0, 20, 28, c.sub, "→")
			}
		}, by: byText(func(i int) string { return rows[i].Name })},
		{name: "Size", w: 64, num: true, dim: true, text: func(i int) string {
			if rows[i].Dir {
				return ""
			}
			return size(rows[i].Size)
		}, by: byNumber(func(i int) int64 { return rows[i].Size })},
		{name: "Changed", w: 96, dim: true, text: func(i int) string { return since(rows[i].Time) }, by: byNumber(func(i int) int64 { return rows[i].Time })},
	}
	// Keep the name readable when Files shares a small window. The row
	// tooltip still includes the full name and time.
	if f.w < 322 {
		cols = cols[:2]
	}
	if f.w < 212 {
		cols = cols[:1]
	}
	if w > 560 {
		cols = append(cols, col{name: "Mode", w: 84, dim: true, mono: true, text: func(i int) string { return rows[i].Mode }})
	}
	y = f.y + f.gap
	tb := table{height: max(0, h-y-10), rowH: 28, fill: true, none: firstIf(x.busy, "Reading…", firstIf(len(x.list.Entries) > 0, "Only hidden files in here.", "Nothing in here.")),
		sort: sorting{col: 0}, first: func(i int) bool { return rows[i].Dir },
		tip: func(i int) string {
			e := rows[i]
			detail := e.Name
			if !e.Dir {
				detail += " · " + size(e.Size)
			}
			if e.Time > 0 {
				detail += " · " + time.UnixMilli(e.Time).Local().Format("2 Jan 2006, 15:04")
			}
			return detail
		},
		selected: func(i int) bool { return slices.Contains(x.picked, rows[i].Name) },
		click: func(i int) {
			s.pick(x, rows[i].Name)
			u.focus = &x.focus
		},
		double: func(i int) { s.enter(x, rows[i].Name) },
		menu: func(i int) {
			if !slices.Contains(x.picked, rows[i].Name) {
				x.picked, x.cursor = []string{rows[i].Name}, rows[i].Name
			}
			s.menu(x)
		},
		drag: func(i int) {
			if s.drag == nil {
				if !slices.Contains(x.picked, rows[i].Name) {
					x.picked, x.cursor = []string{rows[i].Name}, rows[i].Name
				}
				s.drag = x
			}
			u.holds = firstIf(len(x.picked) == 1, x.picked[0], plural(len(x.picked), "entry", "entries"))
		},
		drop: func(i int, ok bool) {
			to := &s.there
			if !s.mine(x) {
				to = &s.here
			}
			over := u.mouse.In(to.place)
			s.drag, u.holds = nil, ""
			if ok && over {
				s.copy(x)
			}
		},
		sorted: func(order []int) {
			x.order = x.order[:0]
			for _, i := range order {
				x.order = append(x.order, rows[i].Name)
			}
		},
	}
	f.table(s.table(x), len(rows), tb, cols...)
	if x.show && len(x.order) > 0 {
		x.show = false
		s.k.scroll("t:" + s.table(x)).scrollTo(slices.Index(x.order, x.cursor))
		u.wake()
	}
	if s.drag != nil && s.drag != x && u.mouse.In(x.place) && x.read {
		c.box(3, 3, w-6, h-6, min(c.radius, 8), ink{R: c.accent.R, G: c.accent.G, B: c.accent.B, A: 26})
	}
}

// remoteHeader remains visible while the device connects, while browsing
// a folder, and for protocols that transfer individual files by name.
func (s *filesState) remoteHeader(f *form, y int) {
	f.icon("server", f.x, y+7, 16, f.accent)
	f.label(f.x+22, y, 102, 31, 14, f.fg, firstIf(s.protocol == model.ProtoKube, "Container", "Remote device"), font.Medium)
	host := first(s.t.info.Session.Host, s.t.title())
	space := f.w - 128
	width := min(146, f.w-65)
	if space < 65+width+68 {
		f.small(f.x+128, y+1, space, 31, f.sub, host)
		y = f.next(31)
		width = min(200, f.w-65)
	} else {
		f.small(f.x+128, y+1, space-65-width, 31, f.sub, host)
	}
	at := f.x + f.w - width
	f.canvas.text(at-60, y, 58, 31, f.sub, "Protocol")
	f.dropdown("file-protocol", at, y, width, s.protocol, s.methods(), func(v string) {
		s.protocol = v
		s.k.scroll("file-connect").top()
	})
}

// closed shows the actions available without a remote folder listing.
func (s *filesState) closed(f *form, x *fileSide) {
	t := s.t
	f.gap = 10
	own := btn{name: "Separate connection", icon: "link", tip: "Sign in separately and keep this terminal open", fn: s.alone}
	retry := btn{name: "Try again", fn: func() { s.visit("") }}
	switch {
	case t.info.State != "open":
		f.note("Not connected.")
	case t.info.Session.Protocol == model.ProtoKube && !t.info.Files:
		f.note("Open a shell of the pod to see its files.")
	case !s.browsing():
		if !s.single() {
			if s.protocol == model.ProtoSCP && errors.Is(x.trouble, app.ErrFileChannelLimit) {
				f.note("This device needs a separate SSH connection for SCP. The terminal stays open.")
			} else {
				f.note("Sign in to the device in a separate file tab. Your current connection stays open.")
			}
			f.button(btn{name: "Connect over " + strings.ToUpper(s.protocol), icon: "link", pri: true, fn: s.alone})
			return
		}
		copyButtons := []btn{
			{name: "Upload…", icon: "up", pri: true, fn: func() { s.transfer("send") }},
			{name: "Download…", icon: "down", pri: true, fn: func() { s.transfer("fetch") }},
		}
		switch s.protocol {
		case model.ProtoSCP:
			f.note("SCP copies one file at a time. Select a local file to upload or enter the device path to download.")
			if t.info.Session.Protocol == model.ProtoSSH {
				copyButtons = append(copyButtons, own)
			}
		case "tftp":
			f.note("Upload or download one file by name using a remote TFTP server.")
			f.warns("TFTP has no authentication or encryption.")
		default:
			f.note("Start the sender or receiver on the device before transferring over the terminal.")
		}
		f.buttons(copyButtons...)
	case x.busy:
		f.note("Reading…")
	case errors.Is(x.trouble, app.ErrFileChannelLimit):
		f.warns("The device allows only one SSH channel. Use a separate connection to keep this terminal open.")
		own.pri = true
		f.buttons(own, retry)
	case errors.Is(x.trouble, app.ErrNoSFTP):
		f.warns("The device has no SFTP service available. Select SCP to copy a file by path.")
		f.button(retry)
	case x.trouble != nil:
		f.fails(sentence(x.trouble.Error()) + ".")
		f.button(retry)
	default:
		f.note("Browse folders over your current SSH session, or sign in separately if the device allows only one channel.")
		f.buttons(btn{name: "Browse files", icon: "folder", pri: true, fn: func() { s.visit("") }}, own)
	}
}

// pick chooses a file, with Ctrl one more, with Shift all up to it.
func (s *filesState) pick(x *fileSide, name string) {
	m := s.ui.mods
	switch {
	case m.Contain(key.ModShift) && x.cursor != "":
		x.span(x.cursor, name)
		return // the first one stays the start
	case m.Contain(key.ModShortcut):
		if i := slices.Index(x.picked, name); i >= 0 {
			x.picked = slices.Delete(x.picked, i, i+1)
		} else {
			x.picked = append(x.picked, name)
		}
	default:
		x.picked = []string{name}
	}
	x.cursor = name
}

func (x *fileSide) span(from, to string) {
	i, j := slices.Index(x.order, from), slices.Index(x.order, to)
	if i < 0 || j < 0 {
		x.picked = []string{to}
		return
	}
	x.picked = slices.Clone(x.order[min(i, j) : max(i, j)+1])
}

func (s *filesState) keys(c canvas, x *fileSide) {
	c.area(0, 0, 1, 1, func(c canvas) { event.Op(c.gtx.Ops, &x.focus) })
	move := func(to int, more bool) {
		if len(x.order) == 0 {
			return
		}
		to = min(max(to, 0), len(x.order)-1)
		name := x.order[to]
		if more && len(x.picked) > 0 {
			if slices.Contains(x.picked, name) {
				x.picked = slices.DeleteFunc(x.picked, func(n string) bool { return n == x.cursor })
			} else {
				x.picked = append(x.picked, name)
			}
		} else {
			x.picked = []string{name}
		}
		x.cursor = name
		s.k.scroll("t:" + s.table(x)).scrollTo(to)
	}
	c.remembers(&x.focus)
	keysOnly(c, &x.focus, func(e key.Event) {
		at := slices.Index(x.order, x.cursor)
		shift := e.Modifiers.Contain(key.ModShift)
		switch e.Name {
		case key.NameDownArrow:
			move(at+1, shift)
		case key.NameUpArrow:
			move(at-1, shift)
		case key.NamePageDown:
			move(at+10, false)
		case key.NamePageUp:
			move(at-10, false)
		case key.NameHome:
			move(0, false)
		case key.NameEnd:
			move(len(x.order)-1, false)
		case key.NameReturn, key.NameEnter:
			if at >= 0 {
				c.later(func() { s.enter(x, x.cursor) })
			}
		case key.NameDeleteBackward:
			if x.list.Parent != x.list.Path {
				s.open(x, x.list.Parent)
			}
		case key.NameDeleteForward:
			if !s.mine(x) {
				c.later(s.remove)
			}
		case key.NameF2:
			if !s.mine(x) && len(x.picked) == 1 {
				c.later(func() { s.rename(x.picked[0]) })
			}
		case "A":
			if e.Modifiers.Contain(key.ModShortcut) {
				x.picked = slices.Clone(x.order)
			}
		case key.NameTab:
			other := &s.there
			if !s.mine(x) || !s.there.read {
				other = &s.here
			}
			s.ui.focus = &other.focus
		case key.NameEscape:
			c.later(c.refocus)
		}
	})
}

// transfers are the copies that go on, and then those that have ended.
func (u *UI) transfers() []job {
	var out []job
	for _, j := range u.running() {
		if j.Kind == "transfer" {
			out = append(out, j)
		}
	}
	return append(out, u.past...)
}

// pace says how fast a copy is, and how long it still takes.
func pace(done, all int64, took time.Duration) string {
	if done <= 0 || took < 1500*time.Millisecond {
		return ""
	}
	per := float64(done) / took.Seconds()
	s := size(int64(per)) + "/s"
	if all > done && per > 0 {
		left := time.Duration(float64(all-done)/per) * time.Second
		switch {
		case left > 90*time.Minute:
			s += ", " + many(int(left.Hours()+.5), "hour", "hours") + " left"
		case left > 90*time.Second:
			s += ", " + many(int(left.Minutes()+.5), "minute", "minutes") + " left"
		default:
			s += ", " + many(max(1, int(left.Seconds())), "second", "seconds") + " left"
		}
	}
	return s
}

func (c canvas) transferRow(k *keep, j job, w int) int {
	const pad = 12
	u := c.UI
	f := c.form(k, pad, 0, w-2*pad)
	if j.State == "running" {
		b := btn{name: "Stop", fn: func() { u.a.StopJob(j.ID) }}
		bw := f.widthOf(b) - 4
		f.press(b, w-pad-bw, 6, bw, 24)
		about := size(j.Done)
		if j.Size > 0 {
			about += " of " + size(j.Size)
		}
		if p := pace(j.Done, j.Size, c.gtx.Now.Sub(u.jobSince[j.ID])); p != "" {
			about += ", " + p
		}
		tw, _ := c.measure(about, 12, false, 0)
		at := w - pad - bw - 10 - tw
		c.small(at, 5, tw+4, 24, c.sub, about)
		name := j.Name
		if j.File != "" && !strings.HasSuffix(j.Name, j.File) {
			name += "  " + j.File
		}
		c.text(pad, 5, at-pad-10, 24, c.fg, name)
		c.box(pad, 33, w-2*pad, 4, 2, blend(c.panel, c.fg, .15))
		if j.Size > 0 {
			c.box(pad, 33, int(float64(w-2*pad)*min(1, float64(j.Done)/float64(j.Size))), 4, 2, c.accent)
		}
		return 41
	}
	word, col := "Done", c.up
	if j.State == "done" && j.Size > 0 {
		word += ", " + size(j.Size)
	} else if j.State != "done" {
		word, col = first(j.Error, "Stopped"), firstInk(j.State == "failed", c.palette.bad, c.sub)
	}
	tw, _ := c.measure(word, 12, false, 0)
	tw = min(tw, (w-2*pad)*6/10)
	tip := ""
	if full, _ := c.measure(j.Name, 13, false, 0); full > w-2*pad-tw-12 || j.Error != "" {
		tip = j.Name + firstIf(j.Error != "", "\n"+j.Error, "")
	}
	c.touch(f.id("job"), 0, 0, w, 28, tip, touch{plain: true, quiet: true, menu: func() {
		u.openMenu(entry{name: "Copy the message", icon: "copy", off: j.Error == "", run: func() { u.copy(j.Error) }}, entry{name: "Clear this list", icon: "trash", run: func() { u.past = nil }})
	}})
	c.text(pad, 2, w-2*pad-tw-12, 26, c.fg, j.Name)
	c.small(w-pad-tw, 2, tw+3, 26, col, word)
	return 28
}
