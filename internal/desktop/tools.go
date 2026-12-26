package desktop

import (
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/serve"
)

func (u *UI) history(t *tab) {
	id := t.info.ID
	valid := u.guard(t)
	fetch(u, func() (app.Commands, error) { return u.a.Commands(id) }, func(c app.Commands) {
		d := u.menu("Command history")
		add := func(list []history.Typed) {
			for i := len(list) - 1; i >= 0; i-- {
				line := list[i]
				d.item("commands", line.Command, strings.TrimSpace(strings.Join([]string{line.User, line.Host, line.Level, strings.Join(line.Path, " · "), line.Dir}, " ")), func() {
					if !valid() {
						return
					}
					u.finish(d)
					u.press(t, model.Button{Label: "Insert command", Action: "insert", Value: line.Command})
				})
			}
		}
		d.item("history", "Ask the device for history…", "", func() {
			if !valid() {
				return
			}
			fetch(u, func() (app.HistoryPlan, error) { return u.a.PlanHistory(id) }, func(plan app.HistoryPlan) {
				p := u.show("Device history")
				p.note(plan.Why)
				p.note(plan.Line)
				for _, source := range plan.Sources {
					p.item("run", source.Name, source.Note, func() {
						u.confirm("Ask the device?", source.Command, "Send", func() {
							if !valid() {
								return
							}
							u.finish(p)
							fetch(u, func() (*app.DeviceHistory, error) { return u.a.AskHistory(id, source.Command, true) }, func(h *app.DeviceHistory) {
								if h != nil {
									add(h.Entries)
									u.toast(fmt.Sprintf("%d commands received", len(h.Entries)))
								}
							})
						})
					})
				}
			})
		})
		d.item("save", "Save command history", "", func() { u.task(func() error { return u.a.SaveCommands(id) }) })
		d.item("trash", "Clear command history", "", func() {
			u.confirm("Clear command history?", t.title(), "Clear", func() { u.finish(d); u.task(func() error { return u.a.PurgeCommands(id, false) }) })
		})
		add(c.List)
	})
}

func (u *UI) logDialog(t *tab) {
	id := t.info.ID
	if t.info.Logging != "" {
		u.confirm("Stop logging?", t.info.Logging, "Stop", func() { u.a.StopLog(id) })
		return
	}
	plan, err := u.a.LogPlan(id)
	if err != nil {
		u.problem(err)
		return
	}
	d := u.show("Session logging")
	apply := u.fields(d, &plan)
	valid := u.guard(t)
	d.ok("Start", func() error {
		if err := apply(); err != nil {
			return err
		}
		if valid() {
			fetch(u, func() (string, error) { return u.a.StartLog(id, plan) }, func(path string) { u.toast("Logging to " + path) })
		}
		return nil
	})
}

func (u *UI) capture(t *tab) {
	id := t.info.ID
	valid := u.guard(t)
	fetch(u, func() (app.ConfigPlan, error) { return u.a.PlanConfig(id) }, func(plan app.ConfigPlan) {
		d := u.show("Save configuration")
		d.note(t.title() + "  ·  " + t.info.Endpoint)
		commands := d.area("Commands to run · one per line", plan.Commands, false)
		location := d.edit("Destination", plan.Path, "")
		exists := u.choice(d, "Existing file", plan.Exists, "both", "replace", "add")
		d.ok("Run and save", func() error {
			plan.Commands = commands.value()
			plan.Path = location.value()
			plan.Exists = exists.value()
			if valid() {
				fetch(u, func() (*app.ConfigSaved, error) { return u.a.SaveConfig(id, plan) }, func(saved *app.ConfigSaved) {
					if saved == nil {
						return
					}
					p := u.show("Saved configuration")
					p.wide = true
					p.area(saved.Path, saved.Text, true)
					if saved.Before != "" {
						p.area("Previous · "+saved.BeforePath, saved.Before, true)
					}
				})
			}
			return nil
		})
	})
}

func (u *UI) scripts() {
	fetch(u, u.a.Scripts, func(list app.ScriptList) {
		d := u.menu("Scripts")
		edit := func(path, text string) {
			p := u.show("Script editor")
			p.wide = true
			name := p.edit("File", path, "script.js or script.py")
			body := p.area("Source", text, false)
			p.ok("Save", func() error {
				loc, s := name.value(), body.value()
				u.finish(d)
				fetch(u, func() (string, error) { return u.a.SaveScript(loc, s) }, func(path string) { u.toast("Saved " + path) })
				return nil
			})
			if t := u.current(); path != "" && t != nil && t.online() {
				p.alt("Run saved…", func() {
					u.finish(p)
					u.finish(d)
					u.press(t, model.Button{Action: "script", Label: "Run saved script?", Value: path, Confirm: true})
				})
			}
		}
		d.item("script", "Python and libraries", "", u.pythonDialog)
		d.item("add", "New script", list.Dir, func() { edit("", "") })
		open := func(file string) {
			fetch(u, func() (string, error) { return u.a.ReadScript(file) }, func(body string) { edit(file, body) })
		}
		d.item("folder", "Open file…", "", func() {
			u.picker("Open script", "", false, false, false, func(p []string) {
				if len(p) > 0 {
					open(p[0])
				}
			})
		})
		for _, s := range list.Files {
			d.item("shell", s.Name, first(s.About, s.Language), func() { open(s.Path) })
		}
	})
}

