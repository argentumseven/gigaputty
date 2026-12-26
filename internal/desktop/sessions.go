package desktop

import (
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/importer"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func (u *UI) serial() {
	open := func(name string) {
		u.session(model.Session{Protocol: "serial", Serial: model.SerialOptions{Device: name, Baud: 9600, DataBits: 8, StopBits: "1", Parity: "none", Flow: "none"}})
	}
	d := u.menu("Serial console")
	d.item("serial", "Enter device name", "9600 baud · 8N1", func() { u.finish(d); open("") })
	fetch(u, u.a.SerialPorts, func(ports []transport.SerialPort) {
		for _, p := range ports {
			d.item("serial", p.Name, strings.TrimSpace(p.Product+" "+p.USB+" "+p.SerialNumber), func() { u.finish(d); open(p.Name) })
		}
	})
}

func entered(f *field) *string {
	if f == nil || f.value() == "" {
		return nil
	}
	v := f.value()
	return &v
}

func (u *UI) sessionOptions(s model.Session) {
	d := u.show(s.Name)
	d.item("run", "Connect", s.Host, func() { u.finish(d); u.launch(s, false) })
	d.item("private", "Open private session", "", func() { u.finish(d); u.launch(s, true) })
	d.item("edit", "Edit session", "", func() { u.finish(d); u.session(s) })
	d.item("copy", "Duplicate session", "", func() {
		u.finish(d)
		fetch(u, func() (model.Session, error) { return u.a.DuplicateSession(s.ID) }, u.session)
	})
	d.item("trash", "Delete session", "", func() {
		u.confirm("Delete session?", s.Name+"\nThis also removes the session’s own saved credentials.", "Delete", func() { u.finish(d); u.task(func() error { return u.a.DeleteSessions([]string{s.ID}) }) })
	})
}

func (u *UI) newFolder() {
	d := u.show("New folder")
	name := d.edit("Folder", "", "Parent/child")
	d.ok("Create", func() error { return u.a.AddFolder(name.value()) })
}

func (u *UI) folder(path string) {
	d := u.show(path)
	name := d.edit("Folder", path, "")
	d.item("add", "Add session", "", func() { u.finish(d); u.session(model.Session{Folder: path}) })
	d.item("trash", "Delete folder and sessions", "", func() {
		u.confirm("Delete folder?", "All sessions and their credentials in "+path+" and its subfolders will be deleted.", "Delete", func() { u.finish(d); u.task(func() error { return u.a.DeleteFolder(path) }) })
	})
	d.ok("Rename", func() error { return u.a.RenameFolder(path, name.value()) })
}

func (u *UI) importDialog() {
	d := u.menu("Import sessions")
	for _, src := range []struct{ key, name string }{{"csv", "CSV file"}, {"openssh", "OpenSSH configuration"}, {"ini", "Folder with one .ini file per session"}, {"xml", "XML settings export"}, {"reg", "PuTTY registry export"}, {"putty", "PuTTY on this computer"}} {
		d.item("upload", src.name, "", func() {
			u.finish(d)
			read := func(path string) {
				fetch(u, func() (importer.Result, error) { return u.a.ImportSessions(src.key, path) }, func(r importer.Result) {
					p := u.show("Review import")
					p.note(fmt.Sprintf("%d sessions · %d button bars · %d highlighting sets · %d host keys", len(r.Sessions), len(r.Bars), len(r.Rules), len(r.Hosts)))
					if len(r.Warnings) > 0 {
						p.area("Warnings", strings.Join(r.Warnings, "\n"), true)
					}
					folder := p.edit("Destination folder", "", "Top level")
					selected := map[string]*field{}
					for _, s := range r.Sessions {
						selected[s.ID] = p.toggle(s.Name+"   "+s.Host, r.Known[s.ID] == "")
					}
					p.ok("Import", func() error {
						var skip []string
						for id, f := range selected {
							if !f.check {
								skip = append(skip, id)
							}
						}
						dir := folder.value()
						u.task(func() error { return u.a.AddImport(r, skip, dir) })
						return nil
					})
				})
			}
			if src.key == "putty" {
				read("")
				return
			}
			u.picker(src.name, "", src.key == "ini", false, false, func(p []string) {
				if len(p) > 0 {
					read(p[0])
				}
			})
		})
	}
}

func (u *UI) exportSessions() {
	u.picker("Export sessions without secrets", "sessions.csv", false, false, true, func(p []string) {
		if len(p) > 0 {
			u.task(func() error { return u.a.ExportSessions(p[0], nil) })
		}
	})
}
