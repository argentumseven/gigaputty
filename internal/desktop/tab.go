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
	"github.com/argentumseven/gigaputty/internal/pointed"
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

// A prompt may be redrawn in place. Keep a stable submission ID even if a
// later mark replaces one on the same row or the terminal width changes.
type commandMark struct {
	line, run int
	at        shellPlace
	as        []pointed.Turn // how the shell came to its user
	prompt    string         // that the command stands behind, as far as it was seen
	did       *deed
}

func (t *tab) marked(line int) bool {
	return slices.ContainsFunc(t.marks, func(m commandMark) bool { return m.line == line })
}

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
	t.submitted++
	line, _, _, _ := t.joined(y, t.wraps)
	t.begins()
	at := t.arrive(t.placeNow(strings.TrimRight(line, " ")), y)
	t.named, t.told = "", "" // the next prompt tells it again
	d := did(line, t.prompt)
	t.kubeSet = t.kubeSet || d != nil && d.cluster
	t.marks = append(slices.DeleteFunc(t.marks, func(m commandMark) bool { return m.line >= n }), commandMark{n, t.submitted, at, t.as, t.prompt, d})
	t.prompt = ""
	if h := t.ui.typed; h != nil && h.t == t && h.positions {
		h.fresh = false
	}
	if len(t.marks) > 40 {
		t.marks = t.marks[1:]
	}
}

// begins remembers the prompt, when the first key of a command comes. That is
// the only way to tell one that someone has made from what stands behind it.
func (t *tab) begins() {
	if t.vt == nil || t.vt.IsAltScreen() {
		return
	}
	c := t.vt.CursorPosition()
	line, start, _, at := t.joined(c.Y, t.wraps, image.Pt(min(c.X, t.cols-1), c.Y))
	here := t.lineOf(start)
	if t.prompt != "" && t.promptAt == here {
		return
	}
	t.prompt, t.promptAt = "", here
	if n := len(t.marks); n > 0 && t.marks[n-1].line == t.lineOf(c.Y) && t.marks[n-1].did != nil && did(line, t.marks[n-1].prompt) != nil {
		return // the echo of Enter is still to come
	}
	t.prompt = line[:max(0, at[0])]
}

