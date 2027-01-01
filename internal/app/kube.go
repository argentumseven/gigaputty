package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// Clusters: kubectl does the work, on a server that is reached over SSH or on
// this computer. Nothing of its access is kept here.

func (a *App) kube(k model.KubeOptions, own bool) (*automation.Kube, error) {
	run, err := a.runnerOn(k.On, own)
	if err != nil {
		return nil, err
	}
	return &automation.Kube{Run: run, Tool: k.Tool, Config: k.Config, Context: k.Context}, nil
}

func askKube[T any](a *App, k model.KubeOptions, fn func(context.Context, *automation.Kube) (T, error)) (out T, err error) {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	x, err := a.kube(k, false)
	if err != nil {
		return out, err
	}
	return fn(ctx, x)
}

// KubeCrashed tells whether a workload has a log from before a crash.
func (a *App) KubeCrashed(k model.KubeOptions) (bool, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) (bool, error) {
		c, err := x.Crash(ctx, k.Namespace, k.Workload, k.Selector)
		return c != nil, err
	})
}

// KubeServices lists what can be reached in the namespace of a workload.
func (a *App) KubeServices(k model.KubeOptions) ([]automation.Service, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]automation.Service, error) {
		return x.Services(ctx, k.Namespace, k.Selector)
	})
}

// KubeClusters lists the clusters that a kubectl knows.
func (a *App) KubeClusters(k model.KubeOptions) ([]string, error) {
	return askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]string, error) { return x.Clusters(ctx) })
}

func checkKube(c *model.Connection) error {
	c.Context, c.Config, c.Tool = strings.TrimSpace(c.Context), strings.TrimSpace(c.Config), strings.TrimSpace(c.Tool)
	if here := c.On == "" || c.On == onWSL; here && c.Context == "" {
		// The current one changes whenever someone switches in a terminal.
		return errors.New("choose the cluster")
	}
	return nil
}

func kubeOf(c *model.Connection, run automation.Runner) *automation.Kube {
	return &automation.Kube{Run: run, Tool: c.Tool, Config: c.Config, Context: c.Context, Namespaces: automation.Regions(c.Namespace)}
}

// kubeSession turns a session into one for a workload.
func kubeSession(l *link, h *automation.Host, f *model.Fill, s *model.Session) {
	s.Protocol, s.Host, s.Port, s.Username, s.CredentialID = model.ProtoKube, "", 0, "", ""
	s.Folder = strings.Trim(f.Folder+"/"+h.Below, "/")
	s.Kube = model.KubeOptions{On: l.On, Tool: l.Tool, Config: l.Config, Context: l.Context, Namespace: h.Addr["namespace"], Workload: h.Addr["workload"], Selector: h.Addr["selector"]}
	if k, ok := l.inventory.(*automation.Kube); ok {
		s.Kube.Context = k.Context
	}
}

// insideShell is a better shell where there is one. kubectl does not pass on
// what kind of terminal this is. The mark finds the shell again, see leavePod.
const insideShell = `export TERM=xterm-256color GIGAPUTTY_TAB=%s; command -v bash >/dev/null 2>&1 && exec bash; exec sh`

// A cluster leaves a shell running whose terminal is gone, with all the rights
// that it has. So each process of the tab gets what a closed terminal means to
// it: a hangup, which what was started with nohup outlives.
const insideEnd = `for p in /proc/[0-9]*; do grep -qs GIGAPUTTY_TAB=%s "$p/environ" && kill -HUP "${p#/proc/}"; done`

// kubeExec is the command for a shell in a container.
func kubeExec(k *model.KubeOptions, how ...string) ([]string, error) {
	if _, _, ok := automation.KubeWorkload(k.Workload); !ok || !automation.KubeSafe(k.Namespace) {
		return nil, errKubeName
	}
	return append(append([]string{"exec"}, how...), "-n", k.Namespace, k.Workload, "--", "sh", "-c"), nil
}

// kubeShell is a terminal in a container.
type kubeShell struct {
	transport.Conn
	files *podSet // of the same container
	leave func()
	once  sync.Once
}

func (c *kubeShell) ExitStatus() int {
	if e, ok := c.Conn.(transport.Exiter); ok {
		return e.ExitStatus()
	}
	return -1
}

func (c *kubeShell) Close() error {
	err := c.Conn.Close()
	c.once.Do(c.leave)
	return err
}

// leavePod ends what a closed tab has left in a container.
func (a *App) leavePod(k model.KubeOptions, id string, how ...string) {
	args, err := kubeExec(&k, how...)
	if err != nil {
		return
	}
	a.links.leaving.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(a.ctx), 15*time.Second)
		defer cancel()
		if x, err := a.kube(k, true); err == nil {
			x.Lines(ctx, func(string) {}, append(args, fmt.Sprintf(insideEnd, id))...)
		}
	})
}

