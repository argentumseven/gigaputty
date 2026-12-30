package desktop

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gioui.org/font"
	"gioui.org/io/key"
	"gioui.org/widget"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// The script folder: a list, a plain editor, what scripts print, and what they
// can call.

var scriptStarts = map[string]string{
	"js": "// What this script does\nconst out = term.run('show version');\nprint(out);\n",
	"py": "# What this script does\nout = term.run(\"show version\")\nprint(out)\n",
}

type call struct{ code, about string }

// scriptCalls are the names in JavaScript with their arguments. Python uses the
// same names with underscores.
var scriptCalls = []struct {
	group string
	list  []call
}{
	{"Terminal", []call{
		{"term.run(command)", "Waits for a command prompt, runs the command and returns its output"}, {"term.sendLine(text)", "Types text and Enter"}, {"term.send(text)", "Types text"},
		{"term.waitFor(pattern, seconds)", "Waits for output. Gives text, groups and before, or nothing when time runs out"},
		{"term.waitIdle(quiet, seconds)", "Waits until no more output comes"}, {"term.tail(lines)", "The last lines on screen"}, {"term.line()", "The line with the prompt"},
		{"term.macro(text)", "Runs text as a button would"}, {"term.sendBreak()", "Sends a break"},
	}},
	{"Sessions", []call{{"session.info()", "Name, host, tags and state of this session"}, {"session.list()", "All saved sessions"}, {"session.open(name)", "Goes on in another session"}, {"session.close()", "Disconnects"}}},
	{"Questions", []call{{"ui.ask(label, value)", "Asks for text"}, {"ui.password(label)", "Asks without showing it"}, {"ui.choose(label, choices)", "Offers a list"}, {"ui.confirm(text)", "Yes or no"}, {"ui.notify(text)", "Shows a message"}, {"ui.openFile(title)", "Asks for a file"}, {"ui.saveFile(title, name)", "Asks where to save"}}},
	{"Files", []call{{"fs.read(path)", "Text of a file"}, {"fs.write(path, text)", "Writes a file"}, {"fs.append(path, text)", "Adds to a file"}, {"fs.list(path)", "Names in a folder"}, {"fs.exists(path)", "Whether it is there"}}},
	{"Other", []call{{"print(text)", "Shows text under Output"}, {"sleep(seconds)", "Waits"}, {"args", "What was passed to the script"}}},
}

// snake is the name in Python.
func snake(s string) string {
	name, rest, _ := strings.Cut(s, "(")
	var b strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte('_')
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	if len(name) < len(s) {
		b.WriteString("(" + rest)
	}
	return b.String()
}

type scriptsWindow struct {
	u                       *UI
	list                    app.ScriptList
	read                    bool
	path, name, text, saved string
	was                     string // the name when it was opened
	args                    string
	seq                     int
	busy                    bool
}

func (s *scriptsWindow) dirty() bool { return s.name != "" && (s.text != s.saved || s.name != s.was) }
func (s *scriptsWindow) python() bool {
	return strings.EqualFold(filepath.Ext(s.name), ".py")
}

func (u *UI) scripts(path string) {
	s := &scriptsWindow{u: u}
	d := u.show("Scripts")
	d.width, d.big = 1560, true
	u.scriptsOpen = true
	d.closed = func() { u.scriptsOpen = false }
	d.unsaved = s.dirty
	d.leave = func() bool {
		if !s.dirty() {
			return true
		}
		s.guard(func() { u.finish(d) })
		return false
	}
	d.no = "Close"
	d.body = func(f *form) { s.draw(f, d) }
	s.again(func() {
		if path == "" && len(s.list.Files) > 0 {
			path = s.list.Files[0].Path
		}
		if path != "" {
			s.open(path)
		}
	})
}

func (s *scriptsWindow) again(then func()) {
	fetch(s.u, s.u.a.Scripts, func(l app.ScriptList) {
		s.list, s.read = l, true
		if then != nil {
			then()
		}
	})
}

