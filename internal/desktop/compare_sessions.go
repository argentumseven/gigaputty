package desktop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"weak"

	"github.com/argentumseven/gigaputty/internal/app"
)

// The draft belongs to Compare only. Never put commands into window memory,
// a button, a configuration plan, the command palette or a snapshot title.
type comparePlan struct {
	targets [2]app.CompareTarget
	// An empty filter follows detection. The shared editor has its own
	// choice so a mixed pair can't inherit the left editor's override.
	platform       [2]string
	sharedPlatform string
	// A remembered choice must not keep a closed workspace's terminals alive.
	spaces [2]weak.Pointer[space]
	mode   string
}

func (u *UI) compareTerminals() (out []*tab) {
	for _, t := range u.tabsInOrder() {
		if t.online() {
			out = append(out, t)
		}
	}
	return out
}

func (u *UI) mayCompareCommands() bool {
	return !u.security.Strict() && !u.isOff("automation")
}

func pickCompareTab(t *tab) app.CompareTarget {
	return app.CompareTarget{Tab: t.info.ID, Generation: t.info.Generation, Guarded: t.info.Guarded()}
}

func (x *comparing) planFor(u *UI) *comparePlan {
	if x.plan != nil {
		return x.plan
	}
	p := &comparePlan{mode: "same"}
	x.plan = p
	// Only suggest unguarded sessions on the first visit. Never substitute a
	// new connection when a workspace changes or a tab reconnects.
	list := u.compareTerminals()
	if t := u.current(); t != nil && t.online() && !t.info.Guarded() {
		p.targets[0] = pickCompareTab(t)
	}
	if len(list) == 2 {
		for _, t := range list {
			if !t.info.Guarded() && p.targets[0].Tab != t.info.ID {
				i := firstInt(p.targets[0].Tab == "", 0, 1)
				p.targets[i] = pickCompareTab(t)
			}
		}
	}
	for i, v := range p.targets {
		w := u.ws()
		if idx := u.spaceOf(u.tabs[v.Tab]); idx >= 0 {
			w = u.spaces[idx]
		}
		p.spaces[i] = weak.Make(w)
	}
	return p
}

func (p *comparePlan) tab(u *UI, i int) *tab {
	v := p.targets[i]
	if t := u.tabs[v.Tab]; t != nil && t.online() && v.Generation == t.info.Generation && t.info.Guarded() == v.Guarded {
		if space := u.spaceOf(t); space >= 0 && u.spaces[space] == p.spaces[i].Value() {
			return t
		}
	}
	return nil
}

func (p *comparePlan) why(u *UI) string {
	switch {
	case !u.mayCompareCommands():
		return "Session commands are disabled by security policy."
	case len(u.cast) > 0:
		return "Stop broadcasting before running comparison commands."
	case p.targets[0].Tab == "" || p.targets[1].Tab == "":
		return "Choose two open sessions."
	case p.tab(u, 0) == nil || p.tab(u, 1) == nil:
		return changedSince
	case p.targets[0].Tab == p.targets[1].Tab:
		return "Choose two different sessions."
	}
	return ""
}

type compareGroup struct {
	workspace *space
	name      string
	tabs      []*tab
}

// The dock can show disconnected scrollback too. The command runner can
// only use a connected terminal. Neither list includes file-only tabs.
func (u *UI) compareGroups(live bool) (out []compareGroup) {
	counts := make(map[string]int)
	for _, w := range u.spaces {
		counts[w.name]++
	}
	for n, w := range u.spaces {
		group := compareGroup{workspace: w, name: w.name}
		for _, t := range w.ordered() {
			if !t.blank && term(u, t) && (!live || t.online()) {
				group.tabs = append(group.tabs, t)
			}
		}
		if len(group.tabs) == 0 {
			continue
		}
		if counts[w.name] > 1 {
			group.name += " · #" + digits(n+1)
		}
		out = append(out, group)
	}
	return out
}

func (p *comparePlan) setTarget(i int, v app.CompareTarget) {
	v.Commands = p.targets[i].Commands
	if v.Tab == "" || v != p.targets[i] {
		p.platform[i], p.sharedPlatform = "", ""
	}
	p.targets[i] = v
}

