package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/op/clip"
	"gioui.org/widget"

	"github.com/argentumseven/gigaputty/internal/app"
)

// editorMenu is the menu of a text field.
func (c canvas) editorMenu(e *widget.Editor) {
	tag := fieldMenu{e}
	for {
		ev, ok := c.gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press})
		if !ok {
			break
		}
		p := ev.(pointer.Event)
		if !p.Buttons.Contain(pointer.ButtonSecondary) {
			continue
		}
		at := c.ox + c.dp(p.Position.X)
		y := c.oy + c.dp(p.Position.Y)
		c.later(func() {
			c.anchor.Min.X, c.anchor.Min.Y = at, y
			c.anchor.Max = c.anchor.Min
			u := c.UI
			picked := e.SelectedText()
			hidden := e.Mask != 0
			pop := u.openMenu(
				entry{name: "Cut", off: picked == "" || hidden || e.ReadOnly, run: func() { u.clipWrite = picked; e.Insert("") }},
				entry{name: "Copy", icon: "copy", off: picked == "" || hidden, run: func() { u.clipWrite = picked }},
				entry{name: "Paste", icon: "note", off: e.ReadOnly, run: func() {
					u.read(func(s string) {
						if e.SingleLine {
							s = strings.TrimRight(s, "\r\n")
							if strings.ContainsAny(s, "\r\n") {
								s = strings.Join(strings.Fields(s), " ")
							}
						}
						e.Insert(s)
					})
				}},
				ruleLine,
				entry{name: "Select everything", off: e.Len() == 0, run: func() { e.SetCaret(e.Len(), 0) }},
			)
			pop.back = e
		})
	}
	defer clip.Rect{Max: c.gtx.Constraints.Max}.Push(c.gtx.Ops).Pop()
	defer pointer.PassOp{}.Push(c.gtx.Ops).Pop()
	event.Op(c.gtx.Ops, tag)
}

type pathKind int

const (
	pathFile pathKind = iota
	pathDir
	pathSave
)

// path is a field for a file or folder, with a window to look for it.
func (f *form) path(label string, p *string, title string, kind pathKind, more ...opt) {
	o := opt{mono: true}
	if len(more) > 0 {
		o = more[0]
		o.mono = true
	}
	const bw = 82
	y := f.named(label, 31)
	b := f.bind(p, false, o)
	f.field(b.ed, f.x, y, f.w-bw-8, 31, o)
	before := *p
	f.sync(b, p)
	if o.done != nil && f.k.blurred(b, f.gtx.Focused(b.ed), before) {
		v := *p
		f.later(func() { o.done(v) })
	}
	f.press(btn{name: "Browse…", fn: func() {
		f.picker(title, *p, kind == pathDir, false, kind == pathSave, func(list []string) {
			if len(list) > 0 {
				*p = list[0]
				if o.done != nil {
					o.done(*p)
				}
			}
		})
	}}, f.x+f.w-bw, y, bw, 31)
}

// place1 is a folder that people look for files in.
type place1 struct{ name, icon, path string }

