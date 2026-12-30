package app

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/fault"
)

// Run is an event about something that a tool does: a playbook, a plan.
type Run struct {
	ID    string    `json:"id"`
	Link  string    `json:"link"`
	Key   string    `json:"key"` // template or workspace
	Name  string    `json:"name"`
	State string    `json:"state"` // running, ok, changed, waiting, failed, stopped
	Note  string    `json:"note"`
	Add   string    `json:"add"` // more output
	Start time.Time `json:"start"`
	End   time.Time `json:"end,omitzero"`
	// Remote is the number that the run has on the server.
	Remote string `json:"remote,omitempty"`
}

// keptRun is a run of this program with what it printed. It stays in memory
// until the program ends and is never written to a disk, because the output of
// a playbook may have anything in it. Servers keep their runs themselves.
type keptRun struct {
	automation.Past
	link, key, remote string
	detail            automation.Detail
	size              int
}

const (
	maxRuns     = 40
	maxRunText  = 2 << 20
	maxRunsSize = 48 << 20
)

func (a *App) keepRun(r *keptRun) {
	if r.remote != "" { // only what the server does not know
		return
	}
	if n := len(r.detail.Output) - maxRunText; n > 0 {
		r.detail.Output = "…\n" + strings.ToValidUTF8(r.detail.Output[n:], "")
	}
	r.size = len(r.detail.Output)
	if b, err := json.Marshal(r.detail.Report); err == nil {
		r.size += len(b)
	}
	a.links.runsMu.Lock()
	defer a.links.runsMu.Unlock()
	a.links.runs = append([]*keptRun{r}, a.links.runs...)
	total := 0
	for i, x := range a.links.runs {
		if total += x.size; i > 0 && (i >= maxRuns || total > maxRunsSize) {
			clear(a.links.runs[i:])
			a.links.runs = a.links.runs[:i]
			break
		}
	}
}

// PastRuns lists the runs of a template or workspace, the latest first.
func (a *App) PastRuns(id, key string) ([]automation.Past, error) {
	list := []automation.Past{}
	a.links.runsMu.Lock()
	for _, r := range a.links.runs {
		if r.link == id && r.key == key {
			list = append(list, r.Past)
		}
	}
	a.links.runsMu.Unlock()
	there, err := use(a, id, func(ctx context.Context, l *link) ([]automation.Past, error) {
		if k := l.keeper(); k != nil {
			return k.Runs(ctx, key)
		}
		return nil, nil
	})
	if err != nil && len(list) == 0 {
		return nil, err
	}
	list = append(list, there...)
	slices.SortStableFunc(list, func(a, b automation.Past) int { return b.At.Compare(a.At) })
	return list, nil
}

// RunDetail tells what a run printed and did.
func (a *App) RunDetail(id, key, run string) (*automation.Detail, error) {
	a.links.runsMu.Lock()
	for _, r := range a.links.runs {
		if r.link == id && r.key == key && r.ID == run {
			defer a.links.runsMu.Unlock()
			d := r.detail
			return &d, nil
		}
	}
	a.links.runsMu.Unlock()
	return use(a, id, func(ctx context.Context, l *link) (*automation.Detail, error) {
		if k := l.keeper(); k != nil {
			return k.Detail(ctx, key, run)
		}
		return nil, errors.New("this run is not kept any more")
	})
}

// forgetPlans removes the files of plans that wait on this computer or another.
// Nobody can apply them after the program has ended, and they have secrets in
// them.
func (a *App) retirePlans(id string) error {
	a.links.mu.Lock()
	c := a.links.plans[id]
	delete(a.links.plans, id)
	delete(a.links.open, id)
	a.links.mu.Unlock()
	if c == nil {
		return nil
	}
	return c.Forget(quietly(a.ctx))
}

func (a *App) forgetPlans() {
	a.links.mu.Lock()
	var ids []string
	for id := range a.links.plans {
		ids = append(ids, id)
	}
	a.links.mu.Unlock()
	for _, id := range ids {
		if err := a.retirePlans(id); err != nil {
			a.shell.Emit("notice", map[string]any{"text": err.Error()})
		}
	}
}

func (l *link) keeper() automation.Keeper {
	if k, ok := l.ansible.(automation.Keeper); ok {
		return k
	}
	k, _ := l.terraform.(automation.Keeper)
	return k
}

