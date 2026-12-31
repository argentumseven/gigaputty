package desktop

import (
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
)

// The sides refer to the current display order, including after swap or undo.
type refreshChoice struct {
	side int // -1 for both
	step int // 0 for all, otherwise a one-based command number
}

func (r refreshChoice) label() string {
	return []string{"Refresh both", "Refresh left", "Refresh right"}[r.side+1]
}

func (r refreshChoice) done() string {
	what := "Outputs"
	if r.step > 0 {
		what = "Command " + digits(r.step)
	}
	return what + " refreshed on " + []string{"both sides", "the left", "the right"}[r.side+1]
}

func (x *comparing) canRefresh(u *UI) bool {
	return x.ready() && x.plan != nil && u.mayCompareCommands() && (x.sides[0].commandCount() > 0 || x.sides[1].commandCount() > 0)
}

func (r refreshChoice) request(x *comparing, u *UI) ([2]app.CompareTarget, string) {
	var out [2]app.CompareTarget
	if !x.canRefresh(u) || r.side < -1 || r.side > 1 || r.step < 0 {
		return out, "Session refresh is unavailable."
	}
	if len(u.cast) > 0 {
		return out, "Stop broadcasting before refreshing."
	}
	for i, s := range x.sides {
		if r.side >= 0 && r.side != i {
			continue
		}
		which := []string{"Left", "Right"}[i]
		if s.commandCount() == 0 || r.step > s.commandCount() {
			return out, which + " has no matching command. Choose the other side."
		}
		if x.plan.tab(u, i) == nil {
			return out, which + " session changed or disconnected. Choose Sessions… to review a new run."
		}
		out[i] = x.plan.targets[i]
		var commands []string
		for j, b := range s.blocks {
			if r.step == 0 || r.step == j+1 {
				commands = append(commands, b.command)
			}
		}
		out[i].Commands = strings.Join(commands, "\n")
	}
	return out, ""
}

func (x *comparing) refreshDialog(u *UI, step int) {
	if !x.canRefresh(u) {
		return
	}
	counts := [2]int{x.sides[0].commandCount(), x.sides[1].commandCount()}
	r := &refreshChoice{side: -1, step: step}
	if counts[0] < max(1, step) {
		r.side = 1
	} else if counts[1] < max(1, step) {
		r.side = 0
	}
	d := u.show("Refresh comparison")
	d.width, d.stay, d.click = 800, true, "Review the commands and click Refresh."
	opts := options("0", "All commands")
	for n := 1; n <= max(counts[0], counts[1]); n++ {
		var cmds []string
		for _, s := range x.sides {
			if n <= s.commandCount() {
				cmd := s.blocks[n-1].command
				if len(cmds) == 0 || cmds[0] != cmd {
					cmds = append(cmds, cmd)
				}
			}
		}
		note := strings.Join(cmds, "  ·  ")
		if n > min(counts[0], counts[1]) {
			note = firstIf(n > counts[0], "Right only · ", "Left only · ") + note
		}
		if text := []rune(note); len(text) > 56 {
			note = string(text[:55]) + "…"
		}
		opts = append(opts, option{value: digits(n), name: "Command " + digits(n), more: entry{note: note}})
	}
	changed := func() {
		d.accept = r.label()
		d.problem, d.missing = "", false
	}
	d.body = func(f *form) {
		if counts[0] > 0 && counts[1] > 0 {
			f.switchAt("Run on", f.x, f.named("Run on", 31), 0, strconv.Itoa(r.side), options("-1", "Both sides", "0", "Left only", "1", "Right only"), func(s string) {
				r.side, _ = strconv.Atoi(s)
				changed()
			})
		}
		if len(opts) > 2 {
			f.choose("Commands to refresh", digits(r.step), opts, func(s string) {
				r.step, _ = strconv.Atoi(s)
				changed()
			})
		}
		request, why := r.request(x, u)
		var cells []cell
		for i, s := range x.sides {
			cells = append(cells, flex(1, 236, func(f *form) {
				side := []string{"Left", "Right"}[i]
				if r.side >= 0 && r.side != i {
					f.plain(side + " · Unchanged")
					f.note(s.name)
					return
				}
				t := x.plan.tab(u, i)
				if t == nil {
					f.plain(side + " · " + s.name)
					return
				}
				title := side + " · " + t.title()
				if t.info.Guarded() {
					f.warns("Production · " + title)
				} else {
					f.plain(title)
				}
				f.note(x.plan.spaces[i].Value().name + " · " + t.info.Endpoint + " · #" + digits(t.order))
				if request[i].Commands != "" {
					f.view(side+" commands", request[i].Commands, min(146, 60+18*strings.Count(request[i].Commands, "\n")))
				}
			}))
		}
		f.row(cells...)
		if why != "" {
			if d.problem != why {
				f.fails(why)
			}
			return
		}
		f.warns("These commands will run again in the selected live terminals. Check the prompts and commands before refreshing.")
		f.note("Only the selected outputs change. Undo restores the previous text. It cannot undo a command on a device.")
	}
	x.bindCapture(u, d, x.plan, r)
}
