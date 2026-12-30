package desktop

import (
	"image"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/cvt"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
)

// wipe clears the output and what is remembered of it.
func (t *tab) wipe() {
	if t.vt == nil {
		return
	}
	t.vt.ClearScrollback()
	t.vt.Write([]byte("\x1b[2J\x1b[3J\x1b[H"))
	t.marks = nil
	t.seq++
	if h := t.ui.typed; h != nil && h.t == t {
		h.unmark()
	}
	t.selected = false
	t.painted = rowCache{}
	t.restyle()
	t.ui.wake()
}

func (t *tab) selectAll() {
	t.from, t.to = image.Pt(0, -t.vt.ScrollbackLen()), image.Pt(t.cols-1, t.rows-1)
	t.selected = true
	t.ui.wake()
}

// lineOf is the number of a row, counted from the first line ever.
func (t *tab) lineOf(row int) int { return t.vt.gone + t.vt.ScrollbackLen() + row }
func (t *tab) rowOf(line int) int { return line - t.vt.gone - t.vt.ScrollbackLen() }

// mark remembers the line in which something was sent. A pager that goes on is
// no new command.
func (t *tab) mark() {
	if t.vt == nil || t.vt.IsAltScreen() {
		return
	}
	y := t.vt.CursorPosition().Y
	if _, s := t.readRow(y, t.cols, nil); capture.AtPager(s) || history.Asks(s) || history.AskingForCredentials(s) {
		return
	}
	n := t.lineOf(y)
	t.marks = append(slices.DeleteFunc(t.marks, func(m int) bool { return m >= n }), n)
	if h := t.ui.typed; h != nil && h.t == t && h.positions {
		h.fresh = false
	}
	if len(t.marks) > 40 {
		t.marks = t.marks[1:]
	}
}

func (t *tab) rowsText(from, to int) string {
	if to <= from {
		return ""
	}
	return strings.TrimRight(t.vt.Text(image.Pt(0, from), image.Pt(t.cols-1, to-1)), "\n") + "\n"
}

var promptPart = regexp.MustCompile(`^\S*?[#>$%]\s*(\S)`)

// lastOutput is what came after the last line that was sent and had an answer,
// without the line that is typed in now.
func (t *tab) lastOutput() (title, text string, ok bool) {
	if t.vt == nil || t.vt.IsAltScreen() {
		return "", "", false
	}
	top := -t.vt.ScrollbackLen()
	end := t.vt.CursorPosition().Y
	for end > top && t.continues(end-1, t.cols) {
		end--
	}
	for i := len(t.marks) - 1; i >= 0; i-- {
		row := t.rowOf(t.marks[i])
		if row < top || row >= end {
			continue
		}
		start := row
		for start > top && t.continues(start-1, t.cols) {
			start--
		}
		from := row + 1
		for from < end && t.continues(from-1, t.cols) {
			from++
		}
		if text := t.rowsText(from, end); strings.TrimSpace(text) != "" {
			title := promptPart.ReplaceAllString(strings.TrimSpace(t.rowsText(start, from)), "$1")
			if r := []rune(title); len(r) > 60 {
				title = string(r[:60])
			}
			return first(title, "the last output"), text, true
		}
		end = start
	}
	return "", "", false
}

// locateLine resolves an occurrence without putting its prompt or command
// into the terminal selection (which can be copied to the clipboard).
func (t *tab) locateLine(e history.Typed) (int, bool) {
	if t.vt == nil || t.vt.IsAltScreen() || e.RowsBack == 0 {
		return 0, false
	}
	top := -t.vt.ScrollbackLen()
	// History counts only finished lines. A command typed again at the
	// current prompt has no Enter yet, even when it wraps across rows.
	end := t.vt.CursorPosition().Y
	for end > top && t.continues(end-1, t.cols) {
		end--
	}
	after := e.After
	for end--; end >= top; end-- {
		y := end
		for y > top && t.continues(y-1, t.cols) {
			y--
		}
		if e.MatchesLine(strings.TrimRight(t.rowsText(y, end+1), " \n")) {
			if after == 0 {
				return t.lineOf(y), true
			}
			after--
		}
		end = y
	}
	return 0, false
}

