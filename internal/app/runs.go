package app

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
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
}

// run starts something and passes on its output as "run" events.
func (a *App) run(l *link, key, name string, e Activity, fn func(context.Context, automation.Watch) (automation.Result, error)) string {
	r := &Run{Link: l.ID, Key: key, Name: name, State: "running", Start: time.Now()}
	var mu sync.Mutex
	var text strings.Builder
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
			for {
				flush()
				select {
				case <-stop:
					return
				case <-time.After(100 * time.Millisecond):
				}
			}
		})
		res, err := fn(ctx, automation.Watch{
			Text: func(s string) { mu.Lock(); text.WriteString(s); dirty = true; mu.Unlock() },
			Note: func(s string) { mu.Lock(); r.Note = s; dirty = true; mu.Unlock() },
		})
		close(stop)
		wg.Wait()
		mu.Lock()
		switch {
		case ctx.Err() != nil || errors.Is(err, context.Canceled):
			res = automation.Result{State: "stopped", Text: or(res.Text, "Stopped")}
		case err != nil:
			res = automation.Result{State: "failed", Text: err.Error()}
			text.WriteString("\n" + err.Error() + "\n")
		}
		r.State, r.End, dirty = res.State, time.Now(), true
		if r.State == "running" { // it goes on without us
			r.State = "stopped"
		}
		r.Note = strings.Trim(r.Note+", "+res.Text, ", ")
		mu.Unlock()
		flush()
		e.Failed, e.Result = res.State == "failed", res.Text
		a.note(e)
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
	// Playbooks do not know about their last run, but the log does.
	log, _ := a.ActivityLog(2000)
	c, _ := a.connection(id)
	for i := range list {
		for _, e := range log {
			if t := &list[i]; t.State == "" && c.URL == "" && e.Source == c.Name && (e.What == "Playbook run" || e.What == "Playbook dry run") && strings.HasPrefix(e.Target, t.ID+" on ") {
				t.At, t.Text, t.State = e.Time, e.Result, "ok"
				if e.Failed {
					t.State = "failed"
				} else if strings.HasPrefix(e.Result, "Changed") {
					t.State = "changed"
				} else if e.Result == "Stopped" {
					t.State = "stopped"
				}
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
	what := "Playbook run"
	if launch.DryRun {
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
	return a.run(l, launch.Template, name, Activity{What: what, Target: target + " on " + on}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
		return l.ansible.Launch(ctx, launch, w)
	}), nil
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
	return a.run(l, workspace, "Plan for "+name, Activity{What: "Plan started", Target: name}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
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
	return a.run(l, workspace, "Apply to "+name, Activity{What: "Plan applied", Target: name + ", " + plan}, func(ctx context.Context, w automation.Watch) (automation.Result, error) {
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
