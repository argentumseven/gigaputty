package desktop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/diff"
	"github.com/argentumseven/gigaputty/internal/model"
)

func (u *UI) comparePanel() *comparing {
	if u.comparison == nil {
		u.comparison = &comparing{compareState: compareState{metadata: true}, at: -1}
	}
	return u.comparison
}

func (u *UI) openCompare() {
	x := u.comparePanel()
	x.open = true
	u.carry = nil
	u.focus = x
	u.wake()
}
func (u *UI) hideCompare() {
	x := u.comparison
	if x == nil {
		return
	}
	x.open = false
	// A pointer click or a workspace switch can follow the shortcut in the
	// same frame. Do not debounce the next deliberate return to Compare.
	if k, ok := parseChord(u.keysFor("compare")); ok && u.lastKey == k {
		u.lastKey = chord{}
	}
	x.docked = false
	x.version++ // A slow file read must not reopen a dismissed panel.
	x.loading = [2]*fileRead{}
	u.dropEpoch++
	x.pending = source{}
	u.held = nil
	u.refocus()
}
func (u *UI) comparing() bool { return u.comparison != nil && u.comparison.open }
func (u *UI) toggleCompare() {
	if u.comparing() {
		u.hideCompare()
		return
	}
	if t := u.current(); u.comparison == nil && (t == nil || !t.selected) && len(u.compareTerminals()) >= 2 {
		u.comparePanel().expanded = true
	}
	// Resizing a terminal clears its selection. Preserve just the candidate
	// during this opening, without implicitly changing either side.
	if t := u.current(); term(u, t) && t.selected {
		x := u.comparePanel()
		if s, err := t.takeOutput("selection", outputID{}); err == nil {
			x.pending = s
			x.pendingID = outputID{t.info.ID, t.info.Generation, t.submitted}
		}
	}
	u.openCompare()
}

func (u *UI) clearCompare() {
	u.confirm("Clear comparison?", "Discard these snapshots, ignored lines and undo history from memory. Files and terminal scrollback stay unchanged.", "Clear comparison", func() {
		u.hideCompare()
		u.comparison = nil
	}).safe = true
}

func (x *comparing) put(u *UI, i int, s source) {
	if s.document == nil {
		return
	}
	other := x.sides[1-i]
	if other.same(s) {
		u.toast("That capture is already on the other side. Choose a different output or selection.")
		return
	}
	if s.same(x.sides[i]) {
		u.openCompare()
		return
	}
	apply := func() {
		x.remember()
		x.sides[i] = s
		x.resetScope()
		x.full, x.follow = false, false
		x.preview.top()
		x.rebuild(true)
		u.openCompare()
	}
	if other.document != nil && (s.start > 0) != (other.start > 0) && s.origin.tab != "" && other.origin.tab != "" {
		u.confirm("Compare a selection with a full output?", s.extent(false)+" will be compared with "+other.extent(false)+". Cancel to choose matching excerpts.", "Compare anyway", apply).safe = true
		return
	}
	apply()
}

func (u *UI) takeCompare(t *tab, what string, id outputID, i int) {
	if x := u.comparison; x != nil && x.hasPending(t) && (what == "" || what == "selection") && i >= 0 {
		x.put(u, i, x.pending)
		return
	}
	s, err := t.takeOutput(what, id)
	if err != nil {
		u.toast(err.Error())
		return
	}
	x := u.comparePanel()
	if i < 0 {
		if x.sides[0].same(s) {
			u.openCompare()
			return
		}
		x.replace(compareState{sides: [2]source{s, {}}, metadata: true})
		x.expanded = false
		u.openCompare()
	} else {
		x.put(u, i, s)
	}
}

func (x *comparing) hasPending(t *tab) bool {
	return t != nil && x != nil && x.pending.document != nil && !t.selected && x.pendingID == (outputID{t.info.ID, t.info.Generation, t.submitted})
}

// A completed capture is never offered as its own comparison.
func (u *UI) canCapture(t *tab) bool {
	if !term(u, t) || t.vt == nil {
		return false
	}
	if t.selected || u.comparison.hasPending(t) {
		return true
	}
	if len(t.marks) == 0 || t.submitted <= t.sinceConnect || t.vt.IsAltScreen() {
		return false
	}
	if x := u.comparison; x != nil {
		for _, s := range x.sides {
			if s.document != nil && s.origin == (outputID{t.info.ID, t.info.Generation, t.submitted}) {
				return false
			}
		}
	}
	row := t.rowOf(t.marks[len(t.marks)-1].line)
	return row >= -t.vt.ScrollbackLen() && row+1 < t.vt.CursorPosition().Y
}

