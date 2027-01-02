package desktop

import (
	"image"
	"path"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/maker"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
)

// The menu of the right button begins with what fits what it is opened on. An
// entry has to open something, or to answer on the spot. It never types a
// command and never changes anything on a server: whoever wants a command is
// faster at the prompt. Each reader knows one kind of thing and has no entries
// for anything else, so the menu of ordinary text stays short.

// spot is a place in a terminal with what the readers need to know about it.
type spot struct {
	t       *tab
	at      image.Point
	line    string         // whole, also if it goes over several rows
	word    string         // at the place
	picked  string         // what is selected, if that is one word
	byte    int            // where the place is in the line
	command string         // that printed this line, without its prompt
	from    int            // the row in which it was given
	where   shellPlace     // and where that was
	as      []pointed.Turn // how the shell came to its user
	shell   bool           // of a Unix system
	given   bool           // it has a prompt, and what was typed behind it
}

// reader has the entries for one kind of thing. The first one that has any
// decides.
type reader func(*UI, *spot) []entry

var readers []reader

func init() {
	readers = []reader{(*UI).readSelection, (*UI).readLink, (*UI).readKube, (*UI).readRow, (*UI).readFile, (*UI).readWord}
}

func (t *tab) spotAt(p image.Point) *spot {
	x := &spot{t: t, at: p}
	if t.vt == nil || t.played {
		return x
	}
	x.at.Y = max(-t.vt.ScrollbackLen(), min(t.rows-1, p.Y))
	x.at.X = max(0, min(t.cols-1, p.X))
	line, _, _, at := t.joined(x.at.Y, t.wraps, x.at)
	x.line, x.byte = strings.TrimRight(line, " "), at[0]
	x.word = pointed.Word(line, at[0])
	if s := strings.TrimSpace(t.selection()); len(s) < 80 && !strings.ContainsAny(s, " \t\n") {
		x.picked = s
		if a, b := t.ends(); s != "" && !before(x.at, a) && !before(b, x.at) {
			x.word = s
		}
	}
	x.looksAt()
	return x
}

func before(a, b image.Point) bool { return a.Y < b.Y || a.Y == b.Y && a.X < b.X }

// ends are those of the selection, the first one first.
func (t *tab) ends() (a, b image.Point) {
	if a, b = t.from, t.to; before(b, a) {
		a, b = b, a
	}
	return a, b
}

// pointedItems is what the menu begins with.
func (u *UI) pointedItems(t *tab, p image.Point) []entry {
	if t.vt == nil || t.played {
		return nil
	}
	x := t.spotAt(p)
	for _, r := range readers {
		if items := r(u, x); len(items) > 0 {
			return items
		}
	}
	return nil
}

func (u *UI) readWord(x *spot) (items []entry) {
	s := &x.t.info.Session
	if model.FilesOnly(s.Protocol) {
		return nil
	}
	if w, ok := pointed.Read(x.word, x.shell); ok && (x.picked != "" || !pointed.Network(x.line, x.byte)) {
		switch w.Kind {
		case pointed.Address, pointed.Name:
			items = u.openHost(x.t, w)
		case pointed.MAC:
			if name := maker.Of(w.Text); name != "" {
				return []entry{u.copies(name, name, "Vendor")}
			}
			return []entry{{name: "No vendor has registered this address", note: "Vendor", icon: "copy", off: true}}
		case pointed.File:
			if x.picked != "" { // otherwise it was read with all of its line
				items = u.fileEntries(x, w.Text)
			}
		}
	}
	// What someone has selected is meant, even if it does not look like a host.
	if len(items) == 0 && x.picked != "" && (x.word == x.picked || x.word == "") && strings.ContainsAny(x.picked, ".:") && !strings.HasPrefix(x.picked, "/") {
		if n, err := address("ssh", x.picked); err == nil {
			n.Username = first(n.Username, s.Username)
			items = append(items, entry{name: "Connect to " + x.picked, icon: "plus", run: func() { u.launch(n, x.t.info.Private) }})
		}
	}
	return items
}

// openHost leads to a device that a text names: with its saved session, or
// with a new one if the text has an address.
func (u *UI) openHost(t *tab, w pointed.Thing) []entry {
	var items []entry
	here := t.info.Session
	for _, s := range u.state.Sessions {
		if s.Protocol == model.ProtoLocal || s.Protocol == model.ProtoKube || s.Protocol == model.ProtoSerial {
			continue
		}
		same := strings.EqualFold(s.Host, w.Text) || strings.EqualFold(s.Name, w.Text)
		if w.Kind == pointed.Name && !same { // LLDP tells the whole name, a session has often the first part only
			short, _, whole := strings.Cut(w.Text, ".")
			same = whole && strings.EqualFold(s.Name, short)
		}
		if !same || s.ID == here.ID && s.ID != "" || len(items) == 3 {
			continue
		}
		items = append(items, entry{name: "Open " + first(s.Name, s.Host) + firstIf(s.Name != "" && !strings.EqualFold(s.Name, w.Text), " ("+w.Text+")", ""), icon: "server", run: func() { u.launch(s, t.info.Private) }})
	}
	if len(items) > 0 || w.Kind != pointed.Address || strings.EqualFold(here.Host, w.Text) {
		return items
	}
	n, err := address("ssh", firstIf(strings.Contains(w.Text, ":"), "["+w.Text+"]", w.Text))
	if err != nil {
		return nil
	}
	n.Username = here.Username
	return []entry{{name: "Connect to " + w.Text, icon: "plus", run: func() { u.launch(n, t.info.Private) }}}
}

// showFile opens the Files pane where a file is.
func (u *UI) showFile(t *tab, file string) {
	if u.comparing() {
		u.hideCompare()
	}
	if u.pane != "files" {
		u.togglePane("files")
	}
	s := u.filesPane(t)
	if proto := t.info.Session.Protocol; proto == model.ProtoSSH {
		s.protocol = model.ProtoSFTP
	}
	s.there.want = path.Base(file)
	s.visit(path.Dir(file))
}

// usableOnly drops what cannot be used here. What is always there stays at its
// place, so that the hand finds it.
func usableOnly(items []entry, always ...string) []entry {
	return slices.DeleteFunc(items, func(e entry) bool {
		return e.off && e.note == "" && e.kind == 0 && !slices.Contains(always, e.name)
	})
}
