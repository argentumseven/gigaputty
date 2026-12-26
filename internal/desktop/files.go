package desktop

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gioui.org/layout"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// The same local picker is used by the user interface and by backend file
// requests. A cancelled or closed picker must unblock its caller exactly once.
func (u *UI) picker(title, initial string, dirs, many, save bool, accept func([]string)) *dialog {
	d := u.show(title)
	d.cancel = func() { accept(nil) }
	root := initial
	name := ""
	if save || !dirs && initial != "" {
		root, name = filepath.Split(initial)
	}
	if root == "" {
		root, _ = os.UserHomeDir()
	}
	location := d.edit("Folder", root, "")
	var filename *field
	if !dirs {
		filename = d.edit("File name", name, "Select below or enter a path")
	}
	var selected []string
	var navigate func(string)
	d.item("arrow", "Go to folder", "", func() { navigate(location.value()) })
	base := len(d.fields)
	request := 0
	navigate = func(to string) {
		request++
		seq := request
		fetch(u, func() (app.Listing, error) { return u.a.ListLocal(to) }, func(l app.Listing) {
			if seq != request || !slices.Contains(u.modal, d) {
				return
			}
			d.fields = d.fields[:base]
			d.list.Position = layout.Position{}
			location.set(l.Path)
			d.problem = ""
			if l.Parent != l.Path {
				d.item("back", "Parent folder", l.Parent, func() { navigate(l.Parent) })
			}
			for _, e := range l.Entries {
				target := u.a.JoinLocal(l.Path, e.Name)
				if e.Dir {
					d.item("folder", e.Name, "", func() { navigate(target) })
					continue
				}
				if dirs {
					continue
				}
				if many {
					f := d.toggle(e.Name, slices.Contains(selected, target))
					f.change = func() {
						if f.check {
							selected = append(selected, target)
						} else {
							selected = slices.DeleteFunc(selected, func(p string) bool { return p == target })
						}
					}
				} else {
					d.item("file", e.Name, fmt.Sprintf("%d bytes", e.Size), func() {
						filename.set(e.Name)
						if !save {
							u.submit(d)
						}
					})
				}
			}
		})
	}
	navigate(root)
	label := "Open"
	if save {
		label = "Save"
	} else if dirs {
		label = "Choose folder"
	}
	d.ok(label, func() error {
		target := location.value()
		if !dirs {
			if len(selected) > 0 {
				accept(selected)
				return nil
			}
			if filename.value() == "" {
				return errors.New("Choose a file or enter its name")
			}
			target = filename.value()
			if !filepath.IsAbs(target) {
				target = filepath.Join(location.value(), target)
			}
		}
		if target == "" {
			return errors.New("Choose a folder")
		}
		fi, err := os.Stat(target)
		if err != nil && (!save || !os.IsNotExist(err)) {
			return err
		}
		if fi != nil && fi.IsDir() != dirs {
			return errors.New("Choose a valid path")
		}
		if save && fi != nil {
			confirm := u.confirm("Replace existing file?", target, "Replace", func() { accept([]string{target}) })
			confirm.cancel = d.cancel
			confirm.askID = d.askID
		} else {
			accept([]string{target})
		}
		return nil
	})
	return d
}

func (u *UI) guard(t *tab) func() bool {
	id, gen := t.info.ID, t.info.Generation
	return func() bool {
		if u.tabs[id] != t || t.info.Generation != gen || t.info.State != "open" {
			u.toast("Connection changed · operation cancelled")
			return false
		}
		return true
	}
}

func (u *UI) files(t *tab, dir string) {
	id := t.info.ID
	valid := u.guard(t)
	if t.browsing || !valid() {
		return
	}
	t.browsing = true
	go func() {
		l, err := u.a.ListRemote(id, dir)
		u.post(func() {
			if !valid() {
				return
			}
			t.browsing = false
			if err != nil {
				if t.info.Session.Protocol == model.ProtoSSH && dir == "" {
					u.transfer(t, err)
				} else {
					u.info("Cannot browse files  ·  "+t.title(), err.Error())
				}
				return
			}
			u.fileList(t, l)
		})
	}()
}

