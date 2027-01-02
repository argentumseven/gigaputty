package desktop

import (
	"image"
	"image/color"
	"math"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
)

type tab struct {
	ui                              *UI
	info                            app.TabInfo
	coloring                        *model.HighlightOptions // chosen, and not stored yet
	blank                           bool                    // an empty tile
	launch                          *launcher
	alert                           bool // something happened that is worth a look
	seq                             int  // goes up with everything that comes in
	quiet                           bool // tell when nothing comes any more
	quietTimer                      *time.Timer
	silent                          time.Time // when that was told, until someone comes back
	clicks                          int
	auto                            int // lines to scroll while the mouse selects beyond the edge
	autoAt                          time.Time
	drag                            image.Point
	submitted, sinceConnect         int // monotonically increasing command numbers
	marks                           []commandMark
	as                              []pointed.Turn // of the last mark
	away                            int            // how many shells deep off the server
	promptAt                        int            // its line
	kubeSet                         bool           // the shell leads to another cluster
	prompt                          string         // behind which something is being typed
	named, told                     string         // the title and the folder that a shell has set since the last command
	home                            shellPlace     // of the first command, which the connection leads to
	settled                         bool
	menuAt                          image.Point // where the right button was pressed
	flash                           time.Time
	find                            *find
	sought                          string // what was searched last
	hover                           bool
	lastAt                          f32.Point // of the mouse
	vt                              *screen
	cols, rows                      int
	started, unread, bracket, mouse bool
	order                           int // in the bar above the tiles
	files                           *filesState
	played                          bool      // shows a recording or a text, and is connected to nothing
	paper                           bool      // a text, so there is no cursor
	keysTo                          event.Tag // gets the keyboard when this is clicked
	selected, selecting             bool
	from, to                        image.Point
	scroll                          float32
	side                            scroll // its bar
	lastClick, blinkStart           time.Time
	lastPoint                       image.Point
	bar                             string
	page                            int
	zoom                            int
	scheme                          *scheme
	coming                          *sheet // rules that replace those of scheme once they are ready
	stale                           bool
	painted                         rowCache
	view                            []viewRow
	lines                           []string
	raw                             strings.Builder
	firstText                       time.Time
	ended                           time.Time // when the last connection was lost
	shown, cursorSet                bool
}

func (t *tab) title() string {
	s := t.info.Session
	return first(s.Name, s.Host, s.Serial.Device, s.Local.Command, "Local shell")
}

// online tells whether there is somebody to type to.
func (t *tab) online() bool {
	return t.info.State == "open" && !model.FilesOnly(t.info.Session.Protocol) && !t.info.Session.Kube.View()
}

func (t *tab) stop() {
	if t.quietTimer != nil {
		t.quietTimer.Stop()
	}
	if t.vt != nil {
		t.vt.Close()
	}
}

func (t *tab) reset(info app.TabInfo) {
	t.stop()
	t.seq++
	t.restyle()
	t.firstText, t.shown, t.cursorSet = time.Time{}, false, false
	t.blinkStart = time.Time{}
	t.marks = nil
	t.named, t.told, t.home, t.settled, t.as, t.away, t.prompt = "", "", shellPlace{}, false, nil, 0, ""
	t.sinceConnect = t.submitted
	v := newScreen(max(2, t.cols), max(2, t.rows), min(100000, info.Terminal.Scrollback))
	t.vt = v
	t.bracket, t.mouse, t.selected = false, false, false
	mode := func(m ansi.Mode, on bool) {
		switch m {
		case ansi.ModeBracketedPaste:
			t.bracket = on
		case ansi.ModeMouseX10, ansi.ModeMouseNormal, ansi.ModeMouseButtonEvent, ansi.ModeMouseAnyEvent:
			t.mouse = on
		}
	}
	// Never give an untrusted remote terminal access to the OS clipboard.
	v.SetCallbacks(cvt.Callbacks{
		EnableMode: func(m ansi.Mode) { mode(m, true) }, DisableMode: func(m ansi.Mode) { mode(m, false) },
		CursorStyle: func(cvt.CursorStyle, bool) { t.cursorSet = true },
		Bell:        t.bell,
		// They only help to find the files that a command has printed.
		Title:            func(s string) { t.named = firstIf(len(s) < 5000, s, "") },
		WorkingDirectory: func(s string) { t.told = firstIf(len(s) < 5000, s, "") },
	})
	if info.Generation < 1 {
		go drainReplies(v, nil, nil)
		return
	}
	// Keep the unbuffered emulator reply pipe draining even when the remote
	// peer stops reading. A new connection has its own writer and generation.
	u := t.ui
	out := make(chan string, 512)
	go drainReplies(v, out, func() {
		u.post(func() {
			if t.vt == v && t.online() {
				u.toast("Input stalled · disconnected " + t.title())
				go u.a.Disconnect(info.ID)
			}
		})
	})
	go func() {
		for data := range out {
			if err := u.a.InputAt(info.ID, info.Generation, data); err != nil {
				u.post(func() {
					if t.vt == v && t.online() {
						u.toast(err.Error())
					}
				})
			}
		}
	}()
}