// guard asks before changes are lost.
func (s *scriptsWindow) guard(fn func()) {
	if !s.dirty() {
		fn()
		return
	}
	s.u.confirmDanger("Discard the changes?", s.name+" has changes that are not saved.", "Discard", fn)
}

func (s *scriptsWindow) open(path string) {
	s.seq++
	seq := s.seq
	fetch(s.u, func() (string, error) { return s.u.a.ReadScript(path) }, func(text string) {
		if seq != s.seq {
			return
		}
		s.path, s.name = path, filepath.Base(path)
		for _, x := range s.list.Files {
			if x.Path == path {
				s.name = x.Name
			}
		}
		s.text = strings.ReplaceAll(text, "\r\n", "\n")
		s.saved, s.was = s.text, s.name
	})
}

func (s *scriptsWindow) fresh(kind string) {
	s.guard(func() {
		n := 1
		for slices.ContainsFunc(s.list.Files, func(x app.ScriptFile) bool { return x.Name == "script-"+digits(n)+"."+kind }) {
			n++
		}
		s.seq++
		s.path, s.name, s.text, s.saved, s.was = "", "script-"+digits(n)+"."+kind, scriptStarts[kind], "", ""
	})
}

func (s *scriptsWindow) remove(x app.ScriptFile) {
	if s.busy {
		return
	}
	msg := "Permanently delete " + x.Path + "? Buttons and triggers that use this script will stop working."
	if s.path == x.Path && s.dirty() {
		msg += " Unsaved edits will also be lost."
	}
	s.u.confirmDelete("Delete "+x.Name+"?", msg, func() error {
		return s.u.a.DeleteScript(x.Path)
	}, func() {
		s.seq++ // ignore any outstanding read of this file
		s.list.Files = slices.DeleteFunc(s.list.Files, func(v app.ScriptFile) bool { return v.Path == x.Path })
		if s.path == x.Path {
			s.path, s.name, s.text, s.saved, s.was, s.args = "", "", "", "", "", ""
			if len(s.list.Files) > 0 {
				s.open(s.list.Files[0].Path)
			}
		}
		s.again(nil)
	})
}

func (s *scriptsWindow) save(then func(path string)) {
	if s.busy {
		return
	}
	to := strings.TrimSpace(s.name)
	if s.path != "" && s.name == s.was {
		to = s.path
	}
	if to == "" {
		s.u.say("Give the script a name", true)
		return
	}
	if to != s.path && slices.ContainsFunc(s.list.Files, func(x app.ScriptFile) bool { return x.Name == to }) {
		s.u.say(to+" exists already", true)
		return
	}
	text, name := s.text, s.name
	s.busy = true
	fetchOr(s.u, func() (string, error) { return s.u.a.SaveScript(to, text) }, func(p string, err error) {
		s.busy = false
		if err != nil {
			s.u.problem(err)
			return
		}
		if s.name == name {
			s.path, s.saved, s.was = p, text, name
		}
		s.again(nil)
		if then != nil {
			then(p)
		}
	})
}

var words = regexp.MustCompile(`"[^"]*"|\S+`)

func (u *UI) runScript(t *tab, gen int, path string, args []string) {
	id := t.info.ID
	u.task(func() error { return u.a.RunScriptAt(id, gen, path, args) })
}

func (s *scriptsWindow) run() {
	t := s.u.current()
	if why := s.why(); why != "" {
		s.u.say(why, true)
		return
	}
	gen := t.info.Generation
	args := words.FindAllString(s.args, -1)
	for i, a := range args {
		if len(a) > 1 && a[0] == '"' && a[len(a)-1] == '"' {
			args[i] = a[1 : len(a)-1]
		}
	}
	start := func(p string) { s.u.runScript(t, gen, p, args) }
	if s.dirty() || s.path == "" {
		s.save(start)
		return
	}
	start(s.path)
}