func (u *UI) fileList(t *tab, l app.Listing) {
	id, valid := t.info.ID, u.guard(t)
	d := u.menu(t.title() + "  ·  " + l.Path)
	d.wide = true
	open := func(to string) {
		u.finish(d)
		if valid() {
			u.files(t, to)
		}
	}
	run := func(work func() error) {
		if !valid() {
			return
		}
		u.task(func() error {
			if err := work(); err != nil {
				return err
			}
			u.post(func() {
				if u.top() == d {
					open(l.Path)
				}
			})
			return nil
		})
	}
	if l.Path != l.Parent {
		d.item("back", "Parent folder", l.Parent, func() { open(l.Parent) })
	}
	d.item("refresh", "Refresh", l.Path, func() { open(l.Path) })
	d.item("folder", "Go to path…", "", func() {
		p := u.show("Go to path")
		f := p.edit("Remote path", l.Path, "")
		p.ok("Go", func() error { open(f.value()); return nil })
	})
	d.item("upload", "Upload files", "Keep both files on name conflicts", func() {
		u.picker("Upload to "+l.Path, "", false, true, false, func(paths []string) {
			if len(paths) > 0 && valid() {
				u.task(func() error { return u.a.Upload(id, paths, l.Path, "rename") })
			}
		})
	})
	d.item("add", "New remote folder", "", func() {
		p := u.show("New folder")
		f := p.edit("Name", "", "")
		p.ok("Create", func() error {
			if !fileName(f.value()) {
				return errors.New("Enter a folder name")
			}
			dst := path.Join(l.Path, f.value())
			run(func() error { return u.a.MakeRemoteDir(id, dst) })
			return nil
		})
	})
	for _, e := range l.Entries {
		if !fileName(e.Name) {
			continue
		}
		target := path.Join(l.Path, e.Name)
		icon := "file"
		desc := fmt.Sprintf("%s    %d bytes", e.Mode, e.Size)
		if e.Dir {
			icon = "folder"
			desc = e.Mode
		}
		d.item(icon, e.Name, desc, func() {
			if !valid() {
				return
			}
			p := u.show(e.Name)
			if e.Dir {
				p.item("folder", "Open folder", "", func() { u.finish(p); open(target) })
			}
			p.item("download", "Download", "Keep both files on name conflicts", func() {
				u.finish(p)
				u.picker("Download "+e.Name, "", true, false, false, func(paths []string) {
					if len(paths) > 0 && valid() {
						u.task(func() error { return u.a.Download(id, []string{target}, paths[0], "rename") })
					}
				})
			})
			if !e.Dir {
				p.item("edit", "View or edit text", "", func() {
					u.finish(p)
					fetch(u, func() (string, error) { return u.a.ReadRemote(id, target) }, func(old string) {
						if !valid() {
							return
						}
						q := u.show(target)
						q.wide = true
						value := q.area("Contents", old, false)
						q.ok("Save", func() error {
							body := value.value()
							run(func() error { return u.a.WriteRemote(id, target, old, body) })
							return nil
						})
					})
				})
			}
			p.item("edit", "Rename", "", func() {
				u.finish(p)
				q := u.show("Rename")
				f := q.edit("Name", e.Name, "")
				q.ok("Rename", func() error {
					if !fileName(f.value()) {
						return errors.New("Enter a file name")
					}
					dst := path.Join(l.Path, f.value())
					run(func() error { return u.a.RenameRemote(id, target, dst) })
					return nil
				})
			})
			p.item("shield", "Permissions", e.Mode, func() {
				u.finish(p)
				q := u.show("Permissions")
				f := q.edit("Octal mode", "", "0644")
				q.ok("Apply", func() error { v := f.value(); run(func() error { return u.a.ChmodRemote(id, target, v) }); return nil })
			})
			p.item("trash", "Delete", "", func() {
				u.confirm("Delete from "+t.title()+"?", target, "Delete", func() { u.finish(p); run(func() error { return u.a.DeleteRemote(id, []string{target}) }) })
			})
		})
	}
}

func fileName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\x00")
}

func (u *UI) tunnels(t *tab) {
	id := t.info.ID
	valid := u.guard(t)
	fetch(u, func() ([]transport.ForwardStatus, error) { return u.a.Tunnels(id) }, func(list []transport.ForwardStatus) {
		if !valid() {
			return
		}
		d := u.menu("Port forwarding")
		d.item("add", "New tunnel", "", func() {
			f := model.PortForward{Kind: "local", BindHost: "127.0.0.1"}
			p := u.show("New SSH tunnel")
			apply := u.fields(p, &f)
			save := p.toggle("Save to this session", false)
			p.ok("Start", func() error {
				if err := apply(); err != nil {
					return err
				}
				keep := save.check
				if valid() {
					u.finish(d)
					u.task(func() error { return u.a.StartTunnel(id, f, keep) })
				}
				return nil
			})
		})
		for _, f := range list {
			d.item("stop", first(f.Name, f.Listening), fmt.Sprintf("%s · %d connections · %s", f.Listening, f.Connections, f.LastError), func() {
				u.confirm("Stop tunnel?", f.Listening, "Stop", func() {
					if valid() {
						u.finish(d)
						u.task(func() error { return u.a.StopTunnel(id, f.ID) })
					}
				})
			})
		}
	})
}