// run starts something and passes on its output as "run" events.
func (a *App) run(l *link, key, name, kind string, e Activity, fn func(context.Context, automation.Watch) (automation.Result, error)) string {
	r := &Run{Link: l.ID, Key: key, Name: name, State: "running", Start: time.Now()}
	var mu sync.Mutex
	var text, all strings.Builder
	var report *automation.Report
	dirty, ready := true, make(chan struct{})
	flush := func() {
		mu.Lock()
		defer mu.Unlock()
		if dirty {
			x := *r
			x.Add = text.String()
			text.Reset()
			dirty = false
			a.shell.Emit("run", x)
		}
	}
	e.Source = l.Name
	j := a.start(a.ctx, "", "run", name, func(ctx context.Context, _ *job) error {
		<-ready
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Go(func() {
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for {
				flush()
				select {
				case <-stop:
					return
				case <-tick.C:
				}
			}
		})
		watch := automation.Watch{
			Text: func(s string) {
				mu.Lock()
				defer mu.Unlock()
				text.WriteString(s)
				dirty = true
				if all.WriteString(s); all.Len() > 2*maxRunText {
					rest := all.String()[all.Len()-maxRunText:]
					all.Reset()
					all.WriteString(rest)
				}
			},
			Note:   func(s string) { mu.Lock(); r.Note = s; dirty = true; mu.Unlock() },
			ID:     func(s string) { mu.Lock(); r.Remote = s; dirty = true; mu.Unlock() },
			Report: func(x *automation.Report) { mu.Lock(); report = x; mu.Unlock() },
		}
		// Catch the tool before leaving the run. Always stop the flusher,
		// finish the visible run and record the failure as well as the job.
		var res automation.Result
		err := fault.Catch(func() (err error) {
			defer func() { close(stop); wg.Wait() }()
			res, err = fn(ctx, watch)
			return err
		})
		failure, crashed := errors.AsType[*fault.Error](err)
		mu.Lock()
		if crashed {
			report = nil
		}
		switch {
		case res.State == "failed" && res.Text != "" && ctx.Err() != nil:
			// A controller can keep running after the operator presses Stop.
			text.WriteString("\n" + res.Text + "\n")
			all.WriteString("\n" + res.Text + "\n")
		case !crashed && (ctx.Err() != nil || errors.Is(err, context.Canceled)):
			res = automation.Result{State: "stopped", Text: or(res.Text, "Stopped")}
		case err != nil:
			res = automation.Result{State: "failed", Text: err.Error()}
			text.WriteString("\n" + err.Error() + "\n")
			all.WriteString("\n" + err.Error() + "\n")
		}
		r.State, r.End, dirty = res.State, time.Now(), true
		if r.State == "running" { // it goes on without us
			r.State = "detached"
		}
		r.Note = strings.Trim(r.Note+", "+res.Text, ", ")
		past := automation.Past{ID: r.ID, Kind: kind, State: r.State, Text: res.Text, At: r.Start, Seconds: r.End.Sub(r.Start).Seconds()}
		if err != nil && res.State == "failed" {
			past.Text = "Failed"
		}
		a.keepRun(&keptRun{Past: past, link: l.ID, key: key, remote: r.Remote, detail: automation.Detail{Output: all.String(), Report: report}})
		mu.Unlock()
		flush()
		e.Failed, e.Result = res.State == "failed", res.Text
		a.note(e)
		if crashed {
			return failure
		}
		return nil // the window shows how it ended
	})
	r.ID = j.ID
	close(ready)
	return j.ID
}

// ---- Ansible

func (l *link) needAnsible() error {
	if l.ansible == nil {
		return errors.New(l.Name + " is no Ansible connection")
	}
	return nil
}

func (a *App) Templates(id string) ([]automation.Template, error) {
	list, err := use(a, id, func(ctx context.Context, l *link) ([]automation.Template, error) {
		if err := l.needAnsible(); err != nil {
			return nil, err
		}
		return l.ansible.Templates(ctx)
	})
	if err != nil {
		return nil, err
	}
	// Keep display details in memory, never reconstruct them from logged paths.
	a.links.runsMu.Lock()
	defer a.links.runsMu.Unlock()
	for i := range list {
		t := &list[i]
		for _, r := range a.links.runs {
			if t.State == "" && r.link == id && r.key == t.ID {
				t.At, t.Text, t.State = r.At, r.Text, r.State
				break
			}
		}
	}
	return list, nil
}

func (a *App) Template(id, template string) (*automation.TemplateDetail, error) {
	return use(a, id, func(ctx context.Context, l *link) (*automation.TemplateDetail, error) {
		if err := l.needAnsible(); err != nil {
			return nil, err
		}
		return l.ansible.Template(ctx, template)
	})
}

// RunTemplate starts a job template or a playbook and returns the run.
func (a *App) RunTemplate(id, name string, launch automation.Launch) (string, error) {
	l, err := a.link(a.ctx, id)
	if err != nil {
		return "", err
	}
	if err := l.needAnsible(); err != nil {
		return "", err
	}
	what, kind := "Playbook run", ""
	if launch.DryRun {
		kind = "dry run"
		name, what = name+", dry run", "Playbook dry run"
	}
	on := strings.Join(launch.Hosts, ", ")
	if len(launch.Hosts) == 0 {
		on = "all hosts of the template"
	}
	target := launch.Template
	if l.URL != "" {
		target = name
	}
	return a.run(l, launch.Template, name, kind, Activity{What: what, Target: target + " on " + on}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
		w.Authorize = func(hosts []automation.Known, check bool) error {
			return a.authorizePlaybook(ctx, launch.Template, hosts, launch.All, check)
		}
		return l.ansible.Launch(ctx, launch, w)
	}), nil
}