// renew is reset for another connection. What the last one has shown stays, as
// it often tells why that ended.
func (t *tab) renew(info app.TabInfo) {
	old, marks := t.vt, t.marks
	news, other := !t.firstText.IsZero(), old.IsAltScreen()
	from, to, selected := t.from, t.to, t.selected
	old.leave()
	before := t.lineOf(0)
	t.reset(info)
	if !t.vt.carry(old) {
		return
	}
	if news {
		at := t.ended
		if at.IsZero() {
			at = time.Now()
		}
		text := "── Disconnected " + at.Format(time.DateTime) + " ──"
		t.vt.Write([]byte("\x1b[2m" + ansi.Truncate(text, t.vt.Width()-1, "") + "\x1b[0m\r\n"))
	}
	t.shown, t.marks = true, marks
	t.from, t.to, t.selected = from, to, selected
	t.scrolledBy(t.lineOf(0)-before, other)
}

func drainReplies(v *screen, out chan<- string, overflow func()) {
	var buf [16384]byte
	if out != nil {
		defer close(out)
	}
	drop := false
	for {
		n, err := v.Read(buf[:])
		if err != nil {
			return
		}
		if out == nil || drop {
			continue
		}
		select {
		case out <- string(buf[:n]):
		default:
			drop = true
			overflow()
		}
	}
}

func (t *tab) output(b []byte) {
	if t.info.Terminal.ImplicitCR == "on" {
		b = []byte(strings.ReplaceAll(string(b), "\n", "\r\n"))
	}
	alt, first := t.vt.IsAltScreen(), t.lineOf(0)
	t.vt.Write(b)
	t.scrolledBy(t.lineOf(0)-first, alt != t.vt.IsAltScreen())
	t.seq++
	if t.firstText.IsZero() {
		t.firstText = time.Now()
	}
}

// scrolledBy keeps the selection on its text while that moves up.
func (t *tab) scrolledBy(n int, other bool) {
	if !t.selected && !t.selecting {
		return
	}
	for _, p := range []*image.Point{&t.from, &t.to, &t.lastPoint, &t.drag} {
		p.Y -= n
	}
	if top := -t.vt.ScrollbackLen(); other || max(t.from.Y, t.to.Y) < top {
		t.selected, t.selecting, t.auto = false, false, 0
	} else if t.from.Y < top {
		t.from = image.Pt(0, top)
	} else if t.to.Y < top {
		t.to = image.Pt(0, top)
	}
}

func (t *tab) start() {
	if t.info.State == "connecting" || t.info.State == "open" {
		return
	}
	t.started = true
	t.ui.focus = t
	t.ui.problem(t.ui.a.Start(t.info.ID, max(2, t.cols), max(2, t.rows)))
}

// begin connects a session that is not on screen, without taking the keyboard.
func (t *tab) begin() {
	if t.started || t.info.State != "new" {
		return
	}
	t.started, t.cols, t.rows = true, 80, 24
	t.vt.Resize(t.cols, t.rows)
	t.ui.problem(t.ui.a.Start(t.info.ID, t.cols, t.rows))
}

func (t *tab) fit(cols, rows int) {
	if t.cols != cols || t.rows != rows {
		narrow, first := t.cols != cols, t.lineOf(0)
		var back []int
		if narrow {
			back = t.markDistances()
		}
		t.cols, t.rows = cols, rows
		t.vt.Resize(cols, rows)
		t.reflowMarks(back)
		t.scrolledBy(t.lineOf(0)-first, narrow)
		if t.info.State != "new" {
			t.ui.a.Resize(t.info.ID, cols, rows)
		}
	}
	if !t.started && t.info.State == "new" {
		t.start()
	}
}

func (t *tab) selection() string {
	if !t.selected {
		return ""
	}
	return t.vt.Text(t.from, t.to)
}

func (t *tab) all() string {
	return t.vt.Text(image.Pt(0, -t.vt.ScrollbackLen()), image.Pt(t.cols-1, t.rows-1))
}

func (t *tab) cell(col, row int) *uv.Cell {
	if row < 0 {
		return t.vt.ScrollbackCellAt(col, t.vt.ScrollbackLen()+row)
	}
	return t.vt.CellAt(col, row)
}

const mods = key.ModCtrl | key.ModShift | key.ModAlt | key.ModSuper | key.ModCommand