func (t *tab) rowsText(from, to int) string {
	if to <= from {
		return ""
	}
	return strings.TrimRight(t.vt.Text(image.Pt(0, from), image.Pt(t.cols-1, to-1)), "\n") + "\n"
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

// joined is the line that a row belongs to, with its first and last row. at is
// where places stand in it, or -1.
func (t *tab) joined(row int, goesOn func(row int) bool, places ...image.Point) (line string, start, end int, at []int) {
	return t.joinedMost(row, goesOn, 6, places...)
}

// joinedMost goes at most some rows to either side.
func (t *tab) joinedMost(row int, goesOn func(row int) bool, most int, places ...image.Point) (line string, start, end int, at []int) {
	start, end = row, row
	top := -t.vt.ScrollbackLen()
	if row >= 0 && t.vt.IsAltScreen() { // what scrolled away belongs to the other one
		top = 0
	}
	for n := 0; start > top && n < most && goesOn(start-1); n++ {
		start--
	}
	for n := 0; end < t.rows-1 && n < most && goesOn(end); n++ {
		end++
	}
	at = slices.Repeat([]int{-1}, len(places))
	var b strings.Builder
	for y := start; y <= end; y++ {
		for x := range t.cols {
			for i, p := range places {
				if y == p.Y && x == p.X {
					at[i] = b.Len()
				}
			}
			if v := t.cell(x, y); v == nil || v.Content == "" && v.Width != 0 {
				b.WriteByte(' ')
			} else if v.Width != 0 {
				b.WriteString(v.Content)
			}
		}
	}
	return b.String(), start, end, at
}

// linkAt is the address of a web page at a place, also over several rows.
func (t *tab) linkAt(p image.Point) string {
	if t.vt == nil || p.X < 0 {
		return ""
	}
	s, _, _, at := t.joined(p.Y, func(y int) bool { return t.continues(y, t.cols) }, p)
	for _, m := range links.FindAllStringIndex(s, -1) {
		if at[0] >= m[0] && at[0] < m[1] {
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

var quietFor = 10 * time.Second // shorter in tests

// tellWhenQuiet tells once when nothing has come for a while, as after an
// upgrade or a long copy.
func (t *tab) tellWhenQuiet() {
	t.quiet = !t.quiet
	if t.quietTimer != nil {
		t.quietTimer.Stop()
	}
	if t.quiet {
		t.silent = time.Time{}
		t.ui.toast("GigaPuTTY calls you when nothing has come for 10 seconds.")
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
			t.quiet, t.silent = false, time.Now()
			t.alert = t != u.current()
			u.toast(t.title() + " has been silent for 10 seconds.")
			u.call(t)
		})
	})
}

// call gets the attention of someone who waits for a tab and does something
// else meanwhile, perhaps in another program. The title bar of the tile tells
// it until someone comes back to it.
func (u *UI) call(t *tab) {
	t.flash = time.Now()
	if u.state.Settings.BellStyle != "none" {
		go sound()
	}
	if u.Attention != nil {
		u.Attention()
	}
}

var sound = func() { beep() } // another one in tests

// ---- the menu of the right button

// terminalMenu has what is used with what it is opened on. It has to fit into a
// small window without scrolling, so all the rest is one step further.
func (u *UI) terminalMenu(t *tab) {
	u.selectTab(t)
	near, more := u.quickOutputs(t, t.selection(), t.menuAt)
	at := image.Rectangle{Min: u.mouse, Max: u.mouse}
	next := func(name, icon string, items []entry) entry {
		items = usableOnly(items)
		return entry{name: name, icon: icon, note: "›", run: func() { u.openMenuAt(at, items...) }}
	}
	items := []entry{u.item("copy"), u.item("paste"), ruleLine}
	items = append(append(items, u.pointedItems(t, t.menuAt)...), ruleLine)
	items = append(append(items, near...), u.item("find"), ruleLine)
	settings := u.settingsItem(t)
	if s := t.settings(); s.ID == "" && s.Protocol != model.ProtoLocal { // not saved yet
		items = append(items, settings)
		settings.off = true
	}
	items = append(items, u.item("split-right"), u.item("split-below"), u.item(firstIf(t.connected(), "disconnect", "connect")), ruleLine,
		next("Save and compare", "split", append(more, u.compareItems(t)...)), next("More", "more", u.moreItems(t, settings)))
	u.openMenuAt(at, usableOnly(items, "Copy", "Paste", "Connect")...)
}

func (u *UI) compareItems(t *tab) []entry {
	items := []entry{u.item("copy-all"), ruleLine}
	if u.comparison != nil && u.comparison.ready() && u.canCapture(t) {
		items = append(items, u.item("keep", "Start new comparison with this baseline"))
	}
	items = append(items, u.item("compare", firstIf(u.comparing(), "Hide Compare", "Open Compare")), u.item("compare-files"))
	if u.mayCompareCommands() {
		items = append(items, u.item("compare-sessions"))
	}
	return items
}

func (u *UI) moreItems(t *tab, settings entry) []entry {
	quiet := u.item("quiet")
	quiet.on, quiet.kind = t.quiet, 't'
	items := []entry{u.item("paste-preview"), u.item("select-all"), u.item("clear"), u.item("reset"), ruleLine, quiet, u.item("history"), u.item("config")}
	if t.info.Logging != "" {
		items = append(items, u.item("log-stop"))
	} else {
		items = append(items, u.item("log-start"), u.item("log-to"))
	}
	if u.usable(commandByID["tunnels"]) {
		items = append(items, u.item("tunnels"))
	}
	items = append(items, u.item("transfer"), u.item("break"), ruleLine, settings)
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
	return append(items, entry{name: "Mouse and paste settings…", run: func() { u.settings("Mouse and paste") }})
}
