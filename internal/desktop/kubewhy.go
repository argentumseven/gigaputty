package desktop

import (
	"strconv"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// kubeWhy tells in one place what would take kubectl get, describe, events and
// logs to find out.
func (u *UI) kubeWhy(s model.Session, private bool) {
	fetch(u, func() ([]automation.Trouble, error) { return u.a.KubeWhy(s.Kube) }, func(list []automation.Trouble) {
		if len(list) == 0 {
			u.toast(s.Name + ": nothing is wrong that the cluster knows of.")
			return
		}
		d := u.show("What is wrong with " + s.Name)
		d.width, d.no = 620, "Close"
		d.body = func(f *form) {
			for i, t := range list {
				title := "The cluster makes no pods"
				if n := len(t.Pods); n > 0 {
					title = strings.Join(t.Pods[:min(3, n)], ", ") + firstIf(n > 3, " and "+strconv.Itoa(n-3)+" more", "")
				}
				if i > 0 || len(list) > 1 || len(t.Pods) != 1 || t.Pods[0] != s.Name {
					f.head(title, "")
				}
				for _, r := range t.Reasons {
					f.warns(r.Title)
					f.gap = 5
					if r.Log {
						f.code(r.Text)
					} else {
						f.plain(r.Text)
					}
					f.gap = 14
				}
			}
		}
		d.left = []btn{{name: "Copy", icon: "copy", fn: func() { u.copy(whyText(s, list)) }}, {name: "Follow the logs", icon: "note", fn: func() {
			u.finish(d)
			u.launch(viewOf(s, "logs"), private)
		}}}
	})
}

// whyText is the same for a ticket.
func whyText(s model.Session, list []automation.Trouble) string {
	var b strings.Builder
	b.WriteString(s.Kube.Namespace + "/" + s.Name + "\n")
	for _, t := range list {
		b.WriteString("\n" + first(strings.Join(t.Pods, ", "), "No pods are made") + "\n")
		for _, r := range t.Reasons {
			b.WriteString("  " + r.Title + "\n")
			for l := range strings.Lines(r.Text) {
				b.WriteString("    " + strings.TrimRight(l, "\n") + "\n")
			}
		}
	}
	return b.String()
}

// kubeChanges compares how a workload makes its pods with how it did before.
func (u *UI) kubeChanges(s model.Session) {
	fetch(u, func() ([]automation.Version, error) { return u.a.KubeVersions(s.Kube) }, func(v []automation.Version) {
		var x compareState
		for i, v := range v[:2] {
			var err error
			if x.sides[i], err = newSource(s.Name+" · version "+strconv.Itoa(v.Number)+", "+clock(v.At.Local(), time.Now()), v.Text); err != nil {
				u.problem(err)
				return
			}
		}
		u.comparePanel().replace(x)
		u.openCompare()
	})
}

// kubeSecret shows the values of a secret one by one. They are in this window
// only: in no terminal, log or history, and gone when it closes.
func (u *UI) kubeSecret(s model.Session) {
	fetch(u, func() ([]automation.Secret, error) { return u.a.KubeSecrets(s.Kube) }, func(list []automation.Secret) {
		d := u.show("Values of " + s.Name)
		d.width, d.no = 560, "Close"
		shown := map[string]bool{}
		d.body = func(f *form) {
			for _, v := range list {
				y := f.next(30)
				f.label(f.x, y, f.w-160, 30, 13, f.fg, v.Key, font.Medium)
				if !v.Text {
					f.text1(f.x+f.w-150, y, 150, 30, f.sub, "No text, "+size(int64(v.Size)))
					continue
				}
				f.press(btn{name: firstIf(shown[v.Key], "Hide", "Show"), fn: func() { shown[v.Key] = !shown[v.Key] }}, f.x+f.w-142, y, 66, 29)
				f.press(btn{name: "Copy", fn: func() { u.copy(v.Value) }}, f.x+f.w-70, y, 70, 29)
				f.gap = 6
				if shown[v.Key] {
					if n := strings.Count(strings.TrimRight(v.Value, "\n"), "\n"); n > 0 || len(v.Value) > 60 {
						f.view("", v.Value, min(220, 40+18*(n+len(v.Value)/70)))
					} else {
						f.code(strings.TrimRight(v.Value, "\n"))
					}
				} else {
					f.note("••••••••")
				}
				f.gap = 14
			}
		}
		d.closed = func() {
			clear(list)
			list = nil
		}
	})
}

// kubeBeside offers a shell for a container whose image has none.
func (u *UI) kubeBeside(t *tab) {
	s := t.info.Session
	image := first(u.state.Settings.KubeImage, model.DebugImage)
	d := u.show("A shell beside " + s.Name)
	d.body = func(f *form) {
		f.plain("kubectl debug adds a temporary container with a shell to the pod. It sees the processes of the other one, and its files in /proc/1/root.")
		f.text("Image", &image, opt{mono: true, focus: true, hint: model.DebugImage})
		f.warns("The cluster writes all that is typed and shown in this shell to the log of the container. Type no passwords in it.")
		f.note("The temporary container stays listed in the pod until the pod is replaced. Its shell ends with the tab.")
	}
	d.ready = func() string { return firstIf(strings.TrimSpace(image) == "", "Enter an image", "") }
	d.ok("Open", func() error {
		image = strings.TrimSpace(image)
		if image != first(u.state.Settings.KubeImage, model.DebugImage) {
			u.set(func(v *model.Settings) { v.KubeImage = firstIf(image == model.DebugImage, "", image) })
		}
		x := viewOf(s, "debug")
		x.Kube.Image, x.AutoReconnect = image, false
		if u.launch(x, t.info.Private) != nil {
			u.closeTab(t)
		}
		return nil
	})
}

// readKube has what fits the lines that kubectl has printed.
func (u *UI) readKube(x *spot) []entry {
	if u.isOff("automation") {
		return nil
	}
	text := x.t.kubeText(x.at)
	if len(text.Things) == 0 {
		return nil
	}
	return u.kubeItems(x.t, text)
}