var codes = map[key.Name]rune{
	key.NameUpArrow: cvt.KeyUp, key.NameDownArrow: cvt.KeyDown, key.NameLeftArrow: cvt.KeyLeft, key.NameRightArrow: cvt.KeyRight,
	key.NameHome: cvt.KeyHome, key.NameEnd: cvt.KeyEnd, key.NamePageUp: cvt.KeyPgUp, key.NamePageDown: cvt.KeyPgDown,
	key.NameDeleteForward: cvt.KeyDelete, key.NameDeleteBackward: cvt.KeyBackspace, key.NameTab: cvt.KeyTab, key.NameEscape: cvt.KeyEscape,
	key.NameReturn: cvt.KeyEnter, key.NameEnter: cvt.KeyEnter,
	key.NameF1: cvt.KeyF1, key.NameF2: cvt.KeyF2, key.NameF3: cvt.KeyF3, key.NameF4: cvt.KeyF4, key.NameF5: cvt.KeyF5, key.NameF6: cvt.KeyF6,
	key.NameF7: cvt.KeyF7, key.NameF8: cvt.KeyF8, key.NameF9: cvt.KeyF9, key.NameF10: cvt.KeyF10, key.NameF11: cvt.KeyF11, key.NameF12: cvt.KeyF12,
}

func (t *tab) special(k key.Event) {
	code := codes[k.Name]
	if code == 0 {
		if k.Modifiers&(key.ModCtrl|key.ModAlt) == 0 || k.Modifiers.Contain(key.ModCtrl|key.ModAlt) {
			return
		}
		if k.Name == key.NameSpace {
			code = ' '
		} else if utf8.RuneCountInString(string(k.Name)) == 1 {
			code, _ = utf8.DecodeRuneInString(string(k.Name))
			code = unicode.ToLower(code)
		} else {
			return
		}
	}
	// A modifier key, or a printable key awaiting its EditEvent, has
	// not sent anything. In particular Ctrl+Shift must not cancel a copy.
	t.typed()
	if k.Modifiers == 0 {
		if code == cvt.KeyEnter {
			switch t.info.Terminal.EnterSends {
			case "lf":
				t.vt.SendText("\n")
				return
			case "crlf":
				t.vt.SendText("\r\n")
				return
			}
		}
		if code == cvt.KeyBackspace && t.info.Terminal.Backspace == "bs" {
			t.vt.SendText("\b")
			return
		}
	}
	var mod uv.KeyMod
	if k.Modifiers.Contain(key.ModCtrl) {
		mod |= cvt.ModCtrl
	}
	if k.Modifiers.Contain(key.ModAlt) {
		mod |= cvt.ModAlt
	}
	if k.Modifiers.Contain(key.ModShift) {
		mod |= cvt.ModShift
	}
	t.vt.SendKey(cvt.KeyPressEvent{Code: code, Mod: mod})
}

func (t *tab) keys(gtx layout.Context) {
	u := t.ui
	if t.played {
		t.paperKeys(gtx)
		return
	}
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: t}, key.Filter{Focus: t, Name: key.NameTab, Optional: mods}, key.Filter{Focus: t, Optional: mods})
		if !ok {
			break
		}
		if u.current() != t || u.top() != nil || u.comparing() && (u.focus == u.comparison || u.comparison.expanded || !u.comparison.docked) {
			continue
		}
		switch e := ev.(type) {
		case key.FocusEvent:
			if e.Focus {
				t.blinkStart = time.Time{}
				t.vt.Focus()
			} else {
				t.vt.Blur()
			}
		case key.EditEvent:
			u.typing()
			if strings.IndexFunc(e.Text, needsPasteCheck) >= 0 {
				u.pasteText(t, e.Text)
				continue
			}
			for _, to := range u.targets(t) {
				to.typed()
				to.vt.SendText(e.Text)
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			u.typing()
			if t.info.State == "closed" && (e.Name == key.NameEnter || e.Name == key.NameReturn) {
				t.start()
				continue
			}
			if e.Modifiers == key.ModShift {
				if e.Name == key.NamePageUp {
					t.vt.SetScrollOffset(t.vt.ScrollOffset() + t.rows - 1)
					continue
				}
				if e.Name == key.NamePageDown {
					t.vt.SetScrollOffset(t.vt.ScrollOffset() - t.rows + 1)
					continue
				}
			}
			if e.Name == key.NameEscape && len(u.cast) > 0 {
				u.cast = nil
				continue
			}
			if e.Modifiers.Contain(key.ModCommand) && key.ModCommand != key.ModCtrl {
				continue
			}
			if e.Name == key.NameEnter || e.Name == key.NameReturn {
				for _, to := range u.targets(t) {
					to.mark()
				}
			}
			for _, to := range u.targets(t) {
				to.special(e)
			}
		}
	}
}

func (t *tab) typed() {
	t.selected, t.silent = false, time.Time{}
	t.begins()
	t.vt.SetScrollOffset(0)
	t.blinkStart = time.Time{}
}