func (u *UI) captureName() string {
	x := u.comparison
	if x == nil || !x.populated() {
		return "Set baseline"
	}
	if !x.ready() {
		if x.nextSide() == 0 {
			return "Set baseline"
		}
		return "Compare with baseline"
	}
	if t := u.current(); t != nil && (t.selected || x.hasPending(t)) {
		return "Use selection…"
	}
	return "Use last output…"
}

func (u *UI) captureCurrent() {
	x, t := u.comparePanel(), u.current()
	if !x.ready() {
		u.takeCompare(t, "", outputID{}, x.nextSide())
		return
	}
	// Freeze the candidate at the click. The live terminal may scroll,
	// reflow, or finish another command while the menu is open.
	s := x.pending
	title := "Use selection"
	if !x.hasPending(t) {
		if t == nil || !t.selected {
			title = "Use last output"
		}
		var err error
		s, err = t.takeOutput("", outputID{})
		if err != nil {
			u.toast(err.Error())
			return
		}
	}
	version := x.version
	items := []entry{heading(title + " · " + s.extent(false))}
	if span, ok := x.terminalSelection(t); ok {
		items = append(items, entry{name: "Focus selection", icon: "snippet", run: func() {
			if u.comparison == x && x.version == version {
				x.setScope("", span)
				u.openCompare()
			}
		}}, ruleLine)
	}
	for i, side := range []string{"left", "right"} {
		items = append(items, entry{name: "Replace " + side, icon: side, note: x.sides[i].name, run: func() {
			if u.comparison != x || x.version != version {
				u.toast("The comparison changed. Choose a side again.")
				return
			}
			x.put(u, i, s)
		}})
	}
	u.openMenu(items...)
}

// Read-only native picker. Choosing a pair does not replace anything until
// both files have been validated, including the second file in the pair.
func (u *UI) compareFiles(side int) {
	x := u.comparePanel()
	title := "Compare files · Choose the baseline first"
	if side >= 0 {
		title = "Choose a file · " + sideNames[side]
	}
	d := u.filePicker(u.a, title, "", false, side < 0, false, true, func(paths []string) {
		if len(paths) > 0 {
			u.loadCompareFiles(x, side, paths)
		}
	})
	d.compareFiles = &side
}

// A pair commits atomically. A newer drop on a side supersedes its pending
// read, while two independent drops can finish in either order.
type fileRead struct{ side int }

func (u *UI) loadCompareFiles(x *comparing, side int, paths []string) {
	if len(paths) == 0 || len(paths) > 2 {
		u.toast("Choose one or two files")
		return
	}
	if len(paths) == 2 {
		side = -1
	}
	req := &fileRead{side}
	if side < 0 {
		x.loading = [2]*fileRead{req, req}
	} else {
		if old := x.loading[side]; old != nil && old.side < 0 {
			x.loading[1-side] = nil
		}
		x.loading[side] = req
	}
	a := u.a
	fetchOr(u, func() ([2]source, error) {
		var pair [2]source
		for i, path := range paths {
			f, err := app.ReadComparison(a, path)
			if err != nil {
				return pair, err
			}
			pair[i], err = newSource(f.Name, f.Text)
			if err != nil {
				return pair, fmt.Errorf("%s: %w", f.Name, err)
			}
		}
		return pair, nil
	}, func(pair [2]source, err error) {
		if u.comparison != x || (side <= 0 && x.loading[0] != req) || (side != 0 && x.loading[1] != req) {
			return
		}
		for i, r := range x.loading {
			if r == req {
				x.loading[i] = nil
			}
		}
		if !u.allowFileDrop() || u.top() != nil {
			return
		}
		if err != nil {
			u.problem(err)
			return
		}
		if side < 0 {
			if !u.comparing() {
				x.expanded = true
			}
			x.replace(compareState{sides: pair, metadata: true})
			u.openCompare()
			return
		}
		other := x.loading[1-side]
		x.put(u, side, pair[0])
		if other != nil && other.side >= 0 {
			x.loading[1-side] = other
		}
	})
}

func (x *comparing) paste(u *UI, i int) {
	version := x.version
	u.read(func(text string) {
		if u.comparison != x || version != x.version || !x.open {
			return
		}
		s, err := newSource("Clipboard · "+sideNames[i], text)
		if err != nil {
			u.toast(err.Error())
			return
		}
		d := u.show("Use clipboard text?")
		d.width = 780
		d.body = func(f *form) {
			f.note("Read-only preview · " + s.extent(false) + ". Nothing is sent to the terminal.")
			f.view("", text, 300)
		}
		d.ok("Use as "+strings.ToLower(sideNames[i]), func() error { u.later(func() { x.put(u, i, s) }); return nil })
	})
}

