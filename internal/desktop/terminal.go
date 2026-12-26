package desktop

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/cvt"
	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

type tab struct {
	ui                              *UI
	info                            app.TabInfo
	vt                              *cvt.Emulator
	cols, rows                      int
	started, unread, bracket, mouse bool
	browsing                        bool
	selected, selecting             bool
	from, to                        image.Point
	scroll                          float32
	lastClick, blinkStart           time.Time
	awaitEcho, outputChanged        bool
	lastPoint                       image.Point
	bar                             string
	page                            int
	zoom                            int
	scheme                          *scheme
	search                          string
	match                           int
}

func (t *tab) title() string {
	s := t.info.Session
	return first(s.Name, s.Host, s.Serial.Device, s.Local.Command, "Local shell")
}

func (t *tab) online() bool {
	return t.info.State == "open" && !model.FilesOnly(t.info.Session.Protocol)
}

func (t *tab) stop() {
	if t.vt != nil {
		t.vt.Close()
	}
}

func (t *tab) reset(info app.TabInfo) {
	t.stop()
	t.browsing = false
	t.scheme = nil
	t.awaitEcho, t.outputChanged = false, false
	t.blinkStart = time.Time{}
	v := cvt.NewEmulator(max(2, t.cols), max(2, t.rows))
	t.vt = v
	t.bracket, t.mouse, t.selected = false, false, false
	v.SetScrollbackSize(min(100000, max(0, info.Terminal.Scrollback)))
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
		Bell: func() {
			if t.ui.state.Settings.BellStyle != "none" {
				t.ui.toast("Bell · " + t.title())
			}
		},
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

func drainReplies(v *cvt.Emulator, out chan<- string, overflow func()) {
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
	t.vt.Write(b)
	t.outputChanged = true
}

func (t *tab) start() {
	if t.info.State == "connecting" || t.info.State == "open" {
		return
	}
	t.started = true
	t.ui.focus = t
	t.ui.problem(t.ui.a.Start(t.info.ID, max(2, t.cols), max(2, t.rows)))
}

func (t *tab) fit(cols, rows int) {
	if t.cols != cols || t.rows != rows {
		t.cols, t.rows = cols, rows
		t.vt.Resize(cols, rows)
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

func (t *tab) find(s string) {
	all := t.vt.Search(regexp.MustCompile("(?i)" + regexp.QuoteMeta(s)))
	if len(all) == 0 {
		t.ui.toast("No matches")
		return
	}
	if t.search != s || t.match <= 0 || t.match >= len(all) {
		t.match = len(all)
	}
	t.match--
	t.search = s
	m := all[t.match]
	t.from, t.to = m.Start, m.End
	t.selected = true
	t.vt.SetScrollOffset(t.rows/2 - t.from.Y)
	t.ui.toast(fmt.Sprintf("Match %d of %d", t.match+1, len(all)))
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
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: t}, key.Filter{Focus: t, Name: key.NameTab, Optional: mods}, key.Filter{Focus: t, Optional: mods})
		if !ok {
			break
		}
		if u.current() != t || u.top() != nil {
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
			u.activeNow()
			if strings.IndexFunc(e.Text, unicode.IsControl) >= 0 {
				u.pasteText(t, e.Text)
				continue
			}
			for _, to := range u.targets(t, false) {
				to.typed()
				to.vt.SendText(e.Text)
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			u.activeNow()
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
			if e.Modifiers.Contain(key.ModCommand) {
				continue
			}
			for _, to := range u.targets(t, false) {
				to.special(e)
			}
		}
	}
}

func (t *tab) typed() {
	t.selected = false
	t.awaitEcho, t.outputChanged = true, false
	t.vt.SetScrollOffset(0)
	t.blinkStart = time.Time{}
}

const blinkInterval = 550 * time.Millisecond

// Start a full visible period on focus or input, regardless of the wall
// clock phase. A continuous run of keystrokes keeps the cursor visible.
func (t *tab) cursorPhase(now time.Time) (visible bool, next time.Time) {
	if t.blinkStart.IsZero() || now.Before(t.blinkStart) {
		t.blinkStart = now
	}
	elapsed := now.Sub(t.blinkStart)
	return elapsed/blinkInterval%2 == 0, now.Add(blinkInterval - elapsed%blinkInterval)
}

func allowHighlight(style uv.Style, overANSI bool) bool {
	return overANSI || (style.Fg == nil && style.Bg == nil && style.Underline == 0 && style.Attrs&(uv.AttrReverse|uv.AttrBold) == 0)
}

func (t *tab) pointers(gtx layout.Context, index, cw, ch int) {
	u := t.ui
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: t, Kinds: pointer.Press | pointer.Release | pointer.Drag | pointer.Scroll | pointer.Cancel, ScrollY: pointer.ScrollRange{Min: -100000, Max: 100000}})
		if !ok {
			break
		}
		if u.top() != nil {
			continue
		}
		e := ev.(pointer.Event)
		p := image.Pt(max(0, min(t.cols-1, int(e.Position.X)/cw)), max(0, min(t.rows-1, int(e.Position.Y)/ch)))
		u.activeNow()
		if e.Kind == pointer.Press {
			u.selectTab(index)
			gtx.Execute(key.FocusCmd{Tag: t})
		}
		if t.mouse && t.online() && !e.Modifiers.Contain(key.ModShift) {
			btn := cvt.MouseLeft
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				btn = cvt.MouseRight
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
			t.scroll += e.Scroll.Y / float32(ch)
			n := int(t.scroll)
			t.scroll -= float32(n)
			t.vt.SetScrollOffset(t.vt.ScrollOffset() - n)
		case pointer.Press:
			if e.Buttons.Contain(pointer.ButtonSecondary) {
				if u.state.Settings.RightClick == "paste" {
					u.paste(t)
				} else {
					u.terminalMenu(t)
				}
				continue
			}
			if e.Buttons.Contain(pointer.ButtonTertiary) {
				if u.state.Settings.MiddleClick == "paste" {
					u.paste(t)
				}
				continue
			}
			t.from, t.to, t.selected, t.selecting = p, p, false, true
			if p == t.lastPoint && time.Since(t.lastClick) < 400*time.Millisecond {
				isWord := func(x int) bool {
					v := t.cell(x, p.Y)
					return v != nil && strings.TrimSpace(v.Content) != "" && !strings.ContainsAny(v.Content, u.state.Settings.WordChars)
				}
				for t.from.X > 0 && isWord(t.from.X-1) {
					t.from.X--
				}
				for t.to.X < t.cols-1 && isWord(t.to.X+1) {
					t.to.X++
				}
				t.selected = true
			}
			t.lastClick, t.lastPoint = time.Now(), p
		case pointer.Drag:
			if t.selecting {
				t.to = p
				t.selected = true
			}
		case pointer.Release:
			if t.selecting && t.selected && u.state.Settings.CopyOnSelect {
				u.copy(t.selection())
			}
			t.selecting = false
		case pointer.Cancel:
			t.selecting = false
		}
	}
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