// Both interfaces use the inventory resolved by the runner. A non-production
// alias must not hide another production session for the same target.
func (a *App) authorizePlaybook(ctx context.Context, template string, hosts []automation.Known, all, check bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	prod := map[string]bool{}
	for _, s := range tree.Sessions {
		if s.Production {
			prod[strings.ToLower(s.Host)], prod[strings.ToLower(s.Name)] = true, true
		}
	}
	for _, t := range a.allTabs() {
		s := t.info().Session
		if s.Production {
			prod[strings.ToLower(s.Host)], prod[strings.ToLower(s.Name)] = true, true
		}
	}
	delete(prod, "")
	var names, production []string
	for _, h := range hosts {
		names = append(names, h.Name)
		if prod[strings.ToLower(h.Name)] || prod[strings.ToLower(h.Addr)] {
			production = append(production, h.Name)
		}
	}
	if !all && len(production) == 0 {
		return nil
	}
	target := strings.Join(names, ", ")
	if all {
		target = "all hosts selected by the template or playbook"
	}
	text := "This run can change " + target + "."
	if check {
		text = "Check mode targets " + target + ". Tasks can override check mode and make real changes."
	}
	if len(production) > 0 {
		text += "\nProduction hosts include " + strings.Join(production, ", ") + "."
	}
	var ok bool
	if err := a.ask(ctx, "", "confirm", map[string]any{"title": "Run " + template + "?", "text": text, "ok": "Run", "danger": true}, &ok); err != nil {
		return err
	}
	if !ok {
		return errors.New("playbook run declined")
	}
	return ctx.Err()
}

// ---- Terraform

func (l *link) needTerraform() error {
	if l.terraform == nil {
		return errors.New(l.Name + " is no Terraform connection")
	}
	return nil
}

func (a *App) Workspaces(id string) ([]automation.Workspace, error) {
	return use(a, id, func(ctx context.Context, l *link) ([]automation.Workspace, error) {
		if err := l.needTerraform(); err != nil {
			return nil, err
		}
		return l.terraform.Workspaces(ctx)
	})
}

func (a *App) Plan(id, workspace string) (*automation.Plan, error) {
	return use(a, id, func(ctx context.Context, l *link) (*automation.Plan, error) {
		if err := l.needTerraform(); err != nil {
			return nil, err
		}
		return l.terraform.Plan(ctx, workspace)
	})
}

// StartPlan makes a new plan. It is not applied by itself.
func (a *App) StartPlan(id, workspace, name string) (string, error) {
	l, err := a.link(a.ctx, id)
	if err != nil {
		return "", err
	}
	if err := l.needTerraform(); err != nil {
		return "", err
	}
	return a.run(l, workspace, "Plan for "+name, "plan", Activity{What: "Plan started", Target: name}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
		return l.terraform.Start(ctx, workspace, w)
	}), nil
}

// ApplyPlan applies a plan that waits. One that destroys something needs the
// name of the workspace, typed by hand.
func (a *App) ApplyPlan(id, workspace, name, plan, typed string) (string, error) {
	l, err := a.link(a.ctx, id)
	if err != nil {
		return "", err
	}
	if err := l.needTerraform(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	p, err := l.terraform.Plan(ctx, workspace)
	if err != nil {
		return "", err
	}
	if p.Run != plan || !p.Apply {
		return "", errors.New("this plan is not waiting any more. Look at the workspace again")
	}
	if (p.Destroy > 0 || !p.Known) && strings.TrimSpace(typed) != name {
		return "", errors.New("type " + name + " to apply a plan that destroys something")
	}
	return a.run(l, workspace, "Apply to "+name, "apply", Activity{What: "Plan applied", Target: name + ", " + plan}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
		return l.terraform.Apply(ctx, workspace, plan, w)
	}), nil
}

func (a *App) DiscardPlan(id, workspace, name, plan string) error {
	_, err := use(a, id, func(ctx context.Context, l *link) (bool, error) {
		if err := l.needTerraform(); err != nil {
			return false, err
		}
		err := l.terraform.Discard(ctx, workspace, plan)
		e := Activity{Source: l.Name, What: "Plan discarded", Target: name + ", " + plan}
		if err != nil {
			e.Failed, e.Result = true, err.Error()
		}
		a.note(e)
		return err == nil, err
	})
	return err
}
