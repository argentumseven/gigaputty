package desktop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Populating a dialog is offline. Discovery and controller operations each
// have an explicit action, including on previously configured connections.
func (u *UI) connectionActions(d *dialog, c model.Connection) {
	id := c.ID
	switch c.Kind {
	case model.ConnAnsible:
		d.item("script", "Browse playbooks…", c.Name, func() {
			fetch(u, func() ([]automation.Template, error) { return u.a.Templates(id) }, func(list []automation.Template) {
				p := u.menu("Playbooks")
				for _, template := range list {
					p.item("script", template.Name, first(template.Playbook, template.About), func() {
						fetch(u, func() (*automation.TemplateDetail, error) { return u.a.Template(id, template.ID) }, func(v *automation.TemplateDetail) { u.playbook(id, v) })
					})
				}
			})
		})
	case model.ConnTerraform:
		d.item("grid", "Browse Terraform workspaces…", c.Name, func() {
			fetch(u, func() ([]automation.Workspace, error) { return u.a.Workspaces(id) }, func(list []automation.Workspace) {
				p := u.menu("Terraform workspaces")
				for _, w := range list {
					p.item("grid", w.Name, w.State, func() { u.plan(id, w) })
				}
			})
		})
	}
	if c.Kind != model.ConnVault {
		d.item("search", "Preview live inventory", c.Name, func() {
			fetch(u, func() (app.Explored, error) { return u.a.Explore(id, c.Fills, true) }, func(v app.Explored) { u.info(fmt.Sprintf("%d inventory entries", v.Total), pretty(v)) })
		})
		d.item("refresh", "Refresh inventory", "", func() {
			u.confirm("Refresh saved inventory?", c.Name, "Refresh", func() {
				fetch(u, func() (int, error) { return u.a.Refresh(id) }, func(n int) { u.toast(fmt.Sprintf("%d sessions found", n)) })
			})
		})
	}
}

func (u *UI) past(id, key string) {
	fetch(u, func() ([]automation.Past, error) { return u.a.PastRuns(id, key) }, func(list []automation.Past) {
		d := u.menu("Past runs")
		for _, r := range list {
			d.item("history", r.At.Local().Format("2006-01-02 15:04")+"  "+r.State, r.Text, func() {
				fetch(u, func() (*automation.Detail, error) { return u.a.RunDetail(id, key, r.ID) }, func(detail *automation.Detail) { u.info("Run report", pretty(detail)) })
			})
		}
	})
}

func (u *UI) playbook(id string, v *automation.TemplateDetail) {
	d := u.show(v.Name)
	d.note(v.About)
	d.item("history", "Past runs", "", func() { u.past(id, v.ID) })
	dry, diff := &field{}, &field{}
	if v.DryRun {
		dry = d.toggle("Dry run", true)
	}
	if v.Diff {
		diff = d.toggle("Include differences", false)
	}
	answers := map[string]*field{}
	for _, q := range v.Questions {
		name := first(q.Label, q.Variable)
		d.note(q.About)
		switch {
		case q.Password:
			answers[q.Variable] = d.password(name)
		case len(q.Choices) > 0:
			answers[q.Variable] = u.choice(d, name, q.Default, q.Choices...)
		default:
			answers[q.Variable] = d.edit(name, q.Default, "")
		}
	}
	all := d.toggle("All hosts in this template", false)
	hosts := map[string]*field{}
	if v.Limit {
		for _, h := range v.Hosts {
			hosts[h.Name] = d.toggle(h.Name+"  "+h.Addr, false)
		}
	}
	d.ok("Review", func() error {
		l := automation.Launch{Template: v.ID, All: all.check, DryRun: dry.check, Diff: diff.check, Answers: map[string]string{}}
		for _, q := range v.Questions {
			value := answers[q.Variable].value()
			if value == "" && q.Required {
				return errors.New("Complete " + q.Label)
			}
			l.Answers[q.Variable] = value
		}
		for _, h := range v.Hosts {
			if f := hosts[h.Name]; f != nil && f.check {
				l.Hosts = append(l.Hosts, h.Name)
			}
		}
		if l.All == (len(l.Hosts) > 0) {
			return errors.New("Choose individual hosts or explicitly select all hosts")
		}
		target := firstIf(l.All, "All hosts", strings.Join(l.Hosts, ", "))
		u.confirm(firstIf(l.DryRun, "Start dry run?", "Run playbook?"), v.Name+"\n"+target, "Run", func() { fetch(u, func() (string, error) { return u.a.RunTemplate(id, v.Name, l) }, u.runStarted) })
		return nil
	})
}

func (u *UI) runStarted(id string) { u.toast("Started · " + id); u.activity() }
func (u *UI) plan(id string, w automation.Workspace) {
	fetch(u, func() (*automation.Plan, error) { return u.a.Plan(id, w.ID) }, func(plan *automation.Plan) {
		d := u.show(w.Name)
		d.wide = true
		d.item("history", "Past runs", "", func() { u.past(id, w.ID) })
		if plan == nil || !plan.Apply && !plan.Discard {
			if plan != nil {
				d.note(plan.Text)
				if plan.Output != "" {
					d.area("Output", plan.Output, true)
				}
			}
			d.ok("Plan", func() error {
				fetch(u, func() (string, error) { return u.a.StartPlan(id, w.ID, w.Name) }, u.runStarted)
				return nil
			})
			return
		}
		d.note(fmt.Sprintf("%s\n%d additions · %d changes · %d deletions", plan.Text, plan.Add, plan.Change, plan.Destroy))
		d.area("Review plan", plan.Output, true)
		if plan.Discard {
			d.alt("Discard", func() {
				u.confirm("Discard plan?", w.Name, "Discard", func() { u.finish(d); u.task(func() error { return u.a.DiscardPlan(id, w.ID, w.Name, plan.Run) }) })
			})
		}
		if plan.Apply {
			typed := d.edit("Type the workspace name to apply", "", w.Name)
			d.ok("Review", func() error {
				if typed.value() != w.Name {
					return errors.New("Enter the exact workspace name")
				}
				u.confirm("Apply Terraform plan?", w.Name+"\n"+plan.Text, "Apply", func() {
					fetch(u, func() (string, error) { return u.a.ApplyPlan(id, w.ID, w.Name, plan.Run, w.Name) }, u.runStarted)
				})
				return nil
			})
		}
	})
}