func (s *scriptsWindow) why() string {
	t := s.u.current()
	switch {
	case s.busy:
		return "Waiting for the script file"
	case t == nil || t.blank:
		return "Open a session first. A script runs on one"
	case t.info.State != "open" || model.FilesOnly(t.info.Session.Protocol):
		return t.title() + " has no open terminal"
	case s.name == "":
		return "Choose a script first"
	}
	return ""
}

func (s *scriptsWindow) draw(f *form, d *dialog) {
	f.profileWarning("Scripts are")
	target := s.name
	if s.path != "" && s.name == s.was {
		target = s.path
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(s.list.Dir, target)
	}
	rel, err := filepath.Rel(filepath.Join(s.u.state.Dir, "scripts"), target)
	if s.u.profileKey != nil && (err != nil || !filepath.IsLocal(rel)) {
		f.warns("Scripts saved outside the profile’s scripts folder are plain text.")
	}
	u := s.u
	d.left = nil
	for _, x := range s.list.Files {
		if s.path == x.Path {
			d.left = append(d.left, btn{name: "Delete script…", icon: "trash", off: s.busy, fn: func() { s.remove(x) }})
			break
		}
	}
	for _, j := range u.running() {
		if j.Kind == "script" {
			d.left = append(d.left, btn{name: "Stop " + j.Name, fn: func() { u.a.StopJob(j.ID) }})
		}
	}
	d.foot = []btn{
		{name: "Save", off: s.busy || !s.dirty(), tip: shortcut("Ctrl+S"), fn: func() { s.save(nil) }},
		{name: "Run on " + firstTitle(u.current()), icon: "chevr", pri: true, why: s.why(), fn: s.run},
	}
	h := f.rest(260)
	y := f.next(h)
	const side = 218
	calls := 300
	if f.w < 940 {
		calls = 0
	}
	f.area1(f.x, y, side, h, func(c canvas) { s.files(c, f.k, side, h) })
	mid := f.w - side - 14
	if calls > 0 {
		mid -= calls + 14
		f.area1(f.x+f.w-calls, y, calls, h, func(c canvas) { s.calls(c, f.k, calls, h) })
	}
	x := f.x + side + 14
	low := max(110, h*30/100)
	high := h - low - 12
	if s.name == "" {
		f.outline(x, y, mid, high, min(f.radius, 7), f.base, f.border)
		say := firstIf(s.read, "Choose a script, or make a new one.", "Reading…")
		f.small(x+(mid-f.textW(say))/2, y+high/2-10, mid, 20, f.sub, say)
	} else {
		nw := min(230, mid*45/100)
		b := f.bind(&s.name, false, opt{})
		f.field(b.ed, x, y, nw, 31, opt{hint: "File name"})
		f.sync(b, &s.name)
		b = f.bind(&s.args, false, opt{})
		f.field(b.ed, x+nw+10, y, mid-nw-10, 31, opt{hint: "Arguments, optional"})
		f.sync(b, &s.args)
		e := f.bind(&s.text, true, opt{focus: true})
		f.indents(e.ed, firstIf(s.python(), "    ", "  "))
		for {
			ev, ok := f.gtx.Event(key.Filter{Focus: e.ed, Name: "S", Required: key.ModShortcut})
			if !ok {
				break
			}
			if k, ok := ev.(key.Event); ok && k.State == key.Press && s.dirty() {
				f.later(func() { s.save(nil) })
			}
		}
		f.field(e.ed, x, y+41, mid, high-41, opt{mono: true})
		f.sync(e, &s.text)
	}
	y += high + 12
	f.outline(x, y, mid, low, min(f.radius, 7), f.base, f.border)
	f.label(x+12, y, mid, 32, 13, f.fg, "Output", font.Medium)
	if j := u.lastScript; j.ID != "" {
		state := first(j.Result, capital(j.State))
		if j.State == "running" {
			state = "Running…"
		}
		if j.Error != "" {
			state = j.Error
		}
		right := firstInt(len(u.prints) > 0, 132, 12)
		f.small(x+72, y, max(0, mid-72-right), 32, firstInk(j.Error != "", f.warn, f.sub), state+" · "+j.Name)
	}
	if len(u.prints) > 0 {
		f.press(btn{name: "Copy", fn: func() { u.copy(strings.Join(u.prints, "\n")) }}, x+mid-122, y+5, 54, 24)
		f.press(btn{name: "Clear", fn: func() {
			u.prints = nil
			if u.lastScript.State != "running" {
				u.lastScript = job{}
			}
		}}, x+mid-62, y+5, 54, 24)
		f.console(f.k, "prints", x+1, y+34, mid-2, low-35, u.prints, nil)
	} else {
		msg := "What scripts print appears here."
		switch j := u.lastScript; j.State {
		case "running":
			msg = "Waiting for output…"
		case "failed":
			msg = j.Error
		case "done":
			msg = first(j.Result, "Output cleared")
		}
		f.para(x+12, y+34, mid-24, 12, f.sub, msg, false)
	}
}