func (x *comparing) sources(u *UI, i int) {
	t := u.current()
	items := []entry{heading("Choose " + strings.ToLower(sideNames[i]))}
	if term(u, t) {
		if t.selected || x.hasPending(t) {
			items = append(items, entry{name: "Use selection", icon: "snippet", run: func() { u.takeCompare(t, "selection", outputID{}, i) }})
		}
		items = append(items, entry{name: "Use last output", icon: "script", run: func() { u.takeCompare(t, "last", outputID{}, i) }})
	}
	items = append(items, entry{name: "Open file…", icon: "files", run: func() { u.compareFiles(i) }}, entry{name: "Paste…", icon: "note", run: func() { x.paste(u, i) }})
	if term(u, t) {
		items = append(items, entry{name: "All terminal scrollback", icon: "all", note: t.title(), run: func() { u.takeCompare(t, "all", outputID{}, i) }})
	}
	// Resolve the original submission on click. A live session can trim or
	// replace its buffer while the menu is open.
	for _, other := range u.tabsInOrder() {
		if other.blank || model.FilesOnly(other.info.Session.Protocol) || other.vt == nil {
			continue
		}
		var recent []entry
		if other != t && other.selected {
			recent = append(recent, entry{name: "Selection", run: func() { u.takeCompare(other, "selection", outputID{}, i) }})
		}
		for _, p := range other.outputSpans() {
			if len(recent) >= 12 {
				break
			}
			recent = append(recent, entry{name: p.label, note: "#" + digits(p.id.run), run: func() { u.takeCompare(other, "last", p.id, i) }})
		}
		if len(recent) > 0 {
			items = append(items, ruleLine, heading(other.title()))
			items = append(items, recent...)
		}
	}
	u.openMenu(items...)
}

func (x *comparing) copyReport(u *UI) {
	report := x.report()
	if report == "" {
		return
	}
	x.previewCopy(u, "Copy differences", "Only changes in this view are included.", report)
}
func (x *comparing) previewCopy(u *UI, title, note, report string) {
	d := u.show(title)
	d.width = 800
	d.safe = true
	d.body = func(f *form) {
		f.warns("Check for sensitive text before copying. " + note)
		f.view("", report, 320)
	}
	d.ok("Copy to clipboard", func() error { u.copy(report); return nil })
}

func (x *comparing) filterDialog(u *UI) {
	d := u.show("Comparison filters")
	meta, spaces, pattern := x.metadata, x.spaces, x.pattern
	d.body = func(f *form) {
		f.toggle("Ignore device timestamps and byte counts", &meta)
		f.note("Recognized configuration headers only. Changes to other lines remain visible.")
		f.toggle("Ignore spacing and indentation", &spaces)
		f.text("Ignore matching text on each line", &pattern, opt{mono: true, hint: "Regular expression, such as uptime is .*"})
		f.note("A pattern changes how lines match. It does not redact displayed or copied text.")
	}
	d.ok("Apply", func() error {
		if len(pattern) > 512 {
			return errors.New("use a pattern of at most 512 bytes")
		}
		if _, err := diff.Key(spaces, pattern); err != nil {
			return err
		}
		x.remember()
		x.metadata, x.spaces, x.pattern = meta, spaces, pattern
		x.rebuild(true)
		return nil
	})
}

func (x *comparing) scopeMenu(u *UI) {
	var items []entry
	if x.clips() {
		items = append(items, entry{name: "Excerpts", on: !x.full, kind: 't', run: func() { x.remember(); x.full = false; x.resetScope(); x.rebuild(true) }})
	}
	items = append(items, entry{name: firstIf(!x.clips() && len(x.sections) == 0, "Full text", "Full config"), on: !x.scoped() && (!x.clips() || x.full), kind: 't', run: func() {
		if x.clips() && !x.full {
			x.remember()
			x.full = true
			x.resetScope()
			x.rebuild(true)
		} else {
			x.setScope("", [3]int{})
		}
	}})
	if x.selection[1] > 0 {
		items = append(items, entry{name: "Focus selection", icon: "snippet", run: func() { x.setScope("", x.selection) }})
	}
	if len(x.sections) > 0 {
		items = append(items, ruleLine, heading("Section"))
	}
	for _, s := range x.sections {
		items = append(items, entry{name: s, kind: 't', on: x.section == s, run: func() { x.setScope(s, [3]int{}) }})
	}
	u.openMenu(items...)
}