// ---- find

// expression is what to look for.
func (f *find) expression() (*regexp.Regexp, error) {
	s := f.text
	if !f.regex {
		s = regexp.QuoteMeta(s)
	}
	if !f.exact {
		s = "(?i)" + s
	}
	return regexp.Compile(s)
}

// lookUp starts a new search at the latest match.
func (t *tab) lookUp() { t.search(0) }

// step goes to the match after this one, or before it.
func (t *tab) step(by int) { t.search(by) }

func (t *tab) search(by int) {
	f := t.find
	if f == nil || t.vt == nil {
		return
	}
	all := t.found()
	if len(all) == 0 {
		t.selected = false
		t.ui.wake()
		return
	}
	switch {
	case by == 0:
		f.at = len(all) - 1
		// The one in view stays.
		for i, m := range all {
			if y := m.Start.Y + t.vt.ScrollOffset(); y >= 0 && y < t.rows {
				f.at = i
			}
		}
	default:
		f.at = ((f.at+by)%len(all) + len(all)) % len(all)
	}
	m := all[f.at]
	t.from, t.to, t.selected, t.clicks = m.Start, m.End, true, 1
	if y := t.from.Y + t.vt.ScrollOffset(); y < 2 || y >= t.rows-1 {
		t.vt.SetScrollOffset(max(0, t.rows/2-t.from.Y))
	}
	t.ui.wake()
}

// found looks for all matches. The one that was gone to last stays the same
// when there is new output.
func (t *tab) found() []cvt.Match {
	f := t.find
	f.bad, f.n, f.lines, f.re = false, 0, f.lines[:0], nil
	f.seq, f.cols = t.seq, t.cols
	began := time.Now()
	defer func() {
		// Most of the time is left for other things while output comes in.
		f.next = time.Now().Add(max(200*time.Millisecond, 10*time.Since(began)))
	}()
	if f.text == "" {
		return nil
	}
	re, err := f.expression()
	if err != nil {
		f.bad = true
		return nil
	}
	f.re = re
	all := slices.DeleteFunc(t.vt.Search(re), func(m cvt.Match) bool { return m.Start == m.End && re.MatchString("") })
	for i, m := range all {
		f.lines = append(f.lines, t.lineOf(m.Start.Y))
		if t.selected && m.Start == t.from && m.End == t.to {
			f.at = i
		}
	}
	f.n = len(all)
	f.at = max(0, min(f.at, f.n-1))
	return all
}

// onMatch tells whether what is selected is the match that was gone to.
func (t *tab) onMatch() bool {
	f := t.find
	return f != nil && t.selected && f.at < len(f.lines) && t.from.Y <= t.to.Y && f.lines[f.at] == t.lineOf(t.from.Y)
}

// ---- links

var links = regexp.MustCompile(`https?://[^\s"'<>` + "`" + `\\{}|^\x00-\x1f]+`)

// linkAt is the address of a web page at a place, also over several rows.
func (t *tab) linkAt(p image.Point) string {
	if t.vt == nil || p.X < 0 {
		return ""
	}
	start, end := p.Y, p.Y
	top := -t.vt.ScrollbackLen()
	for n := 0; start > top && n < 6 && t.continues(start-1, t.cols); n++ {
		start--
	}
	for n := 0; end < t.rows-1 && n < 6 && t.continues(end, t.cols); n++ {
		end++
	}
	var line strings.Builder
	at := -1
	for y := start; y <= end; y++ {
		for x := range t.cols {
			if y == p.Y && x == p.X {
				at = line.Len()
			}
			if v := t.cell(x, y); v == nil || v.Content == "" && v.Width != 0 {
				line.WriteByte(' ')
			} else if v.Width != 0 {
				line.WriteString(v.Content)
			}
		}
	}
	s := line.String()
	for _, m := range links.FindAllStringIndex(s, -1) {
		if at >= m[0] && at < m[1] {
			link := strings.TrimRight(s[m[0]:m[1]], ".,;:!?")
			if strings.HasSuffix(link, ")") && !strings.Contains(link, "(") {
				link = strings.TrimSuffix(link, ")")
			}
			return link
		}
	}
	return ""
}