// aPod is the one of a workload where a shell makes most sense.
func aPod(list []automation.Pod) string {
	best, at := "", 0
	for _, p := range list {
		n := 1
		if p.Status == "Running" {
			n++
			if ready, all, _ := strings.Cut(p.Ready, "/"); ready == all {
				n++
			}
		}
		if n > at {
			best, at = p.Name, n
		}
	}
	return best
}

var errKubeName = errors.New("the namespace or the workload has a name that no cluster allows")

// openKube opens what a session of a cluster shows.
func (a *App) openKube(ctx context.Context, o *transport.Options) (transport.Conn, error) {
	k := o.Session.Kube
	if k.View() {
		return a.openKubeView(ctx, o)
	}
	if kind, name, _ := automation.KubeWorkload(k.Workload); kind != "pod" {
		list, err := askKube(a, k, func(ctx context.Context, x *automation.Kube) ([]automation.Pod, error) {
			return x.Pods(ctx, k.Namespace, k.Workload, k.Selector)
		})
		if err != nil {
			return nil, err
		}
		pod := aPod(list)
		if pod == "" {
			return nil, errors.New("no pod of " + name + " runs now")
		}
		k.Workload = "pod/" + pod
	}
	id := store.NewID()
	args, err := kubeExec(&k, "-it")
	inside, where := fmt.Sprintf(insideShell, id), []string(nil)
	if k.Show == "debug" {
		args, where, err = a.kubeDebug(ctx, &k)
		inside = fmt.Sprintf(debugShell, id)
	}
	if err != nil {
		return nil, err
	}
	args = append(append(automation.KubeCommand(k.Tool, k.Config, k.Context, true), args...), inside)
	conn, err := a.openKubeShell(ctx, o, args)
	if err != nil {
		return nil, err
	}
	var runs atomic.Bool
	look, stop := context.WithCancel(a.ctx)
	files := &podSet{ctx: look, feed: func(ctx context.Context, in io.Reader, out io.Writer, script string) error {
		x, err := a.kube(k, true)
		if err != nil {
			return err
		}
		args, err := kubeExec(&k, append([]string{"-i"}, where...)...)
		if err != nil {
			return err
		}
		// A container beside another one takes a moment until it runs.
		for began := time.Now(); where != nil && !runs.Load(); {
			err := x.Lines(ctx, func(string) {}, append(args[:len(args):len(args)], "exit 0")...)
			if runs.Store(err == nil); err == nil {
				break
			}
			if !notYet.MatchString(err.Error()) || time.Since(began) > 30*time.Second {
				return err
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(700 * time.Millisecond):
			}
		}
		return x.Feed(ctx, in, out, append(args, script)...)
	}}
	if where != nil {
		files.start = insideOther
	}
	return &kubeShell{Conn: conn, files: files, leave: func() {
		stop()
		go files.close()
		a.leavePod(k, id, where...)
	}}, nil
}

// debugShell is a shell beside a container whose image has none. It begins in
// the files of that container, if the cluster lets it see them.
const debugShell = `export TERM=xterm-256color GIGAPUTTY_TAB=%s; cd /proc/1/root 2>/dev/null; exec sh`

// insideOther has the files of the container that it stands beside.
const insideOther = "/proc/1/root"

var kubeImage = regexp.MustCompile(`^[a-zA-Z0-9][\w.\-/:@]*$`)

// notYet is what kubectl says until a container runs.
var notYet = regexp.MustCompile(`is not valid for pod|container not found|ContainerCreating|PodInitializing`)

// kubeDebug is the command for such a shell. where leads to its container.
func (a *App) kubeDebug(ctx context.Context, k *model.KubeOptions) (args, where []string, err error) {
	if !kubeImage.MatchString(k.Image) {
		return nil, nil, errors.New("enter the image for the shell, such as " + model.DebugImage)
	}
	_, pod, ok := automation.KubeWorkload(k.Workload)
	if !ok || !automation.KubeSafe(k.Namespace) {
		return nil, nil, errKubeName
	}
	x, err := a.kube(*k, false)
	if err != nil {
		return nil, nil, err
	}
	beside, err := x.Container(ctx, k.Namespace, pod)
	if err != nil {
		return nil, nil, err
	}
	name := "gigaputty-" + strings.ToLower(store.NewID()[:6])
	if !automation.KubeSafe(name) {
		return nil, nil, errKubeName
	}
	return []string{"debug", "-it", "-n", k.Namespace, k.Workload, "--image=" + k.Image, "--target=" + beside, "--container=" + name, "--profile=general", "--", "sh", "-c"}, []string{"-c", name}, nil
}