type face struct {
	fg, bg                     ink
	bold, italic, line, strike bool
}

func (c canvas) terminal(t *tab, index int) {
	g := c.gtx
	size := max(8, min(42, t.info.Terminal.FontSize+float64(t.zoom)))
	if size == 8 && t.info.Terminal.FontSize == 0 {
		size = 14
	}
	cw := max(4, g.Sp(unit.Sp(size*.6)))
	ch := max(cw+2, g.Sp(unit.Sp(size*max(t.info.Terminal.LineHeight, 1.1)*1.19)))
	cols, rows := max(2, g.Constraints.Max.X/cw), max(2, g.Constraints.Max.Y/ch)
	t.fit(cols, rows)
	t.vt.SetCellSize(cw, ch)
	event.Op(g.Ops, t)
	key.InputHintOp{Tag: t, Hint: key.HintAny}.Add(g.Ops)
	pointer.CursorText.Add(g.Ops)
	t.keys(g)
	t.pointers(g, index, cw, ch)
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
	if t.scheme == nil {
		t.loadScheme()
	}
	v := t.vt
	pos := v.CursorPosition()
	t.scheme.begin(rows, cols, v.ScrollOffset(), v.IsAltScreen())
	showCursor := c.current() == t && c.top() == nil && g.Focused(t) && t.online() && !v.CursorHidden() && v.ScrollOffset() == 0
	if showCursor && t.info.Terminal.CursorBlink == "on" {
		var next time.Time
		showCursor, next = t.cursorPhase(g.Now)
		g.Execute(op.InvalidateCmd{At: next})
	}
	lo, hi := t.from, t.to
	if lo.Y > hi.Y || lo.Y == hi.Y && lo.X > hi.X {
		lo, hi = hi, lo
	}
	type glyph struct {
		x, w    int
		content string
		style   uv.Style
	}
	line := make([]glyph, 0, cols)
	for r := 0; r < rows; r++ {
		row := r - v.ScrollOffset()
		line = line[:0]
		var raw strings.Builder
		for x := 0; x < cols; x++ {
			cell := t.cell(x, row)
			if cell == nil {
				raw.WriteByte(' ')
				line = append(line, glyph{x, 1, " ", uv.Style{}})
				continue
			}
			if cell.Width == 0 {
				continue
			}
			s := first(cell.Content, " ")
			line = append(line, glyph{x, cell.Width, s, cell.Style})
			raw.WriteString(s)
		}
		spans := t.scheme.lookup(r, strings.TrimRight(raw.String(), " "), row == pos.Y && v.ScrollOffset() == 0)
		start, end, idx, offset := 0, 0, 0, 0
		var style face
		var text strings.Builder
		flush := func() {
			if end > start {
				c.run(start*cw, r*ch, (end-start)*cw, ch, cw, text.String(), style, bg, t.info.Terminal.FontFamily)
			}
			text.Reset()
		}
		for _, cell := range line {
			x, s := cell.x, cell.style
			f := face{vtColor(s.Fg, fg, palette), vtColor(s.Bg, bg, palette), s.Attrs&uv.AttrBold != 0, s.Attrs&uv.AttrItalic != 0, s.Underline != 0, s.Attrs&uv.AttrStrikethrough != 0}
			if s.Attrs&uv.AttrFaint != 0 {
				f.fg = blend(f.fg, bg, .4)
			}
			if s.Attrs&uv.AttrReverse != 0 {
				f.fg, f.bg = f.bg, f.fg
			}
			for idx < len(spans) && offset >= spans[idx].end {
				idx++
			}
			if idx < len(spans) && spans[idx].start <= offset && allowHighlight(s, c.state.Settings.OverANSI) {
				spans[idx].apply(&f)
			}
			offset += len(cell.content)
			if t.selected && (row > lo.Y || row == lo.Y && x >= lo.X) && (row < hi.Y || row == hi.Y && x <= hi.X) {
				f.bg, f.fg = sel, selectedText
			}
			if showCursor && x == pos.X && row == pos.Y && t.info.Terminal.CursorStyle == "block" {
				f.bg, f.fg = cursor, cursorText
			}
			if s.Attrs&uv.AttrConceal != 0 {
				f.fg = f.bg
			}
			isolate := cell.w != 1 || len(cell.content) > 1
			if x != end || style != f || isolate {
				flush()
				start = x
				style = f
			}
			text.WriteString(cell.content)
			end = x + cell.w
			if isolate {
				flush()
				start = end
			}
		}
		flush()
	}
	t.scheme.run(false)
	if showCursor && t.info.Terminal.CursorStyle != "block" {
		x, y := pos.X*cw, pos.Y*ch
		rect := image.Rect(x, y, x+max(2, c.p(1)), y+ch)
		if t.info.Terminal.CursorStyle == "underline" {
			rect = image.Rect(x, y+ch-2, x+cw, y+ch)
		}
		paint.FillShape(g.Ops, cursor, clip.Rect(rect).Op())
	}
	if n := v.ScrollOffset(); n > 0 {
		length := v.ScrollbackLen() + rows
		h := max(15, rows*rows*ch/length)
		y := (rows*ch - h) * (v.ScrollbackLen() - n) / max(v.ScrollbackLen(), 1)
		x := g.Constraints.Max.X
		paint.FillShape(g.Ops, c.muted, clip.Rect(image.Rect(x-4, y, x, y+h)).Op())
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

func (c canvas) run(x, y, w, h, cw int, s string, f face, bg ink, family string) {
	g := c.gtx
	rect := image.Rect(x, y, x+w, y+h)
	if f.bg != bg {
		paint.FillShape(g.Ops, f.bg, clip.Rect(rect).Op())
	}
	if f.line {
		paint.FillShape(g.Ops, f.fg, clip.Rect(image.Rect(x, y+h-2, x+w, y+h-1)).Op())
	}
	if f.strike {
		paint.FillShape(g.Ops, f.fg, clip.Rect(image.Rect(x, y+h/2, x+w, y+h/2+1)).Op())
	}
	s = strings.TrimRight(s, " ")
	if s == "" || f.fg == f.bg {
		return
	}
	defer op.Offset(rect.Min).Push(g.Ops).Pop()
	defer clip.Rect{Max: rect.Size()}.Push(g.Ops).Pop()
	g.Constraints = layout.Exact(image.Pt(w+cw*2, h))
	l := material.Label(c.theme, unit.Sp(float32(cw)/(.6*g.Metric.PxPerSp)), s)
	l.Font = font.Font{Typeface: font.Typeface(first(family, "JetBrains Mono"))}
	if f.bold {
		l.Font.Weight = font.Bold
	}
	if f.italic {
		l.Font.Style = font.Italic
	}
	l.Color = f.fg
	l.MaxLines = 1
	middle(g, l.Layout)
}
