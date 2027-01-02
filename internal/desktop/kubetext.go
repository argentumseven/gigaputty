package desktop

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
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
	x.Command, x.Set = t.commandOf(p.Y), t.kubeSet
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
func (u *UI) kubeItems(at *spot, x app.KubeText) []entry {
	t := at.t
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
		if items := u.kubeUnsaved(at, x); len(items) > 0 {
			return items
		}
		return []entry{{name: firstIf(one.Kind == "secret" && !many, "Show the values of "+one.Name, "Open "+kubeCalled(x.Things)+" in a new tile"), note: "Save this session first", icon: "server", off: true}}
	}
	// Where kubectl needs a password or is another user's, a tile can still
	// pass the question on. instead is nil for what needs more than a tile.
	openOr := func(list []automation.KubeThing, fn func(model.Session), instead func()) func() {
		return func() {
			done := u.waiting("kubectl on " + t.title())
			fetchOr(u, func() (app.KubeTargets, error) {
				defer done()
				return u.a.KubeTargets(t.info.ID, app.KubeText{Command: x.Command, Things: list, Set: x.Set})
			}, func(r app.KubeTargets, err error) {
				run := func() {
					for _, s := range r.Sessions {
						fn(s)
					}
				}
				if err != nil {
					if !automation.KubeClosed(err) {
						u.problem(err)
						return
					}
					if run = instead; run == nil {
						if u.inTerminal(at, x, list, true) != nil {
							err = fmt.Errorf("%w A shell and the logs open all the same.", err)
						}
						u.problem(err)
						return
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
	open := func(list []automation.KubeThing, fn func(model.Session)) func() { return openOr(list, fn, nil) }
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
	list := kubeRunnable(x.Things)
	if len(list) == 0 {
		return nil
	}
	one, many = list[0], len(list) > 1
	running := kubeRunning(list)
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
		items = append(items, entry{name: firstIf(len(running) > 1, "Shells in ", "Shell in ") + kubeCalled(running), icon: "server", run: openOr(running, tile, u.inTerminal(at, x, running, false))})
	}
	if k := t.info.Session.Kube; k.Show != "logs" || k.Workload != "pod/"+one.Name { // it would be the same tab again
		items = append(items, entry{name: "Follow the logs of " + kubeCalled(list), icon: "note", run: openOr(list, view("logs"), u.inTerminal(at, x, list, true))})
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

// inTerminal opens things of a cluster with the kubectl of the terminal, each in a
// tile that can ask for a password. It is nil where there is no such tile.
func (u *UI) inTerminal(at *spot, x app.KubeText, list []automation.KubeThing, logs bool) func() {
	if !u.through(at.t) || !at.home() {
		return nil
	}
	// That the account itself cannot do it is known by then.
	as, _, ok := at.asThere(pointed.Thing{Tool: firstIf(strings.Contains(automation.ReadKubeCommand(x.Command).Tool, "sudo "), "sudo kubectl", "kubectl")})
	if !ok {
		return nil
	}
	id := at.t.info.ID
	return func() {
		for _, one := range list {
			fetch(u, func() (app.TabInfo, error) { return app.KubeBeside(u.a, id, x.Command, as, one, logs) }, func(i app.TabInfo) { u.add(i) })
		}
	}
}

// kubeUnsaved are the entries for a connection that is not saved. Nothing looks
// into the cluster first, as that would sign in again.
func (u *UI) kubeUnsaved(at *spot, x app.KubeText) (items []entry) {
	list := kubeRunnable(x.Things)
	if len(list) == 0 || len(list) > kubeMost {
		return nil
	}
	running := kubeRunning(list)
	if run := u.inTerminal(at, x, running, false); run != nil && len(running) > 0 {
		items = append(items, entry{name: firstIf(len(running) > 1, "Shells in ", "Shell in ") + kubeCalled(running), icon: "server", run: run})
	}
	if run := u.inTerminal(at, x, list, true); run != nil {
		items = append(items, entry{name: "Follow the logs of " + kubeCalled(list), icon: "note", run: run})
	}
	return items
}

// kubeRunnable are those of several lines that have pods.
func kubeRunnable(list []automation.KubeThing) []automation.KubeThing {
	return slices.DeleteFunc(slices.Clone(list), func(x automation.KubeThing) bool {
		return !slices.Contains([]string{"pod", "deployment", "statefulset", "daemonset"}, x.Kind)
	})
}

func kubeRunning(list []automation.KubeThing) []automation.KubeThing {
	return slices.DeleteFunc(slices.Clone(list), func(x automation.KubeThing) bool { return x.State != "" && x.State != "Running" && x.Ready == 0 })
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