// indents lets Tab write blanks in a field for text.
func (f *form) indents(ed *widget.Editor, with string) {
	for {
		e, ok := f.gtx.Event(key.Filter{Focus: ed, Name: key.NameTab})
		if !ok {
			return
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			ed.Insert(with)
		}
	}
}

func (s *scriptsWindow) files(c canvas, k *keep, w, h int) {
	const foot = 80
	c.outline(0, 0, w, h, min(c.radius, 7), c.base, c.border)
	list := s.list.Files
	if len(list) == 0 && s.read {
		c.para(12, 12, w-24, 12, c.sub, "No scripts yet. They can be written in JavaScript, which is built in, or in Python, if it is installed.", false)
	}
	c.list(k.scroll("files"), 1, 1, w-2, h-foot-2, len(list), func(c canvas, i int) int {
		x := list[i]
		rh := firstInt(x.About != "", 46, 32)
		on := x.Path == s.path && s.path != ""
		if c.touch(k.id+"file"+x.Path, 5, 3, w-14, rh-3, x.Path, touch{click: func() {
			if !on {
				s.guard(func() { s.open(x.Path) })
			}
		}, menu: func() {
			c.openMenu(entry{name: "Copy the path", icon: "copy", run: func() { c.copy(x.Path) }},
				entry{name: "Delete script…", icon: "trash", danger: true, off: s.busy, run: func() { s.remove(x) }})
		}}) || on {
			c.box(5, 3, w-14, rh-3, min(c.radius, 6), firstInk(on, c.active, c.hover))
		}
		c.text(14, 5, w-32, firstInt(x.About != "", 21, 27), c.fg, x.Name)
		if x.About != "" {
			c.small(14, 24, w-32, 19, c.sub, x.About)
		}
		return rh
	})
	f := c.form(k, 10, h-foot+4, w-20)
	c.box(1, h-foot, w-2, 1, 0, c.border)
	f.gap = 6
	f.buttons(btn{name: "JavaScript", icon: "plus", tip: "New script in JavaScript", fn: func() { s.fresh("js") }}, btn{name: "Python", icon: "plus", tip: "New script in Python", fn: func() { s.fresh("py") }})
	f.buttons(btn{name: "Python and libraries…", fn: s.u.libraries})
}