// The cursor blinks for a while after a key and then stays on. A window that
// nobody types into has nothing to draw then, which counts where there is no
// graphics chip, as on a remote desktop.
const (
	blinkInterval = 550 * time.Millisecond
	blinkFor      = 20 * blinkInterval
)

// Start a full visible period on focus or input, regardless of the wall
// clock phase. A continuous run of keystrokes keeps the cursor visible.
func (t *tab) cursorPhase(now time.Time) (visible bool, next time.Time) {
	if t.blinkStart.IsZero() || now.Before(t.blinkStart) {
		t.blinkStart = now
	}
	elapsed := now.Sub(t.blinkStart)
	if elapsed >= blinkFor {
		return true, time.Time{}
	}
	return elapsed/blinkInterval%2 == 0, now.Add(blinkInterval - elapsed%blinkInterval)
}

func allowHighlight(style uv.Style, overANSI bool) bool {
	return overANSI || (style.Fg == nil && style.Bg == nil && style.Underline == 0 && style.Attrs&(uv.AttrReverse|uv.AttrBold) == 0)
}

// pointers handles the mouse. corner is the place of the terminal in the window.
func (t *tab) pointers(gtx layout.Context, corner image.Point, cw, ch int) {
	u := t.ui
	at := func(e pointer.Event) image.Point {
		return image.Pt(max(0, min(t.cols-1, int(e.Position.X)/cw)), max(0, min(t.rows-1, int(e.Position.Y)/ch)))
	}
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Release | pointer.Drag | pointer.Scroll | pointer.Cancel | pointer.Move | pointer.Leave, ScrollY: pointer.ScrollRange{Min: -100000, Max: 100000}})
		if !ok {
			break
		}
		if u.top() != nil && !t.played {
			continue
		}
		e := ev.(pointer.Event)
		if u.pointed(e) {
			u.activeNow()
		}
		if e.Kind == pointer.Cancel {
			e.Position = t.lastAt
		}
		t.lastAt = e.Position
		p := at(e)
		u.mouse = corner.Add(image.Pt(int(gtx.Metric.PxToDp(int(e.Position.X))), int(gtx.Metric.PxToDp(int(e.Position.Y)))))
		if e.Kind == pointer.Move || e.Kind == pointer.Leave {
			// Links can be opened while Ctrl is held.
			t.hover = e.Kind == pointer.Move && e.Modifiers.Contain(key.ModShortcut) && t.linkAt(image.Pt(p.X, p.Y-t.vt.ScrollOffset())) != ""
			continue
		}
		if e.Kind == pointer.Press && t.played {
			var to event.Tag = t
			if t.keysTo != nil {
				to = t.keysTo
			}
			gtx.Execute(key.FocusCmd{Tag: to})
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				u.later(func() { u.paperMenu(t) })
				continue
			}
			if e.Buttons.Contain(pointer.ButtonTertiary) {
				continue
			}
		} else if e.Kind == pointer.Press {
			u.later(func() { u.selectTab(t) })
			gtx.Execute(key.FocusCmd{Tag: t})
		}
		// Programs that use the mouse get it, unless Shift or Ctrl is held.
		if t.mouse && t.online() && !e.Modifiers.Contain(key.ModShift) && !e.Modifiers.Contain(key.ModCtrl) && !t.selecting {
			btn := cvt.MouseLeft
			switch {
			case e.Buttons.Contain(pointer.ButtonSecondary):
				btn = cvt.MouseRight
			case e.Buttons.Contain(pointer.ButtonTertiary):
				btn = cvt.MouseMiddle
			}
			switch e.Kind {
			case pointer.Press:
				t.vt.SendMouse(cvt.MouseClick{X: p.X, Y: p.Y, Button: btn})
			case pointer.Release:
				t.vt.SendMouse(cvt.MouseRelease{X: p.X, Y: p.Y, Button: btn})
			case pointer.Drag:
				t.vt.SendMouse(cvt.MouseMotion{X: p.X, Y: p.Y, Button: btn})
			case pointer.Scroll:
				btn = cvt.MouseWheelUp
				if e.Scroll.Y > 0 {
					btn = cvt.MouseWheelDown
				}
				t.vt.SendMouse(cvt.MouseWheel{X: p.X, Y: p.Y, Button: btn})
			}
			continue
		}
		p.Y -= t.vt.ScrollOffset()
		switch e.Kind {
		case pointer.Scroll:
			if e.Modifiers.Contain(key.ModCtrl) && !t.played {
				if e.Scroll.Y != 0 {
					u.zoom(firstInt(e.Scroll.Y < 0, 1, -1))
				}
				continue
			}
			t.scroll += e.Scroll.Y / float32(ch)
			n := int(t.scroll)
			t.scroll -= float32(n)
			t.vt.SetScrollOffset(t.vt.ScrollOffset() - n)
		case pointer.Press:
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				t.menuAt = p
				mode := u.state.Settings.RightClick
				paste := mode == "paste" || mode == "paste-only"
				switch {
				case paste == e.Modifiers.Contain(key.ModCtrl):
					u.later(func() { u.terminalMenu(t) })
				case mode != "paste-only" && t.selected:
					u.copy(t.selection())
					t.selected = false
				default:
					u.later(func() { u.paste(t, false) })
				}
				continue
			}
			if e.Buttons.Contain(pointer.ButtonTertiary) {
				t.menuAt = p
				switch u.state.Settings.MiddleClick {
				case "menu":
					u.later(func() { u.terminalMenu(t) })
				case "paste":
					u.later(func() { u.paste(t, false) })
				}
				continue
			}
			if e.Modifiers.Contain(key.ModShortcut) {
				if l := t.linkAt(p); l != "" {
					u.openLink(t, l)
					continue
				}
			}
			if e.Modifiers.Contain(key.ModShift) && !t.mouse && (t.selected || t.lastPoint != (image.Point{})) {
				t.to, t.selected, t.selecting, t.clicks = p, true, true, 1
				continue
			}
			if p == t.lastPoint && time.Since(t.lastClick) < doubleClick {
				t.clicks = t.clicks%3 + 1
			} else {
				t.clicks = 1
			}
			t.from, t.to, t.selected, t.selecting = p, p, t.clicks > 1, true
			t.lastClick, t.lastPoint, t.drag = time.Now(), p, p
			t.widen()
		case pointer.Drag:
			if t.selecting {
				t.drag = p
				t.auto = 0
				if y := int(e.Position.Y); y < 0 {
					t.auto = -1 - min(8, -y/ch)
				} else if y > t.rows*ch {
					t.auto = 1 + min(8, (y-t.rows*ch)/ch)
				}
				if t.clicks == 1 && p == t.from && !t.selected {
					continue
				}
				t.to = p
				t.selected = true
				t.widen()
			}
		case pointer.Release:
			if t.selecting && t.selected && u.state.Settings.CopyOnSelect {
				u.copy(t.selection())
			}
			t.selecting, t.auto = false, 0
		case pointer.Cancel:
			t.selecting, t.auto = false, 0
		}
	}
	// The view goes on while the mouse is held beyond the edge.
	if t.selecting && t.auto != 0 {
		if gtx.Now.Sub(t.autoAt) >= 45*time.Millisecond {
			t.autoAt = gtx.Now
			t.vt.SetScrollOffset(t.vt.ScrollOffset() - t.auto)
			t.to = image.Pt(firstInt(t.auto < 0, 0, t.cols-1), firstInt(t.auto < 0, 0, t.rows-1)-t.vt.ScrollOffset())
			t.selected = true
			t.widen()
		}
		gtx.Execute(op.InvalidateCmd{At: t.autoAt.Add(45 * time.Millisecond)})
	}
}