func (u *UI) pythonDialog() {
	fetch(u, func() (app.PythonInfo, error) { return u.a.Python(), nil }, func(info app.PythonInfo) {
		d := u.show("Python and libraries")
		d.wide = true
		d.note(strings.TrimSpace(info.Version + "  " + info.Path))
		d.note(info.Problem)
		if info.Problem != "" {
			return
		}
		d.note(info.Dir)
		if info.Fetch != "" {
			d.area("Prepare wheels on a connected computer", info.Fetch, true)
		}
		d.item("folder", "Add libraries from a local folder…", "Review wheels before installing", func() {
			u.picker("Select a folder of Python wheels", "", true, false, false, func(paths []string) {
				if len(paths) == 0 {
					return
				}
				fetch(u, func() (*app.LibraryPlan, error) { return u.a.PlanLibraries(paths[0]) }, func(plan *app.LibraryPlan) {
					if plan == nil || len(plan.Items) == 0 {
						u.toast("Libraries already installed")
						return
					}
					p := u.show("Review Python libraries")
					p.wide = true
					p.note("Install only trusted wheels. They can run code with your account’s permissions.")
					for _, lib := range plan.Items {
						title := lib.Name + "  " + lib.Version
						if lib.Was != "" {
							title += "  ·  replaces " + lib.Was
						}
						p.section(title)
						p.note(lib.Summary)
						p.note(lib.Hash)
					}
					p.ok("Install", func() error {
						u.finish(d)
						fetch(u, func() (bool, error) { return true, u.a.InstallLibraries(plan.ID) }, func(bool) { u.pythonDialog() })
						return nil
					})
				})
			})
		})
		for _, pkg := range info.Packages {
			d.section(pkg.Name + "  " + pkg.Version)
			d.note(pkg.Summary)
		}
	})
}

func (u *UI) activity() {
	d := u.menu("Transfers and activity")
	d.item("refresh", "Refresh", "", func() { u.finish(d); u.activity() })
	for _, j := range u.jobs {
		d.item("history", j.Name, fmt.Sprintf("%s · %d / %d  %s", j.State, j.Done, j.Size, j.Error), func() {
			if j.State == "running" {
				u.confirm("Stop job?", j.Name, "Stop", func() { u.a.StopJob(j.ID); u.finish(d) })
			} else {
				u.info(j.Name, first(j.Error, j.State))
			}
		})
	}
	for id, output := range u.runs {
		d.item("shell", first(id, "Script output"), "", func() { u.info("Output", output) })
	}
	fetch(u, func() ([]app.Activity, error) { return u.a.ActivityLog(200) }, func(items []app.Activity) {
		for _, v := range items {
			d.item("history", v.What+"  "+v.Target, v.Time.Local().Format("2006-01-02 15:04")+"   "+v.Result, func() { u.info(v.What, pretty(v)) })
		}
	})
}

func (u *UI) servers() {
	status := u.a.Servers()
	d := u.show("File and syslog servers")
	d.item("download", "TFTP download…", "", func() { u.tftp(false) })
	d.item("upload", "TFTP upload…", "", func() { u.tftp(true) })
	for _, s := range status.Running {
		d.item("stop", strings.ToUpper(s.Kind)+"   "+s.Listening, s.Dir, func() { u.confirm("Stop server?", s.Listening, "Stop", func() { u.a.StopServer(s.Kind); u.finish(d) }) })
	}
	d.item("history", "Server events", "", func() { u.info("Server events", pretty(status.Log)) })
	d.item("add", "Start server…", "", func() {
		p := u.show("Start local server")
		p.note("Keep the loopback address for local access. Other addresses can expose this folder to your network.")
		kind := u.choice(p, "Protocol", "scp", "scp", "ftp", "tftp", "http", "syslog")
		o := serve.Options{Host: "127.0.0.1", Dir: status.Dir, Minutes: 15}
		apply := u.fields(p, &o, "Password", "KeyDir", "Kind")
		pass := p.password("Server password")
		p.ok("Start", func() error {
			if err := apply(); err != nil {
				return err
			}
			o.Password = pass.value()
			o.Kind = kind.value()
			u.finish(d)
			u.task(func() error { return u.a.StartServer(o) })
			return nil
		})
	})
}