// Use workspace identity, not its position or editable label, to scope the
// session menu. Each side is independent. Moving a filter never switches the
// terminal under the window or implicitly changes the destination of a command.
func (p *comparePlan) selectPair(f *form) {
	u := f.UI
	groups := u.compareGroups(true)
	var workspaces []option
	byID := make(map[string]*space)
	for n, g := range groups {
		key := digits(n + 1)
		workspaces = append(workspaces, option{value: key, name: g.name, more: entry{note: plural(len(g.tabs), "1 session", "sessions")}})
		byID[key] = g.workspace
	}
	var cells []cell
	for i, side := range []string{"Left", "Right"} {
		cells = append(cells, flex(1, 178, func(f *form) {
			w := p.spaces[i].Value()
			id := ""
			var tabs []*tab
			for n, g := range groups {
				if w == g.workspace {
					id, tabs = digits(n+1), g.tabs
					break
				}
			}
			opts := workspaces
			if id == "" {
				opts = append(options("", "Select workspace…"), opts...)
			}
			f.choose(side+" workspace", id, opts, func(key string) {
				if choice := byID[key]; choice != nil && choice != p.spaces[i].Value() {
					p.spaces[i] = weak.Make(choice)
					p.setTarget(i, app.CompareTarget{})
				}
			})
			selected := p.tab(u, i)
			current := ""
			var sessions []option
			if selected == nil {
				name := "Select session…"
				if id == "" {
					name = "Choose a workspace first"
				} else if p.targets[i].Tab != "" {
					name = "Connection changed · Select again"
				}
				sessions = options("", name)
			}
			choices := map[string]app.CompareTarget{}
			for _, t := range tabs {
				key := t.info.ID
				title := t.title()
				if peer := t.info.Endpoint; peer != "" && title != peer {
					title += " · " + peer
				}
				if t.info.Guarded() {
					title = "Production · " + title
				}
				// A workspace may hold several sessions to the same host.
				title += " · #" + digits(t.order)
				sessions = append(sessions, option{value: key, name: title})
				choices[key] = pickCompareTab(t)
				if selected == t {
					current = key
				}
			}
			f.choose(side+" session", current, sessions, func(key string) {
				if v, ok := choices[key]; ok {
					p.setTarget(i, v)
				}
			})
		}))
	}
	f.row(cells...)
}

func (p *comparePlan) commands(f *form, i int) {
	label := "Both sessions"
	if p.mode == "each" {
		label = []string{"Left commands", "Right commands"}[i]
	}
	text := &p.targets[i].Commands
	f.buttons(btn{name: "Add preset", icon: "plus", fn: func() { p.presetMenu(f.UI, i) }}, btn{name: "Clear", off: *text == "", right: true, fn: func() { *text = "" }})
	f.area(label, text, 116, opt{hint: "Type or paste one command per line"})
}

func (p *comparePlan) request(u *UI) ([2]app.CompareTarget, string) {
	out := p.targets
	if p.mode == "same" {
		out[1].Commands = out[0].Commands
	}
	if why := p.why(u); why != "" {
		return out, why
	}
	for i, v := range out {
		if _, err := app.CompareCommands(v.Commands); err != nil {
			return out, []string{"Left", "Right"}[i] + " · " + err.Error()
		}
	}
	return out, ""
}

func (u *UI) sessionCompare() {
	x := u.comparePanel()
	if !u.mayCompareCommands() {
		u.toast("Session commands are disabled by security policy.")
		return
	}
	p := *x.planFor(u)
	d := u.show("Compare sessions")
	d.width, d.stay, d.click = 800, true, "Review the commands and choose Run and compare."
	d.body = func(f *form) {
		p.selectPair(f)
		if a, b := p.tab(u, 0), p.tab(u, 1); a != nil && b != nil && (a.info.Guarded() || b.info.Guarded() || a.info.Session.Criticality > 0 || b.info.Session.Criticality > 0) {
			f.goesTo([]*tab{a, b})
		}
		f.switchAt("Commands", f.x, f.named("Commands", 31), 0, p.mode, options("same", "Same on both", "each", "Different on each side"), func(mode string) {
			if mode == "each" && p.targets[1].Commands == "" {
				p.targets[1].Commands = p.targets[0].Commands
			}
			p.mode = mode
		})
		if p.mode == "same" {
			p.commands(f, 0)
		} else {
			f.row(flex(1, 236, func(f *form) { p.commands(f, 0) }), flex(1, 236, func(f *form) { p.commands(f, 1) }))
		}
		f.warns("These commands run in the two live terminals. Use read-only commands. Session logs and shell history may record them.")
		f.note("Lines run in order. Both prompts must return before the next pair. Results stay in Compare until cleared.")
	}
	x.bindCapture(u, d, &p, nil)
}