// widen extends a selection to whole words after a double click, and to whole
// lines after a triple click.
func (t *tab) widen() {
	if t.clicks < 2 {
		return
	}
	first := t.lastPoint
	a, b := first, t.to
	if b.Y < a.Y || b.Y == a.Y && b.X < a.X {
		a, b = b, a
	}
	if t.clicks == 3 {
		for t.continues(a.Y-1, t.cols) && a.Y > -t.vt.ScrollbackLen() {
			a.Y--
		}
		for b.Y < t.rows-1 && t.continues(b.Y, t.cols) {
			b.Y++
		}
		t.from, t.to = image.Pt(0, a.Y), image.Pt(t.cols-1, b.Y)
		return
	}
	isWord := func(x, y int) bool {
		v := t.cell(x, y)
		return v != nil && (v.Width == 0 || strings.TrimSpace(v.Content) != "" && !strings.ContainsAny(v.Content, t.ui.state.Settings.WordChars))
	}
	if isWord(a.X, a.Y) {
		for a.X > 0 && isWord(a.X-1, a.Y) {
			a.X--
		}
	}
	if isWord(b.X, b.Y) {
		for b.X < t.cols-1 && isWord(b.X+1, b.Y) {
			b.X++
		}
	}
	t.from, t.to = a, b
}

var termColors = [2][16]uint32{
	{0x1c2126, 0xff7b72, 0x7ee787, 0xf2cc60, 0x79c0ff, 0xd2a8ff, 0x56d4dd, 0xc9d1d9, 0x6e7681, 0xffa198, 0xa5f0ac, 0xffe08a, 0xa5d6ff, 0xe2c5ff, 0x8eeaf0, 0xffffff},
	{0x24292e, 0xc0261c, 0x1a7f37, 0x8a5a00, 0x0550ae, 0x6639ba, 0x0b6e75, 0x57606a, 0x6e7781, 0xa40e26, 0x116329, 0x6b4500, 0x033d8b, 0x512a97, 0x064f55, 0x0d1117},
}

