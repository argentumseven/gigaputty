package desktop

import (
	"image"
	"path/filepath"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
)

// Save the text captured at the time of the action. A noisy terminal can
// scroll off the selection while the user is choosing a file name.
func (u *UI) saveOutput(kind, text string) {
	if u.security.Strict() {
		u.toast("STIG hardening blocks plain-text exports.")
		return
	}
	if text == "" {
		u.toast("No text to save.")
		return
	}
	name := strings.ReplaceAll(kind, " ", "-") + time.Now().Format("-20060102-150405.txt")
	u.filePicker(u.a, "Save "+kind+" as plain text", name, false, false, true, true, func(paths []string) {
		if len(paths) != 1 {
			return
		}
		path := paths[0]
		fetch(u, func() (string, error) { return filepath.Base(path), app.ExportOutput(u.a, path, text) }, func(name string) { u.toast("Saved " + name) })
	})
}

func (x *comparing) sourceText(i int) string {
	s := x.sides[i]
	if s.start > 0 && !x.full {
		return strings.Join(s.excerpt, "\n")
	}
	return strings.Join(s.lines, "\n")
}

func (x *comparing) saveMenu(u *UI) {
	var items []entry
	if x.selection[1] != 0 {
		items = append(items, entry{name: "Save selected lines as…", note: "Visible lines only", run: func() { u.saveOutput("selected lines", x.selectedText()) }})
	}
	for i, s := range x.sides {
		if s.document == nil {
			continue
		}
		side := []string{"left", "right"}[i]
		what := firstIf(s.start > 0 && !x.full, "excerpt", "source")
		items = append(items, entry{name: "Save " + side + " " + what + " as…", note: s.extent(x.full), run: func() { u.saveOutput(side+" "+what, x.sourceText(i)) }})
	}
	if x.ready() && x.changes() > 0 && x.invalid == "" {
		items = append(items, ruleLine, entry{name: "Save differences as…", note: "Current view", run: func() { u.saveOutput("differences", x.report()) }})
	}
	u.openMenu(items...)
}

// A spot comparison never runs a command. Stay on the device after the
// first pick, then open the diff as soon as both slots have content.
func (u *UI) spotCompare(i int, s source) {
	x := u.comparePanel()
	if !x.populated() {
		x.remember()
		x.metadata = false
		x.sides[i] = s
		x.rebuild(true)
		if x.open {
			u.openCompare()
			return
		}
		u.toast([]string{"Left side set. Send another selection to the right.", "Right side set. Send another selection to the left."}[i])
		return
	}
	if !x.open {
		x.expanded = true
	}
	x.put(u, i, s)
}

// quickOutputs are the entries for what is selected, or else for the output that
// someone points at: near are those for the menu itself, more those for saving
// and comparing.
func (u *UI) quickOutputs(t *tab, selection string, p image.Point) (near, more []entry) {
	// Resolve a last answer by its original mark, never by whichever command
	// happened to finish most recently while the context menu was open.
	var id outputID
	kind := "selection"
	if selection == "" {
		// The output that someone points at is meant, else the last one.
		kind = "last output"
		if at, ok := t.outputAt(p); ok {
			id, kind = at, "this output"
		} else if spans := t.outputSpans(); len(spans) > 0 {
			id = spans[0].id
		}
	}
	if selection != "" || id.tab != "" {
		get := func() (source, error) {
			if selection != "" {
				return newSource(t.title()+" · Selection", selection)
			}
			return t.takeOutput("last", id)
		}
		if kind == "this output" {
			near = append(near, entry{name: "Copy this output", icon: "copy", run: func() {
				if s, err := get(); err != nil {
					u.problem(err)
				} else {
					u.copy(strings.Join(s.lines, "\n"))
				}
			}})
		}
		if !u.security.Strict() {
			more = append(more, entry{name: "Save " + kind + " as…", icon: "download", run: func() {
				if selection != "" {
					u.saveOutput(kind, selection)
					return
				}
				s, err := get()
				if err != nil {
					u.problem(err)
					return
				}
				u.saveOutput(kind, strings.Join(s.lines, "\n"))
			}})
		}
		for i, side := range []string{"left", "right"} {
			note := ""
			if x := u.comparison; x != nil && x.sides[i].document != nil {
				note = "Replace"
			}
			more = append(more, entry{name: "Compare " + kind + " on " + side, icon: side, note: note, run: func() {
				s, err := get()
				if err != nil {
					u.problem(err)
					return
				}
				u.spotCompare(i, s)
			}})
		}
	}
	if selection != "" { // someone who selects wants to do something with it
		near, more = more, nil
	}
	if !u.security.Strict() {
		more = append(more, entry{name: "Save scrollback as…", icon: "download", run: func() { u.saveOutput("scrollback", t.all()) }})
	}
	return near, more
}
