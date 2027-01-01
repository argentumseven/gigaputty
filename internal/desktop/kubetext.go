package desktop

import (
	"image"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// What kubectl has printed in a terminal can be opened from there. The menu of
// the right button offers only what fits what it is opened on.

const (
	kubeRows = 400 // of a selection that are read
	kubeMost = 8   // tiles at once
)

// kubeText reads what is selected, or else the line at a place.
func (t *tab) kubeText(p image.Point) app.KubeText {
	var x app.KubeText
	s := &t.info.Session
	if t.vt == nil || t.played || t.info.State != "open" && s.Kube.Show == "" {
		return x
	}
	if s.Protocol != model.ProtoSSH && s.Protocol != "" && s.Protocol != model.ProtoLocal && s.Protocol != model.ProtoKube {
		return x
	}
	p.Y = max(-t.vt.ScrollbackLen(), min(t.rows-1, p.Y))
	x.Command = t.commandOf(p.Y)
	asked := automation.ReadKubeCommand(x.Command).Asked || s.Kube.Show != "" || t.underHead(p.Y)
	read := func(row int, a, b image.Point) int {
		line, _, end, at := t.joined(row, t.wraps, a, b)
		from, to := at[0], at[1]+1
		if from < 0 {
			from = 0 // the selection began above this line
		}
		if to == 0 {
			to = len(line)
		}
		x.Things = automation.KubeThings(x.Things, t.kubeLine(line, asked, from, to))
		return end + 1
	}
	if t.selected {
		a, b := t.from, t.to
		if b.Y < a.Y || b.Y == a.Y && b.X < a.X {
			a, b = b, a
		}
		if p.Y >= a.Y && p.Y <= b.Y {
			if b.X == 0 && b.Y > a.Y { // up to the start of a line
				b = image.Pt(t.cols-1, b.Y-1)
			}
			for y, n := a.Y, 0; y <= b.Y && n < kubeRows; n++ {
				y = read(y, a, b)
			}
			return x
		}
	}
	read(p.Y, p, p)
	return x
}

// kubeLine knows in addition how a log tab begins its lines.
func (t *tab) kubeLine(line string, asked bool, from, to int) []automation.KubeThing {
	k := t.info.Session.Kube
	if k.Show == "logs" && !strings.HasPrefix(line, "── ") {
		kind, name, _ := automation.KubeWorkload(k.Workload)
		if kind == "pod" {
			return []automation.KubeThing{{Kind: kind, Name: name, Namespace: k.Namespace}}
		}
		end, _, _ := strings.Cut(line, " ")
		if !automation.KubeSafe(end) {
			return nil
		}
		return []automation.KubeThing{{Kind: "pod", Name: end, End: true}}
	}
	return automation.KubeLine(line, asked, from, to)
}

// underHead looks for the head of the list that a row is in, because an alias
// does not tell that it runs kubectl.
func (t *tab) underHead(row int) bool {
	for y, end := row, max(row-kubeRows, -t.vt.ScrollbackLen()); y >= end; {
		line, from, _, _ := t.joined(y, t.wraps)
		if strings.TrimSpace(line) == "" {
			return false
		}
		if automation.KubeHead(line) {
			return true
		}
		y = from - 1
	}
	return false
}

// commandOf is the line in which the command was given that printed a row.
func (t *tab) commandOf(row int) string {
	line, _, _ := t.givenAt(row)
	return line
}

// kubeItems are the entries for what stands at a place. Without anything of a
// cluster there are none.
func (u *UI) kubeItems(t *tab, x app.KubeText) []entry {
	if x.Things[0].Kind == "ingress" {
		var items []entry
		for _, h := range x.Things[0].Hosts[:min(4, len(x.Things[0].Hosts))] {
			items = append(items, entry{name: "Open " + h, icon: "link", run: func() { u.OpenURL(h) }})
		}
		return items
	}
	one, many := x.Things[0], len(x.Things) > 1
	if app.KubeFromText(&t.info.Session, t.info.Temporary) != nil {
		if t.info.Session.Protocol == model.ProtoLocal {
			return nil
		}
		return []entry{{name: firstIf(one.Kind == "secret" && !many, "Show the values of "+one.Name, "Open "+kubeCalled(x.Things)+" in a new tile"), note: "Save this session first", icon: "server", off: true}}
	}
	open := func(list []automation.KubeThing, fn func(model.Session)) func() {
		return func() {
			fetch(u, func() (app.KubeTargets, error) {
				return u.a.KubeTargets(t.info.ID, app.KubeText{Command: x.Command, Things: list})
			}, func(r app.KubeTargets) {
				run := func() {
					for _, s := range r.Sessions {
						fn(s)
					}
				}
				if r.Doubt != "" {
					u.confirm("Is this the same cluster?", r.Doubt, "Open "+kubeCalled(list), run)
					return
				}
				run()
			})
		}
	}
	view := func(show string) func(model.Session) {
		return func(s model.Session) { u.launch(viewOf(s, show), t.info.Private) }
	}
	tile := func(s model.Session) { u.launch(s, t.info.Private) }
	switch {
	case one.Kind == "node" && !many:
		return []entry{{name: "Connect to " + one.Name, icon: "plus", run: open(x.Things, tile)}}
	case one.Kind == "service" && !many:
		var items []entry
		for _, n := range one.Ports[:min(4, len(one.Ports))] {
			items = append(items, entry{name: "Open port " + strconv.Itoa(n) + " of " + one.Name, icon: "tunnel", run: open(x.Things, func(s model.Session) {
				s = viewOf(s, "port")
				s.Name, s.Kube.Port = s.Name+":"+strconv.Itoa(n), n
				u.launch(s, t.info.Private)
			})})
		}
		return items
	}
	if one.Kind == "secret" && !many {
		return []entry{{name: "Show the values of " + one.Name + "…", icon: "key", run: open(x.Things, u.kubeSecret)}}
	}
	// Of several lines, only those that have pods.
	list := slices.DeleteFunc(slices.Clone(x.Things), func(x automation.KubeThing) bool {
		return !slices.Contains([]string{"pod", "deployment", "statefulset", "daemonset"}, x.Kind)
	})
	if len(list) == 0 {
		return nil
	}
	one, many = list[0], len(list) > 1
	running := slices.DeleteFunc(slices.Clone(list), func(x automation.KubeThing) bool { return x.State != "" && x.State != "Running" && x.Ready == 0 })
	if len(list) > kubeMost {
		return []entry{{name: "Open " + kubeCalled(list) + " in new tiles", note: "At most " + strconv.Itoa(kubeMost) + " at once", icon: "server", off: true}}
	}
	var items []entry
	done := one.State == "Succeeded" || one.State == "Completed"
	// A name alone, as in the answer to kubectl apply, does not tell how it is.
	unknown := one.Want == 0 && one.State == "" && t.info.Session.Protocol != model.ProtoKube
	if !many && !done && (one.Ready < one.Want || unknown) {
		items = append(items, entry{name: firstIf(unknown, "Check "+kubeCalled(list)+" for problems", "Why "+kubeCalled(list)+" is not ready…"), icon: "help", run: open(list, func(s model.Session) { u.kubeWhy(s, t.info.Private) })})
	}
	if len(running) > 0 {
		items = append(items, entry{name: firstIf(len(running) > 1, "Shells in ", "Shell in ") + kubeCalled(running), icon: "server", run: open(running, tile)})
	}
	if k := t.info.Session.Kube; k.Show != "logs" || k.Workload != "pod/"+one.Name { // it would be the same tab again
		items = append(items, entry{name: "Follow the logs of " + kubeCalled(list), icon: "note", run: open(list, view("logs"))})
	}
	if len(running) == 1 && !many && u.showTool("files") {
		items = append(items, entry{name: "Files of " + kubeCalled(running), icon: "files", run: open(running, func(s model.Session) {
			if u.launch(s, t.info.Private); u.pane != "files" {
				u.togglePane("files")
			}
		})})
	}
	crashed := one.Ready < one.Want
	if one.Kind == "pod" {
		crashed = one.Restarts > 0 || slices.Contains([]string{"", "Error", "OOMKilled"}, one.State)
	}
	if !many && (crashed || one.Want == 0) {
		items = append(items, entry{name: "Logs before the crash of " + kubeCalled(list), icon: "bell", run: open(list, u.crashOf)})
	}
	if one.Kind != "pod" && !many {
		items = append(items, entry{name: "What changed last in " + one.Name, icon: "layout-cols", run: open(list, u.kubeChanges)})
	}
	return items
}

// kubeCalled names one thing, or tells how many there are.
func kubeCalled(list []automation.KubeThing) string {
	switch x := list[0]; {
	case len(list) > 1:
		kind := x.Kind
		for _, y := range list {
			if y.Kind != kind {
				return strconv.Itoa(len(list)) + " workloads"
			}
		}
		return strconv.Itoa(len(list)) + " " + kind + "s"
	case x.End:
		return "pod " + x.Name
	default:
		return x.Name
	}
}