func (t *tab) themeName() string {
	name := t.info.Terminal.Theme
	if t.info.Session.Terminal.Theme == "" {
		switch t.ui.terminalMode {
		case "light", "dark":
			return "giga-" + t.ui.terminalMode
		}
		if (name == "" || name == "giga-dark") && t.ui.state.Settings.Appearance == "light" {
			return "giga-light"
		}
	}
	return name
}

func vtColor(col color.Color, other ink, palette *[16]ink) ink {
	if col == nil {
		return other
	}
	switch b := col.(type) {
	case ansi.BasicColor:
		if b < 16 {
			return palette[b]
		}
	case ansi.IndexedColor:
		if b < 16 {
			return palette[b]
		}
	}
	v := color.NRGBAModel.Convert(col).(ink)
	v.A = 255
	return v
}

// firstText is how long the first text of a connection may wait until it is
// known what kind of system it comes from.
const firstText = 250 * time.Millisecond

// waits reports whether the text of a new connection stays out of sight for a
// moment, so that it appears in its colors at once.
func (t *tab) waits(now time.Time) (until time.Time, ok bool) {
	if t.shown || t.firstText.IsZero() {
		return time.Time{}, false
	}
	until = t.firstText.Add(firstText)
	mode := t.colorMode()
	if t.info.Detected != "" || t.info.State != "open" || mode != "auto" || !now.Before(until) {
		t.shown = true
		return time.Time{}, false
	}
	return until, true
}

func (t *tab) grid(c canvas) grid {
	size := max(8, min(42, t.info.Terminal.FontSize+float64(t.zoom)))
	if t.info.Terminal.FontSize == 0 {
		size = max(8, min(42, 13+float64(t.zoom)))
	}
	c.letters.use(c.theme.Shaper)
	m := c.gtx.Metric
	pixels := float32(size) * m.PxPerSp
	if m.PxPerSp == 0 {
		pixels = float32(size)
	}
	family := typeface(first(t.info.Terminal.FontFamily, terminalFonts[0]))
	if family != monospace {
		family += ", " + monospace
	}
	return c.letters.grid(family, pixels, float32(max(t.info.Terminal.LineHeight, 1.1)), c.p(1))
}