func (s *scriptsWindow) calls(c canvas, k *keep, w, h int) {
	c.outline(0, 0, w, h, min(c.radius, 7), c.base, c.border)
	c.label(12, 0, w, 32, 13, c.fg, "What scripts can call", font.Medium)
	c.list(k.scroll("calls"), 1, 33, w-2, h-34, 1, func(c canvas, _ int) int {
		y := 0
		c.small(11, y, w-24, 18, c.sub, "Click one to put it into the script.")
		y += 28
		for _, g := range scriptCalls {
			if g.group == "Files" && s.python() {
				continue
			}
			c.label(11, y, w, 22, 12, c.sub, g.group, font.Medium)
			y += 23
			for _, x := range g.list {
				code := x.code
				if s.python() {
					code = snake(code)
				}
				_, th := c.measure(x.about, 12, false, w-34)
				var click func()
				if s.name != "" {
					click = func() {
						if b := k.eds[&s.text]; b != nil {
							b.ed.Insert(code)
							c.UI.focus = b.ed
						}
					}
				}
				if c.hit(k.id+"call"+code, 5, y, w-18, th+25, "", click) {
					c.box(5, y, w-18, th+25, min(c.radius, 6), c.hover)
				}
				c.mono(12, y+2, w-30, 19, c.fg, code)
				c.para(12, y+20, w-34, 12, c.sub, x.about, false)
				y += th + 28
			}
			y += 8
		}
		return y
	})
}

// printed keeps what scripts print, and says so while their window is closed.
func (u *UI) printed(script, text string) {
	had := len(u.prints)
	u.prints = addLines(u.prints, text, 2000)
	if had == 0 && !u.scriptsOpen {
		u.toast(script + " printed something. It is in the script window")
	}
}

// ---- Python and its libraries. They come from a folder of files, so a computer
// without a network works the same.

func (u *UI) libraries() {
	d := u.show("Python and its libraries")
	d.width = 720
	d.accept = "Done"
	var py *app.PythonInfo
	busy := "Looking for Python"
	locked := u.isOff("python") || u.isOff("libraries")
	var read func()
	work := func(what string, run func() error, done func()) {
		busy = what
		go func() {
			err := run()
			u.post(func() {
				busy = ""
				u.problem(err)
				if err == nil && done != nil {
					done()
				}
				read()
			})
		}()
	}
	read = func() {
		busy = "Looking for Python"
		go func() {
			p := u.a.Python()
			u.post(func() { busy, py = "", &p })
		}()
	}
	read()
	counted := func(n int) string { return many(n, "library", "libraries") }
	add := func() {
		u.picker("Choose the folder with the .whl files", "", true, false, false, func(p []string) {
			if len(p) == 0 {
				return
			}
			busy = "Reading the folder"
			fetchOr(u, func() (*app.LibraryPlan, error) { return u.a.PlanLibraries(p[0]) }, func(plan *app.LibraryPlan, err error) {
				busy = ""
				if err != nil {
					u.problem(err)
					return
				}
				if len(plan.Items) == 0 {
					u.toast("Everything in this folder is installed already")
					return
				}
				n := len(plan.Items)
				q := u.show(firstIf(n == 1, "Install this library?", "Install these "+digits(n)+" libraries?"))
				q.width = 720
				q.body = func(f *form) {
					f.note("Below each one is the SHA-256 hash of its file. Scripts that use a library run its code with your account.")
					f.librarySet(plan.Items, true, nil)
				}
				q.ok(firstIf(n == 1, "Install it", "Install all "+digits(n)), func() error {
					q.stay = true
					u.work(q, func() error { return u.a.InstallLibraries(plan.ID) }, func() {
						u.finish(q)
						u.toast(counted(n) + " installed")
						read()
					})
					return nil
				})
			})
		})
	}
	other := func() {
		u.picker("Choose the Python program", "", false, false, false, func(p []string) {
			if len(p) == 0 {
				return
			}
			use := func() {
				work("Changing Python", func() error {
					if len(py.Packages) == 0 {
						return nil
					}
					return u.a.ResetLibraries()
				}, func() {
					u.set(func(s *model.Settings) { s.PythonPath = p[0] })
					u.saveSettings()
				})
			}
			if len(py.Packages) == 0 {
				use()
				return
			}
			u.confirm("Use another Python?", "The added libraries belong to the Python that is used now and are removed. Add them again from their folder afterwards.", "Use it", use)
		})
	}
	d.body = func(f *form) {
		f.note("JavaScript is built in. Python scripts use the Python of this computer, and the libraries you add here from a folder. None of it needs a network.")
		if busy != "" {
			f.note(busy + "…")
		}
		if py != nil {
			b := btn{name: "Choose another…", off: busy != "", fn: other}
			bw := f.widthOf(b)
			y := f.next(31)
			if py.Problem != "" {
				f.y = max(f.y, y+f.para(f.x, y+6, f.w-bw-12, 13, f.warn, sentence(py.Problem)+".", false))
			} else {
				name := "Python " + py.Version
				nw := f.textW(name) + 14
				f.strong(f.x, y, nw, 31, f.fg, name)
				f.mono(f.x+nw, y, f.w-bw-12-nw, 31, f.sub, py.Path)
			}
			f.press(b, f.x+f.w-bw, y, bw, 31)
		}
		if locked {
			f.warns("The administrator of this computer has turned this off.")
		}
		if py == nil || py.Problem != "" || locked {
			return
		}
		if len(py.Packages) > 0 {
			f.librarySet(py.Packages, false, func(name string) {
				if busy == "" {
					work("Removing "+name, func() error { return u.a.RemoveLibraries([]string{name}) }, nil)
				}
			})
		}
		list := []btn{{name: "Add or update from a folder…", icon: "plus", off: busy != "", fn: add}}
		if len(py.Packages) > 0 {
			list = append(list, btn{name: "Remove all…", right: true, off: busy != "", fn: func() {
				u.confirmDanger("Remove all added libraries?", "This deletes "+py.Dir+". Python itself stays.", "Remove them", func() {
					work("Removing", u.a.ResetLibraries, nil)
				})
			}})
		}
		f.buttons(list...)
		if py.Fetch != "" {
			f.note("To fill such a folder, run this on any computer that has a connection, then bring the folder here. Replace NAME, for example with netmiko.")
			f.box(func(f *form) {
				f.w -= 70
				y := f.y
				f.code(py.Fetch)
				f.press(btn{name: "Copy", fn: func() { u.copy(py.Fetch) }}, f.x+f.w+8, y-2, 62, 27)
			})
		}
	}
}