// First capture and refresh share the same policy, approval, progress,
// cancellation and atomic commit path. Never refresh an edited draft.
func (x *comparing) bindCapture(u *UI, d *dialog, p *comparePlan, refresh *refreshChoice) {
	version := x.version
	prepare := func() ([2]app.CompareTarget, string) {
		if u.comparison != x || version != x.version || u.gate != nil || u.profileKey.ScreenLocked() {
			return [2]app.CompareTarget{}, "The comparison changed. Close this window and try again."
		}
		if refresh != nil {
			return refresh.request(x, u)
		}
		return p.request(u)
	}
	step, total := 0, 0
	body := d.body
	d.body = func(f *form) {
		if d.busy {
			if refresh != nil && refresh.step > 0 {
				f.plain("Refreshing command " + digits(refresh.step))
			} else {
				f.plain(fmt.Sprintf("Capturing command %d of %d", step, total))
			}
			f.note("Waiting for the selected terminals. Stop skips remaining commands. A command already sent may keep running.")
			return
		}
		if u.comparison != x || x.version != version {
			f.fails("The comparison changed. Close this window and try again.")
			return
		}
		body(f)
	}
	d.ready = func() string { _, why := prepare(); return why }
	label := "Run and compare"
	if refresh != nil {
		label = refresh.label()
	}
	d.ok(label, func() error {
		request, why := prepare()
		if why != "" {
			return errors.New(why)
		}
		var names [2]string
		var destinations []string
		var lines [2][]string
		for i, dest := range request {
			if dest.Tab != "" {
				names[i] = p.tab(u, i).title()
				destinations = append(destinations, names[i])
				cmds, err := app.CompareCommands(dest.Commands)
				if err != nil {
					return err
				}
				lines[i] = cmds
			}
		}
		selected := 0
		if refresh != nil {
			selected = refresh.step
		}
		run := func() {
			if u.top() != d || u.gate != nil || u.comparison != x || d.busy {
				return
			}
			if v, reason := prepare(); reason != "" || v != request {
				d.problem = changedSince
				return
			}
			ctx, cancel := context.WithCancel(context.Background())
			stopped := false
			d.halt = func() { stopped = true; cancel() }
			d.closed = func() { d.halt(); x.cancel = nil }
			x.cancel = d.halt
			count := max(len(lines[0]), len(lines[1]))
			step, total = 1, count
			progress := func(current, count int) {
				// The UI queue also carries terminal bytes. Mark the command
				// before its echo arrives, just as for a manual Enter.
				u.post(func() {
					step, total = current, count
					for i, cmds := range lines {
						if t := p.tab(u, i); t != nil && current <= len(cmds) {
							t.mark()
						}
					}
				})
			}
			next := compareState{plan: p}
			if refresh != nil {
				next = x.compareState
				next.follow = false
			}
			u.work(d, func() error {
				defer cancel()
				text, err := app.CompareSessions(ctx, u.a, request, progress)
				if err != nil {
					if errors.Is(err, context.Canceled) {
						return errors.New("capture stopped. Check both terminals before retrying")
					}
					return err
				}
				for i, cmds := range lines {
					if len(cmds) == 0 {
						continue
					}
					old := next.sides[i]
					name := names[i] + " · " + plural(len(cmds), "1 command", "commands")
					numbered := count > 1
					if refresh != nil {
						name = old.name
						numbered = len(old.lines) > len(old.blocks[0].lines)
					}
					s, err := commandSource(old, name, cmds, text[i], selected, numbered)
					if err != nil {
						return fmt.Errorf("%s — %w", names[i], err)
					}
					if refresh != nil {
						next.refreshSide(i, s)
					} else {
						next.sides[i] = s
					}
				}
				return nil
			}, func() {
				x.cancel = nil
				if stopped {
					d.problem = "Capture stopped. Check both terminals before retrying."
					return
				}
				if v, reason := prepare(); reason != "" || v != request || u.top() != d {
					d.problem = changedSince
					return
				}
				u.finish(d)
				x.replace(next)
				if refresh == nil {
					x.expanded = true
				} else {
					x.revealCommand(max(0, refresh.side), selected)
					u.toast(refresh.done())
				}
				u.openCompare()
			})
		}
		if request[0].Guarded || request[1].Guarded {
			q := u.confirmDanger("Run commands on production?", "The commands will run on "+strings.Join(destinations, " and ")+". They can change these systems.", "Run on production", run)
			q.safe = true
		} else {
			run()
		}
		return nil
	})
}