func (c canvas) terminal(t *tab) {
	g := c.gtx
	size := t.grid(c)
	cw, ch := size.w, size.h
	cols, rows := max(2, g.Constraints.Max.X/cw), max(2, g.Constraints.Max.Y/ch)
	t.fit(cols, rows)
	t.vt.SetCellSize(cw, ch)
	event.Op(g.Ops, t)
	key.InputHintOp{Tag: t, Hint: key.HintAny}.Add(g.Ops)
	if t.hover {
		pointer.CursorPointer.Add(g.Ops)
	} else {
		pointer.CursorText.Add(g.Ops)
	}
	t.keys(g)
	t.pointers(g, image.Pt(c.ox, c.oy), cw, ch)
	bg, fg, mode := t.colors()
	palette := &c.ansi[mode]
	cursor := c.own.color("cur", mode, c.accent)
	cursorText := c.own.color("curt", mode, bg)
	sel, selectedText := rgb(0x264f6b), rgb(0xffffff)
	if mode == 1 {
		sel, selectedText = rgb(0xb9dcec), fg
	}
	sel = c.own.color("selb", mode, sel)
	paint.Fill(g.Ops, bg)
	if until, wait := t.waits(g.Now); wait {
		g.Execute(op.InvalidateCmd{At: until})
		return
	}
	v := t.vt
	pos := v.CursorPosition()
	offset := v.ScrollOffset()
	view := t.read(rows, cols)
	t.color(view, rows, cols, pos.Y)
	showCursor := (t.online() || t.played && !t.paper) && !v.CursorHidden() && offset == 0
	focused := c.current() == t && c.top() == nil && g.Focused(t)
	_, cast := c.cast[t.info.ID]
	style, blink := t.cursorStyle()
	if showCursor && focused && blink {
		var next time.Time
		showCursor, next = t.cursorPhase(g.Now)
		if !next.IsZero() {
			g.Execute(op.InvalidateCmd{At: next})
		}
	}
	block := showCursor && (focused || cast || t.played) && style == "block"
	lo, hi := t.from, t.to
	if lo.Y > hi.Y || lo.Y == hi.Y && lo.X > hi.X {
		lo, hi = hi, lo
	}
	var seek *regexp.Regexp
	foundBg, foundFg := c.own.color("find", mode, hex(findColor.side(mode), ink{})), fg
	if t.find != nil {
		if seek = t.find.re; t.onMatch() {
			sel, selectedText = c.accent, bg
			if contrast(fg, sel) > contrast(bg, sel) {
				selectedText = fg
			}
		}
		if contrast(bg, foundBg) > contrast(fg, foundBg) {
			foundFg = bg
		}
	}
	var hits [][]int
	t.painted.begin(size, bg, c.theme.Shaper)
	cells := make([]cellPaint, 0, cols)
	for r := range rows {
		line := &view[r]
		row := r - offset
		h := t.ui.typed
		located := h != nil && h.t == t && h.marked && !t.vt.IsAltScreen() && h.markRow == t.lineOf(row)
		cells = cells[:0]
		idx, at, spans := 0, line.at, line.spans
		if seek != nil && (r == 0 || line.at == 0) {
			hits = seek.FindAllStringIndex(line.text, -1)
		}
		hit := 0
		for _, cell := range line.cells {
			x, s := cell.x, cell.style
			f := face{vtColor(s.Fg, fg, palette), vtColor(s.Bg, bg, palette), s.Attrs&uv.AttrBold != 0, s.Attrs&uv.AttrItalic != 0, s.Underline != 0, s.Attrs&uv.AttrStrikethrough != 0}
			if s.Attrs&uv.AttrFaint != 0 {
				f.fg = blend(f.fg, bg, .4)
			}
			if s.Attrs&uv.AttrReverse != 0 {
				f.fg, f.bg = f.bg, f.fg
			}
			for idx < len(spans) && at >= spans[idx].end {
				idx++
			}
			if idx < len(spans) && spans[idx].start <= at && allowHighlight(s, c.state.Settings.OverANSI) {
				spans[idx].apply(&f, mode)
			}
			if located {
				f.bg = blend(f.bg, c.accent, .22)
			}
			for hit < len(hits) && at >= hits[hit][1] {
				hit++
			}
			if hit < len(hits) && hits[hit][0] <= at {
				f.bg, f.fg = foundBg, foundFg
			}
			at += len(cell.text)
			if t.selected && (row > lo.Y || row == lo.Y && x+cell.w > lo.X) && (row < hi.Y || row == hi.Y && x <= hi.X) {
				f.bg, f.fg = sel, selectedText
			}
			if block && pos.X >= x && pos.X < x+cell.w && row == pos.Y {
				f.bg, f.fg = cursor, cursorText
			}
			if s.Attrs&uv.AttrConceal != 0 {
				f.fg = f.bg
			}
			cells = append(cells, cellPaint{x, cell.w, cell.text, f})
		}
		at2 := op.Offset(image.Pt(0, r*ch)).Push(g.Ops)
		t.painted.row(&c.letters, cells).Add(g.Ops)
		at2.Pop()
	}
	t.painted.end()
	if showCursor && !block {
		x, y := pos.X*cw, pos.Y*ch
		thin := max(1, c.p(1))
		fill := func(r image.Rectangle) { paint.FillShape(g.Ops, cursor, clip.Rect(r).Op()) }
		switch {
		case !focused && !cast && !t.played:
			// A hollow box shows where another terminal has its cursor.
			fill(image.Rect(x, y, x+cw, y+thin))
			fill(image.Rect(x, y+ch-thin, x+cw, y+ch))
			fill(image.Rect(x, y, x+thin, y+ch))
			fill(image.Rect(x+cw-thin, y, x+cw, y+ch))
		case style == "underline":
			fill(image.Rect(x, y+ch-2*thin, x+cw, y+ch))
		default:
			fill(image.Rect(x, y, x+max(2, 2*thin), y+ch))
		}
	}
	if left := t.flash.Add(140 * time.Millisecond); g.Now.Before(left) {
		paint.Fill(g.Ops, ink{R: fg.R, G: fg.G, B: fg.B, A: 38})
		g.Execute(op.InvalidateCmd{At: left})
	}
}

// termBar is the scroll bar beside a terminal, with the lines in which something
// was found.
func (c canvas) termBar(t *tab, x, y, w, h int) {
	if t.vt == nil || t.vt.IsAltScreen() || t.vt.ScrollbackLen() == 0 || h < 40 {
		return
	}
	const line = 20 // so that small steps count
	s := &t.side
	past := t.vt.ScrollbackLen()
	at := past - t.vt.ScrollOffset()
	s.view, s.total, s.off = t.rows*line, (past+t.rows)*line, float32(at*line)
	c.area(x, y, w, h, func(c canvas) {
		c.scrollBar(s, w-1, h)
		if to := int(math.Round(float64(s.off) / line)); to != at {
			t.vt.SetScrollOffset(past - to)
			c.gtx.Execute(op.InvalidateCmd{})
		}
		bg, fg, mode := t.colors()
		c.panel, c.fg = bg, fg
		c.drawScrollBar(s, w-1, h)
		if t.find == nil {
			return
		}
		first, last := t.lineOf(-past), -9
		col := blend(c.own.color("find", mode, hex(findColor.side(mode), ink{})), c.warn, .6)
		for i, n := range t.find.lines {
			on := i == t.find.at
			p := (n - first) * (h - 3) / max(1, past+t.rows)
			if p < 0 || p == last && !on {
				continue
			}
			last = p
			if on {
				c.box(0, p-1, w, 4, 1, c.accent)
			} else {
				c.box(1, p, w-3, 2, 0, col)
			}
		}
	})
}