// librarySet lists libraries, those that are installed or are about to be.
func (f *form) librarySet(list []app.Library, planned bool, remove func(string)) {
	rowH := firstInt(planned, 50, 32)
	h := min(len(list)*rowH+2, 320)
	y := f.next(h)
	f.outline(f.x, y, f.w, h, min(f.radius, 7), f.base, f.border)
	w := f.w - 2
	f.canvas.list(f.k.scroll("libs"), f.x+1, y+1, w, h-2, len(list), func(c canvas, i int) int {
		l := list[i]
		right := w - 12
		if !planned {
			if l.Wanted && remove != nil {
				c.tool(f.id("rm"+l.Name), right-22, 5, 22, "x", "Remove "+l.Name, false, func() { remove(l.Name) })
			}
			right -= 32
		}
		v := l.Version
		if l.Was != "" {
			v = l.Was + " to " + v
		}
		vw, _ := c.measure(v, 12, true, 0)
		c.mono(right-vw, 0, vw+4, 32, c.fg, v)
		nw, _ := c.measure(l.Name, 13, false, 0)
		c.strong(11, 0, nw+8, 32, c.fg, l.Name)
		about := l.Summary
		if !l.Wanted {
			if l.Name == "pip" {
				about = "installs the others"
			} else if len(l.NeededBy) > 0 {
				about = "needed by " + strings.Join(l.NeededBy, ", ")
			}
		}
		c.small(11+nw+16, 1, right-vw-nw-40, 31, c.sub, about)
		if planned {
			c.mono(11, 27, w-22, 16, c.sub, l.Hash)
		}
		if i < len(list)-1 {
			c.box(0, rowH-1, w, 1, 0, blend(c.base, c.border, .7))
		}
		return rowH
	})
}