func (u *UI) automation() {
	v := u.a.Automation()
	d := u.menu("Automation")
	if v.Problem != "" {
		u.problem(fmt.Errorf("%s", v.Problem))
	}
	d.item("settings", "Local API", v.API.Address, func() {
		p := u.show("Local API")
		cfg := v.API.LocalAPI
		p.note(v.API.Problem)
		apply := u.fields(p, &cfg, "Hash")
		p.item("key", "Replace API token…", "", func() {
			u.confirm("Replace token?", "Clients using the previous token will lose access.", "Replace", func() {
				fetch(u, u.a.NewAPIToken, func(token string) { q := u.show("Copy now · new API token"); q.area("", token, true) })
			})
		})
		p.ok("Apply", func() error {
			if err := apply(); err != nil {
				return err
			}
			return u.a.SetLocalAPI(app.APIChange{On: &cfg.On, Port: &cfg.Port, Read: &cfg.Read, Open: &cfg.Open, Send: &cfg.Send, Files: &cfg.Files})
		})
	})
	d.item("refresh", firstIf(v.Schedules, "Pause inventory schedules", "Resume inventory schedules"), "", func() {
		u.confirm("Change inventory schedules?", "Applies to the saved inventory connections.", "Apply", func() { u.problem(u.a.SetInventorySchedules(!v.Schedules)); u.finish(d) })
	})
	editConn := func(c model.Connection) {
		c = clone(c)
		p := u.show("Automation connection")
		apply := u.fields(p, &c)
		pass := p.password("Secret · leave blank to keep")
		p.ok("Save", func() error {
			if err := apply(); err != nil {
				return err
			}
			secret := entered(pass)
			u.finish(d)
			u.task(func() error { _, err := u.a.SaveConnection(c, secret); return err })
			return nil
		})
		if c.ID != "" {
			p.item("run", "Test saved connection", "", func() {
				fetch(u, func() (string, error) { return u.a.CheckConnection(c.ID, false) }, func(text string) { u.info("Connection test", text) })
			})
			u.connectionActions(p, clone(c))
			p.alt("Delete", func() {
				u.confirm("Delete connection?", c.Name, "Delete", func() { u.finish(p); u.finish(d); u.task(func() error { return u.a.DeleteConnection(c.ID) }) })
			})
		}
	}
	d.item("add", "New connection", "", func() { editConn(model.Connection{Kind: "ansible"}) })
	for _, c := range v.Connections {
		d.item("link", c.Name, c.Kind+"  ·  "+c.Health.State, func() { editConn(c.Connection) })
	}
	editReq := func(r model.Request) {
		r = clone(r)
		p := u.show("HTTP request")
		apply := u.fields(p, &r)
		pass := p.password("Secret · leave blank to keep")
		p.ok("Save", func() error {
			if err := apply(); err != nil {
				return err
			}
			secret := entered(pass)
			u.finish(d)
			u.task(func() error { _, err := u.a.SaveRequest(r, secret); return err })
			return nil
		})
		if r.ID != "" {
			p.item("run", "Send saved request…", r.URL, func() {
				u.confirm("Send saved request?", r.Method+" "+r.URL, "Send", func() {
					id := ""
					if t := u.current(); t != nil {
						id = t.info.ID
					}
					request := r
					u.task(func() error {
						answer, err := u.a.SendRequest(request.ID, id)
						if err == nil {
							u.post(func() { u.info(request.Name, pretty(answer)) })
						}
						return err
					})
				})
			})
			p.alt("Delete", func() {
				u.confirm("Delete request?", r.Name, "Delete", func() { u.finish(d); u.finish(p); u.task(func() error { return u.a.DeleteRequest(r.ID) }) })
			})
		}
	}
	d.item("add", "New HTTP request", "", func() { editReq(model.Request{Method: "GET", Confirm: true}) })
	for _, r := range v.Requests {
		d.item("globe", r.Name, r.Method+"  "+r.URL, func() { editReq(r.Request) })
	}
	editTrigger := func(t model.Trigger) {
		p := u.show("Trigger")
		apply := u.fields(p, &t)
		p.ok("Save", func() error {
			if err := apply(); err != nil {
				return err
			}
			_, err := u.a.SaveTrigger(t)
			if err == nil {
				u.finish(d)
			}
			return err
		})
		if t.ID != "" {
			p.alt("Delete", func() {
				u.confirm("Delete trigger?", t.Name, "Delete", func() { u.finish(p); u.finish(d); u.problem(u.a.DeleteTrigger(t.ID)) })
			})
		}
	}
	d.item("add", "New trigger", "", func() { editTrigger(model.Trigger{}) })
	for _, t := range u.state.Triggers {
		d.item("flash", t.Name, t.Pattern, func() { editTrigger(t) })
	}
}