// cursorStyle is the one a program asked for, such as an editor, or that of the
// settings.
func (t *tab) cursorStyle() (style string, blink bool) {
	if t.cursorSet {
		s, blink := t.vt.CursorStyle()
		return [...]string{cvt.CursorBlock: "block", cvt.CursorUnderline: "underline", cvt.CursorBar: "bar"}[s], blink
	}
	return first(t.info.Terminal.CursorStyle, "block"), t.info.Terminal.CursorBlink == "on"
}

type viewCell struct {
	x, w  int
	text  string
	style uv.Style
}

// viewRow is a row of the screen. text is the whole line it belongs to, which
// may go over several rows, and at the place of the row in it.
type viewRow struct {
	cells []viewCell
	text  string
	at    int
	spans []span
}

func (t *tab) readRow(row, cols int, dst []viewCell) ([]viewCell, string) {
	t.raw.Reset()
	for x := 0; x < cols; x++ {
		cell := t.cell(x, row)
		if cell == nil {
			t.raw.WriteByte(' ')
			dst = append(dst, viewCell{x, 1, " ", uv.Style{}})
			continue
		}
		if cell.Width == 0 {
			continue
		}
		s := first(cell.Content, " ")
		dst = append(dst, viewCell{x, cell.Width, s, cell.Style})
		t.raw.WriteString(s)
	}
	return dst, t.raw.String()
}

// continues reports whether a row goes on in the next one.
func (t *tab) continues(row, cols int) bool {
	if row < -t.vt.ScrollbackLen() {
		return false
	}
	c := t.cell(cols-1, row)
	if c == nil || c.Width != 0 && strings.TrimSpace(c.Content) == "" {
		return false
	}
	return !strings.Contains(t.vt.Text(image.Pt(cols-1, row), image.Pt(0, row+1)), "\n")
}

// read collects what is in view, with the lines that go over several rows.
func (t *tab) read(rows, cols int) []viewRow {
	if len(t.view) != rows {
		t.view = make([]viewRow, rows)
	}
	offset := t.vt.ScrollOffset()
	view := t.view
	for r := range view {
		view[r].cells, view[r].text = t.readRow(r-offset, cols, view[r].cells[:0])
		view[r].at, view[r].spans = 0, nil
	}
	for r := 0; r < rows; {
		// The line may begin above the view.
		before := ""
		for up := -1; r == 0 && up > -8 && t.continues(up-offset, cols); up-- {
			_, s := t.readRow(up-offset, cols, nil)
			before = s + before
		}
		end := r + 1
		for end < rows && t.continues(end-1-offset, cols) {
			end++
		}
		text := before
		for i := r; i < end; i++ {
			view[i].at = len(text)
			text += view[i].text
		}
		text = strings.TrimRight(text, " ")
		for i := r; i < end; i++ {
			view[i].text = text
		}
		r = end
	}
	return view
}

// color finds the colors of everything in view.
func (t *tab) color(view []viewRow, rows, cols, cursor int) {
	t.pickScheme()
	s := t.scheme
	if s == nil {
		return
	}
	offset := t.vt.ScrollOffset()
	s.begin(rows, cols, offset, t.vt.IsAltScreen())
	t.lines = t.lines[:0]
	if offset == 0 && cursor >= 0 && cursor < rows {
		t.lines = append(t.lines, view[cursor].text)
	}
	for i := range view {
		t.lines = append(t.lines, view[i].text)
	}
	s.match(t.lines)
	for i := range view {
		view[i].spans = s.spans(i, view[i].text, i == cursor && offset == 0)
	}
}

func (t *tab) colors() (bg, fg ink, mode int) {
	name := t.themeName()
	bg, fg = terminalTheme(name)
	if strings.Contains(name, "light") {
		mode = 1
	}
	return t.ui.own.color("term", mode, bg), t.ui.own.color("tink", mode, fg), mode
}

func terminalTheme(theme string) (bg, fg ink) {
	switch theme {
	case "giga-light", "light":
		return rgb(0xfdfdfb), rgb(0x1a1d20)
	case "black":
		return rgb(0), rgb(0xffffff)
	case "solarized":
		return rgb(0x002b36), rgb(0x93a1a1)
	}
	return rgb(0x0b0d0f), rgb(0xe6e8ea)
}
