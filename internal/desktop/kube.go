package desktop

import (
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// What runs in a cluster: its connection, and what can be done with a workload.

// reachedFrom offers the computers that can run kubectl.
func (u *UI) reachedFrom(now string) []option {
	out := options("", "This computer")
	if u.auto.WSL || now == "wsl" {
		out = append(out, option{value: "wsl", name: "Linux on this computer"})
	}
	for _, s := range u.state.Sessions {
		if s.Protocol == model.ProtoSSH || s.Protocol == "" {
			out = append(out, option{value: s.ID, name: strings.Trim(s.Folder+"/"+s.Name, "/")})
		}
	}
	if !slices.ContainsFunc(out, func(o option) bool { return o.value == now }) {
		out = append(out, option{value: now, name: "A session that is gone"})
	}
	return out
}

func knownField(label string, p *string, values []string, hint string) func(*form) {
	return func(f *form) {
		y := f.named(label, 31)
		f.known(p, f.x, y, f.w, values, false, opt{mono: true, hint: hint})
	}
}

// clusters offers what a kubectl knows. It runs only when it is asked for.
func (u *UI) clusters(k model.KubeOptions, p *string) btn {
	return btn{name: "Choose…", fn: func() {
		at := u.anchor
		fetch(u, func() ([]string, error) { return u.a.KubeClusters(k) }, func(list []string) {
			if len(list) == 0 {
				u.say("This kubectl knows no cluster yet.", true)
				return
			}
			var items []entry
			for _, s := range list {
				items = append(items, entry{name: s, kind: 't', on: s == *p, face: monospace, run: func() { *p = s }})
			}
			u.anchor = at
			u.openMenu(items...)
		})
	}}
}

// cluster is the page of a connection to Kubernetes.
func (e *linkEditor) cluster(f *form, w *automationWindow) {
	u, x := w.u, &e.x
	text := func(label string, p *string, hint string) func(*form) {
		return func(f *form) { f.text(label, p, opt{mono: true, hint: hint}) }
	}
	here := x.On == "" || x.On == "wsl"
	f.row(flex(1, 170, func(f *form) { f.text("Name", &x.Name) }),
		flex(1, 210, func(f *form) { f.pick("kubectl runs on", &x.On, u.reachedFrom(x.On)) }),
		flex(1.3, 240, func(f *form) {
			b := u.clusters(model.KubeOptions{On: x.On, Tool: x.Tool, Config: x.Config}, &x.Context)
			y, bw := f.named("Cluster, as kubectl names it", 31), f.widthOf(btn{name: "Choose…"})
			o := opt{mono: true, hint: firstIf(here, "", "The current one")}
			field := f.bind(&x.Context, false, o)
			f.field(field.ed, f.x, y, f.w-bw-6, 31, o)
			f.sync(field, &x.Context)
			f.press(b, f.x+f.w-bw, y, bw, 31)
		}))
	f.row(flex(1, 190, text("Namespaces, empty for all", &x.Namespace, "shop, monitoring")),
		flex(1, 170, knownField("Program", &x.Tool, automation.KubeTools, "kubectl")),
		flex(1, 190, text("Kubeconfig file, optional", &x.Config, firstIf(here, "~/.kube/config", "/etc/rancher/k3s/k3s.yaml"))))
	if here {
		f.note("Every cluster that this kubectl knows works, also Amazon EKS and Azure AKS. The aws and az programs sign in as they do in a terminal. They add a cluster with aws eks update-kubeconfig and az aks get-credentials.")
	} else {
		f.note("kubectl runs on that server and uses the access it has there. Nothing of it is copied to this computer.")
	}
}

// ---- a workload

// workload is the page of a session. An inventory keeps what it says.
func (e *sessionEditor) workload(f *form) {
	k := &e.x.Kube
	for _, o := range f.reachedFrom(k.On) {
		if o.value == k.On {
			f.note("Kubernetes, " + k.Workload + " in " + k.Namespace + ", by way of " + firstIf(k.On == "", "this computer", o.name) + ".")
		}
	}
}

// viewOf is another look at a workload. It is no saved session.
func viewOf(s model.Session, show string) model.Session {
	x := clone(s)
	x.ID, x.Source, x.LoginSteps = "", "", nil
	x.Kube.Show = show
	x.Name += map[string]string{"logs": " logs", "crash": " crash"}[show]
	return x
}

func (u *UI) workloadItems(s model.Session) []entry {
	items := []entry{
		{name: "Follow the logs", icon: "note", run: func() { u.launch(viewOf(s, "logs"), false) }},
		{name: "Logs before the crash", icon: "bell", run: func() { u.crashOf(s) }},
		{name: "Check for problems", icon: "help", run: func() { u.kubeWhy(s, false) }},
		{name: "Open a port…", icon: "tunnel", run: func() { u.kubePort(s) }},
	}
	if kind, _, _ := automation.KubeWorkload(s.Kube.Workload); kind != "pod" {
		items = append(items, entry{name: "What changed last", icon: "layout-cols", run: func() { u.kubeChanges(s) }})
	}
	return items
}

// crashOf opens no tab for a workload that has not crashed.
func (u *UI) crashOf(s model.Session) {
	fetch(u, func() (bool, error) { return u.a.KubeCrashed(s.Kube) }, func(crashed bool) {
		if !crashed {
			u.toast(s.Name + ": " + automation.NoCrash)
			return
		}
		u.launch(viewOf(s, "crash"), false)
	})
}

func (u *UI) kubePort(s model.Session) {
	d := u.show("Open a port of " + s.Kube.Namespace)
	d.width = 460
	var l loader[[]automation.Service]
	chosen, bind := "", 0
	d.body = func(f *form) {
		l.load(u, "services", func() ([]automation.Service, error) { return u.a.KubeServices(s.Kube) })
		var opts []option
		for _, v := range l.value {
			for _, p := range v.Ports {
				id := v.Name + ":" + digits(p.Port)
				opts = append(opts, option{value: id, name: id + firstIf(p.Name != "", ", "+p.Name, "")})
			}
		}
		if chosen == "" && len(opts) > 0 {
			chosen = opts[0].value
		}
		switch {
		case l.err != "":
			f.fails(l.err)
		case l.busy:
			f.note("Asking the cluster…")
		case len(opts) == 0:
			f.note("This namespace has no services to connect to.")
		default:
			f.row(flex(1, 220, func(f *form) { f.pick("Service", &chosen, opts) }), fix(150, func(f *form) {
				f.port("Port on this computer", &bind, opt{mono: true, hint: "Any"})
			}))
			f.note("Only programs on this computer can use it. It ends with its tab.")
		}
	}
	d.ready = func() string { return firstIf(chosen == "", "No service is chosen", "") }
	d.ok("Open", func() error {
		name, port, _ := strings.Cut(chosen, ":")
		x := viewOf(s, "port")
		x.Name, x.Kube.Workload, x.Kube.Bind = chosen, "service/"+name, bind
		for _, r := range port {
			x.Kube.Port = x.Kube.Port*10 + int(r-'0')
		}
		u.launch(x, false)
		return nil
	})
}
