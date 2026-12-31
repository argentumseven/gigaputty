package desktop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/history"
)

type outputID struct {
	tab             string
	generation, run int
}
type outputSpan struct {
	id        outputID
	from, end int // terminal rows, excluding echo and prompt
	label     string
	echo      uint64
	returned  bool
}

// The terminal reflows when docked. Preserve each bookmark by its distance
// from the cursor in logical lines. Never guess a position for trimmed output.
func (t *tab) wraps(row int) bool {
	if i := t.vt.ScrollbackLen() + row; i >= 0 && i < len(t.vt.past) {
		return rowGoesOn(t.vt.past[i])
	}
	// A literal space at the right edge can also be a soft wrap.
	return row >= -t.vt.ScrollbackLen() && row+1 < t.rows && t.vt.goesOn(row)
}
func (t *tab) markDistances() []int {
	if len(t.marks) == 0 || t.vt.IsAltScreen() {
		return nil
	}
	back := make([]int, len(t.marks))
	row, n := t.vt.CursorPosition().Y, 0
	for i := len(t.marks) - 1; i >= 0; i-- {
		target := t.rowOf(t.marks[i].line)
		if target < -t.vt.ScrollbackLen() || target > row {
			back[i] = -1
			continue
		}
		for row > target {
			row--
			if !t.wraps(row) {
				n++
			}
		}
		back[i] = n
	}
	return back
}
func (t *tab) reflowMarks(back []int) {
	if len(back) == 0 {
		return
	}
	row, n, top := t.vt.CursorPosition().Y, 0, -t.vt.ScrollbackLen()
	for i := len(back) - 1; i >= 0; i-- {
		if back[i] < 0 {
			continue
		}
		for row > top && n < back[i] {
			row--
			if !t.wraps(row) {
				n++
			}
		}
		if n != back[i] {
			t.marks[i].line = t.vt.gone - 1
		} else {
			t.marks[i].line = t.lineOf(row)
		}
	}
	if h := t.ui.typed; h != nil && h.t == t && h.positions {
		h.fresh = false
	}
}

// Only look up the boundaries here. Recent outputs never duplicates a whole
// scrollback buffer to populate a menu.
func (t *tab) outputSpans() []outputSpan {
	if t == nil || t.vt == nil || t.vt.IsAltScreen() || len(t.marks) == 0 {
		return nil
	}
	top, end := -t.vt.ScrollbackLen(), t.vt.CursorPosition().Y
	for end > top && t.wraps(end-1) {
		end--
	}
	var results []outputSpan
	for i := len(t.marks) - 1; i >= 0; i-- {
		run := t.marks[i].run
		if run <= t.sinceConnect {
			break
		}
		row := t.rowOf(t.marks[i].line)
		if row < top {
			break
		}
		if row > end {
			continue
		}
		start := row
		for start > top && t.wraps(start-1) {
			start--
		}
		from := row + 1
		for from < end && t.wraps(from-1) {
			from++
		}
		if from < end {
			line := strings.TrimRight(t.rowsText(start, from), " \n")
			label, echo := history.OutputLabel(line)
			if t.info.Private || t.info.Commands == "off" || t.ui.security.Strict() || t.ui.isOff("commandHistory") {
				label = "Output"
			}
			if !history.AskingForCredentials(line) && !capture.AtPager(line) {
				returned := false
				if run == t.submitted && echo != 0 {
					endPrompt := strings.TrimSpace(t.rowsText(end, t.vt.CursorPosition().Y+1))
					returned = history.IsPrompt(endPrompt) && strings.HasPrefix(line, endPrompt)
				}
				results = append(results, outputSpan{outputID{t.info.ID, t.info.Generation, run}, from, end, label, echo, returned})
			}
		}
		end = start
	}
	return results
}

func (t *tab) lastOutput() (title, text string, ok bool) {
	for _, p := range t.outputSpans() {
		if text = t.rowsText(p.from, p.end); strings.TrimSpace(text) != "" {
			return p.label, text, true
		}
	}
	return "", "", false
}

