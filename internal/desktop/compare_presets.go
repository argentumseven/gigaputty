package desktop

import (
	"slices"
	"strings"

	"gioui.org/io/key"
	"github.com/argentumseven/gigaputty/internal/app"
)

// Compare sends literal commands. Keep this list independent of the editable
// button bars, which can contain macros, login answers and state changes.
type comparePreset struct{ platform, name, commands string }

func (v comparePreset) appendTo(draft string) string {
	draft = strings.TrimRight(draft, "\r\n")
	if draft == "" {
		return v.commands
	}
	return draft + "\n" + v.commands
}

// The shared picker can suggest a platform only if its commands fit both
// sessions. An SRX also runs Junos, but its firewall commands are specific.
func (p *comparePlan) presetDefault(u *UI, i int) string {
	a := detectedPreset(p.tab(u, i))
	if p.mode == "each" {
		return a
	}
	b := detectedPreset(p.tab(u, 1-i))
	if a == b {
		return a
	}
	if a == presetSRX && b == presetJunos || a == presetJunos && b == presetSRX {
		return presetJunos
	}
	return ""
}

const allPlatforms = "All platforms"

func presetPlatforms(detected string) []option {
	var names []string
	for _, v := range comparePresets {
		if !slices.Contains(names, v.platform) {
			names = append(names, v.platform)
		}
	}
	slices.Sort(names)
	var opts []option
	if detected != "" {
		opts = options("", "Auto · "+detected)
	}
	opts = append(opts, option{value: allPlatforms, name: allPlatforms})
	for _, s := range names {
		opts = append(opts, option{value: s, name: s})
	}
	return opts
}

func presetMatches(platform, query string) []comparePreset {
	terms := strings.Fields(strings.ToLower(query))
	var rows []comparePreset
	for _, v := range comparePresets {
		if platform != "" && platform != allPlatforms && v.platform != platform && !(platform == presetSRX && v.platform == presetJunos) {
			continue
		}
		if len(terms) > 0 {
			text := strings.ToLower(v.platform + " " + v.name + " " + v.commands)
			if slices.ContainsFunc(terms, func(s string) bool { return !strings.Contains(text, s) }) {
				continue
			}
		}
		rows = append(rows, v)
	}
	// A matching standalone command should be easier to reach than a
	// larger bundle that also contains it.
	if len(terms) > 0 {
		slices.SortStableFunc(rows, func(a, b comparePreset) int {
			return strings.Count(a.commands, "\n") - strings.Count(b.commands, "\n")
		})
	}
	return rows
}

func (p *comparePlan) presetMenu(u *UI, i int) {
	where := "Both sessions"
	filter := &p.sharedPlatform
	if p.mode == "each" {
		where = []string{"Left session", "Right session"}[i]
		filter = &p.platform[i]
	}
	d := u.show("Command presets · " + where)
	d.width = 780
	// Resolve detection on each open, never underneath a user's pointer.
	detected := p.presetDefault(u, i)
	platform, query := *filter, ""
	platforms := presetPlatforms(detected)
	list := d.k.scroll("presets")
	var rows []comparePreset
	cursor := 0
	refresh := func() {
		d.problem, d.missing = "", false
		rows = presetMatches(first(platform, detected), query)
		cursor = 0
		list.top()
		list.reveal = 0
		list.heights = make([]int, len(rows))
		for n, v := range rows {
			list.heights[n] = 51 + 17*strings.Count(v.commands, "\n")
		}
	}
	refresh()
	d.body = func(f *form) {
		f.row(flex(1, 215, func(f *form) {
			b := f.bind(&query, false, opt{focus: true})
			if u.top() == d && u.pop == nil {
				for {
					ev, ok := f.gtx.Event(key.Filter{Focus: b.ed, Name: key.NameDownArrow}, key.Filter{Focus: b.ed, Name: key.NameUpArrow})
					if !ok {
						break
					}
					if k, ok := ev.(key.Event); ok && k.State == key.Press && len(rows) > 0 {
						f.typing()
						cursor = (cursor + firstInt(k.Name == key.NameUpArrow, -1, 1) + len(rows)) % len(rows)
						list.scrollTo(cursor)
					}
				}
			}
			before := query
			f.text("Search presets", &query, opt{icon: "search", hint: "Platform, task or command"})
			if before != query {
				refresh()
			}
		}), fix(225, func(f *form) {
			value := platform
			if value == "" && detected == "" {
				value = allPlatforms
			}
			f.choose("Platform", value, platforms, func(s string) {
				platform = s
				refresh()
			})
		}))
		f.note(plural(len(rows), "1 preset", "presets") + " · Click a preset to add its commands for review. Nothing runs yet.")
		h := min(390, f.rest(130))
		y := f.next(h)
		f.outline(f.x, y, f.w, h, 6, f.base, f.border)
		if len(rows) == 0 {
			f.text1(f.x+12, y+4, f.w-24, 36, f.sub, "No matches. Try a shorter search or choose All platforms.")
			return
		}
		f.choices(list, f.x+2, y+2, f.w-4, h-4, &cursor, func(c canvas, n int) {
			v := rows[n]
			w, height := f.w-13, list.heights[n]
			if cursor == n {
				c.box(0, 0, w, height, 4, c.active)
			}
			c.hit("compare-preset-"+digits(n), 0, 0, w, height, v.platform+" · "+v.name+"\n"+v.commands, func() {
				if n < len(rows) && rows[n] == v {
					cursor = n
					u.submit(d)
				}
			})
			label := min(c.textW(v.platform)+6, w*2/5)
			c.strong(12, 3, w-label-58, 21, c.fg, v.name)
			c.small(w-label-32, 3, label, 21, c.sub, v.platform)
			c.icon("plus", w-23, 7, 13, c.accent)
			for j, line := range strings.Split(v.commands, "\n") {
				c.mono(12, 24+17*j, w-24, 17, c.sub, line)
			}
			c.box(10, height-1, w-20, 1, 0, c.border)
		})
	}
	d.ready = func() string {
		if cursor < 0 || cursor >= len(rows) {
			return "Choose a matching preset."
		}
		return ""
	}
	d.ok("Add to commands", func() error {
		text := rows[cursor].appendTo(p.targets[i].Commands)
		if _, err := app.CompareCommands(text); err != nil {
			return err
		}
		p.targets[i].Commands = text
		*filter = platform
		return nil
	})
}