func places1() []place1 {
	home, err := os.UserHomeDir()
	var out []place1
	add := func(name, icon, p string) {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, place1{name, icon, p})
		}
	}
	if err == nil {
		add("Home", "folder", home)
		for _, n := range []string{"Desktop", "Documents", "Downloads"} {
			add(n, "folder", filepath.Join(home, n))
		}
	}
	if runtime.GOOS == "windows" {
		out = append(out, place1{"This computer", "server", `\`})
	} else {
		add("Computer", "server", "/")
		add("Drives", "server", firstIf(runtime.GOOS == "darwin", "/Volumes", "/media"))
	}
	return out
}

// picker looks for a file or folder. The window uses it, and so do parts of
// the program that ask for a file. A picker that is closed must unblock its
// caller exactly once.
func (u *UI) picker(title, initial string, dirs, many, save bool, accept func([]string)) *dialog {
	// The sign-in screen also browses for portable profiles. These local
	// filesystem operations don't need an unlocked backend.
	local := u.a
	if local == nil {
		local = &app.App{}
	}
	return u.filePicker(local, title, initial, dirs, many, save, false, accept)
}

func (u *UI) filePicker(local *app.App, title, initial string, dirs, many, save, readOnly bool, accept func([]string)) *dialog {
	d := u.show(title)
	d.width = 780
	answered := false
	reply := func(list []string) {
		if !answered {
			answered = true
			accept(list)
		}
	}
	d.cancel = func() { reply(nil) }
	dir, name := initial, ""
	if !dirs && initial != "" {
		dir, name = filepath.Split(initial)
	}
	if dir != "" {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			dir = ""
		}
	}
	if dir == "" {
		dir = u.lastDir
	}
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	var l app.Listing
	var trouble, shown string
	var picked []string
	hidden, request := false, 0
	places := places1()
	var visit func(string)
	visit = func(to string) {
		request++
		seq := request
		go func() {
			got, err := local.ListLocal(to)
			u.post(func() {
				if seq != request {
					return
				}
				if err != nil {
					trouble = sentence(err.Error())
					return
				}
				if readOnly && !save && shown != "" && shown != got.Path {
					name = ""
				}
				trouble, l, shown, dir, picked = "", got, got.Path, got.Path, nil
				d.k.scroll("t:files").top()
			})
		}()
	}
	visit(dir)
	// typed goes to a folder, or takes the file that was named.
	typed := func() {
		at := strings.TrimSpace(dir)
		if fi, err := os.Stat(at); err == nil && !fi.IsDir() && !dirs && filepath.IsAbs(at) {
			name, picked = at, nil
			dir = shown
			u.submit(d)
			return
		}
		if dirs && at == shown {
			u.submit(d)
			return
		}
		visit(at)
	}
	full := func(name string) string { return local.JoinLocal(l.Path, name) }
	choose := func(e app.Entry) {
		if many {
			if i := slices.Index(picked, e.Name); i >= 0 {
				picked = slices.Delete(picked, i, i+1)
			} else if readOnly && len(picked) == 2 {
				u.toast("Two files selected. Click one again to remove it.")
				return
			} else {
				picked = append(picked, e.Name)
			}
			name = strings.Join(picked, ", ")
			return
		}
		name = e.Name
	}
	d.body = func(f *form) {
		if save && readOnly {
			f.warns("This creates an unencrypted text file. Check for credentials and other sensitive output before saving.")
		}
		y := f.next(31)
		f.press(btn{icon: "chevu", tip: "The folder above this one", off: l.Parent == l.Path || shown == "", fn: func() { visit(l.Parent) }}, f.x, y, 31, 31)
		b := f.bind(&dir, false, opt{mono: true})
		f.field(b.ed, f.x+39, y, f.w-39-120, 31, opt{mono: true, submit: typed})
		f.sync(b, &dir)
		if strings.TrimSpace(dir) != shown {
			f.press(btn{name: "Go there", pri: true, fn: typed}, f.x+f.w-112, y, 112, 31)
		} else if !readOnly {
			f.press(btn{name: "New folder…", fn: func() {
				u.askText("New folder", "Name", "", func(v string) {
					if v == "" {
						return
					}
					at := full(v)
					fetch(u, func() (string, error) { return at, local.MakeLocalDir(at) }, visit)
				})
			}}, f.x+f.w-112, y, 112, 31)
		}
		if trouble != "" {
			f.fails(trouble)
		}
		var rows []app.Entry
		for _, e := range l.Entries {
			if (dirs && !e.Dir) || !hidden && strings.HasPrefix(e.Name, ".") {
				continue
			}
			rows = append(rows, e)
		}
		const side = 132
		h := max(200, min(380, f.room-330))
		wide := f.w > 480
		start := f.y + f.gap
		if wide {
			for i, p := range places {
				y := start + i*30
				on := p.path == shown
				if f.hit(f.id("place"), f.x, y, side-14, 28, p.path, func() { visit(p.path) }) || on {
					f.canvas.box(f.x, y, side-14, 28, min(f.radius, 6), firstInk(on, f.active, f.hover))
				}
				f.icon(p.icon, f.x+9, y+7, 14, f.sub)
				f.text1(f.x+31, y, side-48, 28, f.fg, p.name)
			}
			f.x, f.w = f.x+side, f.w-side
		}
		none := "Nothing in here."
		if dirs { // the files are left out of the list
			n := 0
			for _, e := range l.Entries {
				n += firstInt(e.Dir, 0, 1)
			}
			none = "No folders in here" + firstIf(n > 0, ", but "+plural(n, "one file", "files"), "") + "."
		}
		t := table{height: h, rowH: 28, fill: true, first: func(i int) bool { return rows[i].Dir }, none: none, click: func(i int) {
			if !rows[i].Dir {
				choose(rows[i])
			}
		}, double: func(i int) {
			if rows[i].Dir {
				visit(full(rows[i].Name))
				return
			}
			if !many {
				name = rows[i].Name
				u.submit(d)
			}
		}, selected: func(i int) bool {
			return !rows[i].Dir && (rows[i].Name == name || slices.Contains(picked, rows[i].Name))
		}}
		if dirs {
			t.click = nil
		}
		f.table("files", len(rows), t,
			col{name: "Name", w: 120, fr: 1, draw: func(c canvas, i, w int) {
				c.icon(firstIf(rows[i].Dir, "folder", "note"), 0, 7, 14, c.sub)
				c.text(22, 0, w-22, 28, c.fg, rows[i].Name)
			}, by: byText(func(i int) string { return rows[i].Name })},
			col{name: "Size", w: 68, num: true, dim: true, text: func(i int) string {
				if rows[i].Dir {
					return ""
				}
				return size(rows[i].Size)
			}, by: byNumber(func(i int) int64 { return rows[i].Size })},
			col{name: "Changed", w: 96, dim: true, text: func(i int) string { return since(rows[i].Time) }, by: byNumber(func(i int) int64 { return rows[i].Time })})
		if wide {
			f.x, f.w = f.x-side, f.w+side
		}
		if readOnly && many && len(picked) > 0 {
			// Show the comparison order explicitly, including names with commas.
			y := f.next(48)
			for i, role := range sideNames {
				line := y + 24*i
				f.small(f.x, line, 100, 24, f.sub, role)
				s := "Choose a second file here or after opening the baseline."
				if i < len(picked) {
					s = picked[i]
				}
				f.text1(f.x+104, line, f.w-208, 24, f.fg, s)
			}
			if len(picked) == 2 {
				f.press(btn{name: "Swap", fn: func() {
					picked[0], picked[1] = picked[1], picked[0]
					name = strings.Join(picked, ", ")
				}}, f.x+f.w-92, y+8, 92, 31)
			}
		} else if !dirs {
			f.text(firstIf(many, "Files", "File name"), &name, opt{focus: true})
		}
		f.toggle("Show hidden files", &hidden)
	}
	d.ok(firstIf(save, "Save", firstIf(dirs, "Choose this folder", firstIf(strings.HasPrefix(title, "Send "), "Send", "Open"))), func() error {
		at := strings.TrimSpace(dir)
		var list []string
		switch {
		case dirs:
			list = []string{at}
		case len(picked) > 0 && name == strings.Join(picked, ", "):
			for _, n := range picked {
				list = append(list, full(n))
			}
		default:
			n := strings.TrimSpace(name)
			if n == "" {
				return errors.New(firstIf(save, "Enter a file name", "Choose a file"))
			}
			if !filepath.IsAbs(n) {
				n = filepath.Join(at, n)
			}
			list = []string{n}
		}
		for _, p := range list {
			fi, err := os.Stat(p)
			switch {
			case err != nil && save && os.IsNotExist(err):
				if up, err := os.Stat(filepath.Dir(p)); err != nil || !up.IsDir() {
					return errors.New("There is no folder " + filepath.Dir(p))
				}
			case err != nil && os.IsNotExist(err):
				return errors.New("There is no " + firstIf(dirs, "folder ", "file ") + p)
			case err != nil:
				return err
			case fi.IsDir() && !dirs:
				d.stay = true
				u.later(func() { d.stay = false; name = ""; visit(p) })
				return nil
			case !fi.IsDir() && dirs:
				return errors.New("This is a file, not a folder")
			case save && readOnly:
				return errors.New("choose a new name. Existing files are never replaced")
			case save:
				d.stay = true
				u.confirmDanger("Replace "+filepath.Base(p)+"?", "A file with this name is there already. Its content will be lost.", "Replace", func() {
					u.lastDir = filepath.Dir(p)
					u.finish(d)
					reply(list)
				})
				return nil
			}
		}
		u.lastDir = at
		reply(list)
		return nil
	})
	return d
}

func firstInk(ok bool, a, b ink) ink {
	if ok {
		return a
	}
	return b
}

// keysOnly reads key presses for something that has the keyboard, also Tab.
func keysOnly(c canvas, tag event.Tag, fn func(key.Event)) {
	keysOf(c, tag, fn, key.Filter{Focus: tag, Name: key.NameTab, Optional: mods})
}

// keysOf leaves Tab, unless a filter asks for it: it goes to the next control.
func keysOf(c canvas, tag event.Tag, fn func(key.Event), more ...event.Filter) {
	filters := append(more, key.FocusFilter{Target: tag}, key.Filter{Focus: tag, Optional: mods})
	for {
		e, ok := c.gtx.Event(filters...)
		if !ok {
			return
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			c.typing()
			fn(k)
		}
	}
}