func (a *App) openKubeShell(ctx context.Context, o *transport.Options, args []string) (transport.Conn, error) {
	k := o.Session.Kube
	s, x := *o.Session, *o
	x.Session = &s
	if k.On == "" || k.On == onWSL {
		s.Protocol = model.ProtoLocal
		switch {
		case k.On == onWSL:
			s.Local = model.LocalOptions{Command: "wsl.exe", Args: []string{"-e", "sh", "-lc", automation.InHome(args)}}
		case runtime.GOOS == "windows":
			s.Local = model.LocalOptions{Command: args[0], Args: args[1:]}
		default:
			s.Local = model.LocalOptions{Command: "sh", Args: []string{"-lc", automation.InHome(args)}}
		}
		return transport.Open(ctx, &x)
	}
	on, err := a.session(k.On)
	if err != nil {
		return nil, errors.New("the SSH session that leads to this cluster does not exist any more")
	}
	s.Protocol, s.SSH = model.ProtoSSH, model.SSHOptions{Command: automation.Login(automation.InHome(args))}
	var conn transport.Conn
	err = a.withSSH(ctx, *on, true, func(c *transport.SSHClient) (err error) {
		conn, err = transport.OpenShared(c, &x)
		return err
	})
	return conn, err
}

// kubeView is a tab to read only, such as a log. What is typed there goes
// nowhere, and neither does what a terminal answers to the text in it.
type kubeView struct {
	*io.PipeReader
	info transport.Info
	stop context.CancelFunc
	over chan struct{}
	code atomic.Int32
}

func (c *kubeView) Info() transport.Info  { return c.info }
func (c *kubeView) Resize(int, int) error { return nil }
func (c *kubeView) ExitStatus() int       { return int(c.code.Load()) }

func (c *kubeView) Write(b []byte) (int, error) { return len(b), nil }

func (c *kubeView) Close() error {
	c.stop()
	err := c.PipeReader.Close()
	select { // what it opened is closed then
	case <-c.over:
	case <-time.After(2 * time.Second):
	}
	return err
}

// openKubeView shows what fn says until that ends.
func (a *App) openKubeView(ctx context.Context, o *transport.Options) (transport.Conn, error) {
	k := o.Session.Kube
	var client *transport.SSHClient
	c := &kubeView{info: transport.Info{Protocol: model.ProtoLocal, Remote: "kubectl"}, over: make(chan struct{})}
	if k.On != "" && k.On != onWSL {
		on, err := a.session(k.On)
		if err != nil {
			return nil, errors.New("the SSH session that leads to this cluster does not exist any more")
		}
		if err := a.withSSH(ctx, *on, true, func(x *transport.SSHClient) error {
			if !x.Alive() {
				return errNotConnected
			}
			client, c.info = x, x.Info()
			return nil
		}); err != nil {
			return nil, err
		}
	}
	x, err := a.kube(k, true)
	if err != nil {
		return nil, err
	}
	var show func(context.Context, func(string)) error
	switch k.Show {
	case "logs":
		show = func(ctx context.Context, say func(string)) error { return kubeLogs(ctx, x, &k, say) }
	case "crash":
		show = func(ctx context.Context, say func(string)) error { return kubeCrash(ctx, x, &k, say) }
	case "port":
		if show, err = a.kubePort(ctx, x, &k, client); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown view " + k.Show)
	}
	ctx, c.stop = context.WithCancel(a.ctx)
	r, w := io.Pipe()
	c.PipeReader = r
	go func() {
		defer close(c.over)
		defer c.stop()
		err := show(ctx, func(s string) { io.WriteString(w, s+"\r\n") })
		switch {
		case ctx.Err() != nil || err == nil:
		case client != nil && !client.Alive():
			c.code.Store(-1) // the tab may connect again
		default:
			c.code.Store(1)
			io.WriteString(w, note(automation.CleanLog(strings.ReplaceAll(err.Error(), "\n", " ")))+"\r\n")
		}
		w.Close()
	}()
	return c, nil
}

func note(s string) string { return "\x1b[90m" + s + "\x1b[0m" }

// kubeCrash shows what the container that crashed last wrote until then, and
// at the end, where the reader is, how it ended.
func kubeCrash(ctx context.Context, x *automation.Kube, k *model.KubeOptions, say func(string)) error {
	c, err := x.Crash(ctx, k.Namespace, k.Workload, k.Selector)
	if err != nil {
		return err
	}
	if c == nil {
		say(note("── " + automation.NoCrash))
		return nil
	}
	lines := 0
	err = x.Lines(ctx, func(s string) { lines++; say(automation.CleanLog(s)) }, c.Log(k.Namespace)...)
	if err == nil && lines == 0 {
		say(note("── It wrote nothing."))
	}
	say("\x1b[31m── " + c.String() + "\x1b[0m")
	return err
}