func (t *tab) snapshot(p outputSpan) (source, error) {
	s, err := newSource(fmt.Sprintf("%s · %s · #%d", t.title(), p.label, p.id.run), t.rowsText(p.from, p.end))
	if err == nil {
		s.origin, s.echo = p.id, p.echo
	}
	return s, err
}

func (t *tab) takeOutput(what string, id outputID) (source, error) {
	none := errors.New("output unavailable. Select text in the terminal or choose a different source")
	if t == nil || t.vt == nil {
		return source{}, none
	}
	if what == "all" {
		return newSource(t.title()+" · Scrollback", t.all())
	}
	if t.selected && (what == "selection" || what == "") {
		text := t.selection()
		pick, err := newSource(t.title()+" · Selection", text)
		if err != nil {
			return source{}, err
		}
		lo, hi := min(t.from.Y, t.to.Y), max(t.from.Y, t.to.Y)
		for _, p := range t.outputSpans() {
			if lo < p.from || hi >= p.end {
				continue
			}
			s, err := t.snapshot(p)
			if err != nil {
				break
			}
			start := 1
			for row := p.from; row < lo; row++ {
				if !t.wraps(row) {
					start++
				}
			}
			if start-1+len(pick.lines) > len(s.lines) {
				break
			}
			s.start, s.excerpt = start, pick.lines
			return s, nil
		}
		// Freestanding selections must not implicitly capture unrelated commands.
		return pick, nil
	}
	if what == "selection" {
		return source{}, none
	}
	for _, p := range t.outputSpans() {
		if id.tab == "" || id == p.id {
			return t.snapshot(p)
		}
	}
	return source{}, none
}

func (x *comparing) canFollow(u *UI) bool {
	s := x.sides[1]
	if !x.ready() || x.clips() || s.echo == 0 || u.security.Strict() || u.isOff("commandHistory") {
		return false
	}
	t := u.tabs[s.origin.tab]
	return t != nil && t.online() && !t.info.Private && t.info.Commands != "off" && t.info.Generation == s.origin.generation
}

func (x *comparing) setFollow(u *UI) {
	if !x.canFollow(u) {
		x.follow = false
		return
	}
	x.follow = !x.follow
	t := u.tabs[x.sides[1].origin.tab]
	x.watchAfter, x.watchSeq = t.submitted, t.seq
}

// Follow is passive. Wait for an actual later submission in the same
// connection and the return of a prompt, not a timer or a partial packet.
func (x *comparing) refresh(t *tab) {
	u := t.ui
	s := x.sides[1]
	if s.origin.tab != t.info.ID || t.submitted <= x.watchAfter || u.gate != nil || u.profileKey.ScreenLocked() || u.top() != nil || u.pop != nil {
		return
	}
	if !x.canFollow(u) {
		x.follow = false
		return
	}
	if t.vt.IsAltScreen() {
		return
	}
	y := t.vt.CursorPosition().Y
	line := strings.TrimSpace(t.rowsText(y, y+1))
	if !history.IsPrompt(line) || history.AskingForCredentials(line) || capture.AtPager(line) {
		return
	}
	spans := t.outputSpans()
	if len(spans) == 0 || spans[0].id.run != t.submitted {
		return
	}
	p := spans[0]
	if p.echo != s.echo || !p.returned {
		return
	}
	x.watchAfter = t.submitted
	fresh, err := t.snapshot(p)
	if err != nil {
		u.toast(err.Error())
		return
	}
	x.remember()
	x.sides[1] = fresh
	if x.span[1] > 0 {
		x.resetScope()
	}
	x.rebuild(true)
}

func (u *UI) compareSaved(title, last string, s *app.ConfigSaved) {
	a, err := newSource(title+" · "+last, s.Before)
	if err != nil {
		u.problem(err)
		return
	}
	b, err := newSource(title+" · Now", s.Text)
	if err != nil {
		u.problem(err)
		return
	}
	x := u.comparePanel()
	x.replace(compareState{sides: [2]source{a, b}, pattern: s.Ignore})
	u.openCompare()
}