// ---- bell and silence

func (t *tab) bell() {
	switch t.ui.state.Settings.BellStyle {
	case "none":
		return
	case "sound":
		// A program that rings all the time is heard once a moment.
		if time.Since(t.ui.rang) > 400*time.Millisecond {
			t.ui.rang = time.Now()
			go func() {
				if !beep() {
					t.ui.post(func() { t.flash = time.Now() })
				}
			}()
		}
	default:
		t.flash = time.Now()
	}
	if t != t.ui.current() {
		t.alert = true
	}
	t.ui.wake()
}

const quietFor = 10 * time.Second

// tellWhenQuiet tells once when nothing has come for a while, as after an
// upgrade or a long copy.
func (t *tab) tellWhenQuiet() {
	t.quiet = !t.quiet
	if t.quietTimer != nil {
		t.quietTimer.Stop()
	}
	if t.quiet {
		t.ui.toast("You are told when nothing has come for 10 seconds.")
		t.heard()
	}
}

func (t *tab) heard() {
	if !t.quiet {
		return
	}
	if t.quietTimer != nil {
		t.quietTimer.Stop()
	}
	u := t.ui
	t.quietTimer = time.AfterFunc(quietFor, func() {
		u.post(func() {
			if !t.quiet || u.spaceOf(t) < 0 {
				return
			}
			t.quiet = false
			t.alert = t != u.current()
			u.toast(t.title() + " has been silent for 10 seconds.")
		})
	})
}

// ---- the menu of the right button

func (u *UI) terminalMenu(t *tab) {
	u.selectTab(t)
	picked := strings.TrimSpace(t.selection())
	items := []entry{u.item("copy"), u.item("paste"), u.item("paste-preview"),
		u.item("select-all"), u.item("copy-all"), ruleLine,
		u.item("keep", firstIf(picked != "", "Keep the selection to compare", "")), u.item("compare")}
	quiet := u.item("quiet")
	quiet.on, quiet.kind = t.quiet, 't'
	items = append(items, quiet, ruleLine, u.item("find"))
	if len(picked) < 80 && strings.ContainsAny(picked, ".:") && !strings.ContainsAny(picked, " \n") {
		if s, err := address("ssh", picked); err == nil {
			s.Username = first(s.Username, t.info.Session.Username)
			items = append(items, entry{name: "Connect to " + picked, icon: "plus", run: func() { u.launch(s, false) }})
		}
	}
	items = append(items, u.item("clear"), u.item("reset"), ruleLine, u.item("history"), u.item("config"))
	if t.info.Logging != "" {
		items = append(items, u.item("log-stop"))
	} else {
		items = append(items, u.item("log-start"), u.item("log-to"))
	}
	if u.usable(commandByID["tunnels"]) {
		items = append(items, u.item("tunnels"))
	}
	items = append(items, u.item("transfer"), u.item("break"), u.item(firstIf(t.connected(), "disconnect", "connect")), u.settingsItem(t),
		ruleLine, u.item("split-right"), u.item("split-below"), ruleLine)
	if !u.security.Strict() {
		mode := u.state.Settings.RightClick
		pastes := mode == "paste-only" || mode == "paste"
		items = append(items, entry{name: firstIf(mode == "paste", "Copy or paste on right-click", "Paste on right-click"), note: firstIf(pastes, "Ctrl for menu", ""), kind: 't', on: pastes, run: func() {
			u.set(func(s *model.Settings) { s.RightClick = firstIf(pastes, "menu", "paste-only") })
			if !pastes {
				u.toast("Right-click pastes. Ctrl + right-click opens the menu.")
			}
		}})
	}
	items = append(items, entry{name: "Mouse and paste settings…", run: func() { u.settings("Mouse and paste") }})
	u.openMenuAt(image.Rectangle{Min: u.mouse, Max: u.mouse}, items...)
}