// The colors of the pods, without those that mean good and bad.
var podColors = []string{"36", "35", "34", "96", "95", "94"}

// kubeLogs puts the end of its name before each line of a pod. That is what
// the pods of a workload differ in, and a pod cannot write in another's name.
func kubeLogs(ctx context.Context, x *automation.Kube, k *model.KubeOptions, say func(string)) error {
	kind, _, _ := automation.KubeWorkload(k.Workload)
	names := map[string]string{}
	return x.Follow(ctx, automation.Logs{Namespace: k.Namespace, Workload: k.Workload, Selector: k.Selector}, func(l automation.LogLine) {
		switch {
		case l.Pod == "":
			say(note("── " + l.Text))
			return
		case kind == "pod":
			say(l.Text)
			return
		}
		p, ok := names[l.Pod]
		if !ok {
			p = l.Pod
			if kind != "statefulset" {
				p = p[strings.LastIndexByte(p, '-')+1:]
			}
			p = "\x1b[" + podColors[len(names)%len(podColors)] + "m" + p + "\x1b[0m "
			names[l.Pod] = p
		}
		say(p + l.Text)
	})
}

var forwardingFrom = regexp.MustCompile(`Forwarding from (127\.[\d.]+):(\d+)`)

// kubePort opens a way to a service of the cluster that ends with its tab.
func (a *App) kubePort(ctx context.Context, x *automation.Kube, k *model.KubeOptions, client *transport.SSHClient) (func(context.Context, func(string)) error, error) {
	kind, name, ok := automation.KubeWorkload(k.Workload)
	if !ok || kind != "service" || k.Port < 1 || k.Port > 65535 || k.Bind < 0 || k.Bind > 65535 {
		return nil, errors.New("choose a service and its port")
	}
	list, err := x.Services(ctx, k.Namespace, "")
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(s automation.Service) bool { return s.Name == name })
	if i < 0 {
		return nil, errors.New("there is no service " + name + " in " + k.Namespace + " any more")
	}
	here := ownAddress(k.On, k.Config, k.Context, k.Namespace, k.Workload)
	tell := func(say func(string), at, by string) {
		for _, s := range []string{"http://" + at, "  leads to port " + itoa(k.Port) + " of " + name + " in " + k.Namespace, by, "", "Only programs on this computer can use it. It ends with this tab."} {
			say(s)
		}
	}
	// forward has kubectl lead to the service from a port where it runs.
	forward := func(ctx context.Context, at string, bind int, ready func(port int) error) error {
		from := ""
		if bind > 0 {
			from = itoa(bind)
		}
		var failed error
		ctx, stop := context.WithCancel(ctx)
		defer stop()
		err := x.Lines(ctx, func(s string) {
			if m := forwardingFrom.FindStringSubmatch(s); m != nil && failed == nil {
				n, _ := strconv.Atoi(m[2])
				if failed = ready(n); failed != nil {
					stop()
				}
			}
		}, "port-forward", "--address="+at, "-n", k.Namespace, k.Workload, from+":"+itoa(k.Port))
		if failed != nil {
			return failed
		}
		return err
	}
	if client == nil {
		return func(ctx context.Context, say func(string)) error {
			return forward(ctx, here, k.Bind, func(port int) error {
				tell(say, here+":"+itoa(port), "  through kubectl")
				return nil
			})
		}, nil
	}
	spec := model.PortForward{ID: "kube-" + store.NewID(), Kind: "local", BindHost: here, BindPort: k.Bind, DestHost: list[i].IP, DestPort: k.Port}
	open := func(say func(string), by string) error {
		if err := client.Forwards.Start(spec); err != nil {
			return err
		}
		for _, f := range client.Forwards.List() {
			if f.ID == spec.ID {
				tell(say, f.Listening, by)
			}
		}
		return nil
	}
	direct := spec.DestHost != "" && reaches(ctx, client, spec.DestHost, spec.DestPort)
	return func(ctx context.Context, say func(string)) error {
		defer client.Forwards.Stop(spec.ID)
		if !direct {
			// The server is none of the cluster, or the service has no address
			// of its own.
			spec.DestHost = "127.0.0.1"
			return forward(ctx, usualAddress, 0, func(port int) error {
				spec.DestPort = port
				return open(say, "  through the SSH connection and kubectl")
			})
		}
		if err := open(say, "  through the SSH connection"); err != nil {
			return err
		}
		gone := make(chan struct{})
		go func() { client.Wait(); close(gone) }()
		select {
		case <-ctx.Done():
			return nil
		case <-gone:
			return errNotConnected
		}
	}, nil
}

func reaches(ctx context.Context, c *transport.SSHClient, host string, port int) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	n, err := c.DialContext(ctx, "tcp", net.JoinHostPort(host, itoa(port)))
	if err == nil {
		n.Close()
	}
	return err == nil
}
