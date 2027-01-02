package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
)

// KubeText is what the output of a tab says about a cluster.
type KubeText struct {
	Command string                 `json:"command"` // the line in which it was given, with its prompt
	Things  []automation.KubeThing `json:"things"`
	// Set tells that someone has typed KUBECONFIG= in the terminal before.
	Set bool `json:"set,omitempty"`
}

// KubeTargets are the sessions that lead to what an output names.
type KubeTargets struct {
	Sessions []model.Session `json:"sessions"`
	Doubt    string          `json:"doubt,omitempty"` // why it could be another cluster
}

// KubeFromText tells whether a session can lead to what its output names, which
// needs a way to the same computer that is not the terminal itself.
func KubeFromText(s *model.Session, temporary bool) error {
	switch s.Protocol {
	case model.ProtoKube:
		return nil
	case model.ProtoSSH, "":
		if s.ID == "" || temporary {
			return errors.New("save this session first")
		}
		return nil
	case model.ProtoLocal:
		if s.Local.Command == "" || slices.Contains(shellNames, programName(s.Local.Command)) || isWSL(s) {
			return nil
		}
	}
	return errors.New("kubectl cannot be reached beside this terminal")
}

// Other programs, such as aws for a remote shell, show the output of another
// computer.
var shellNames = []string{"sh", "bash", "zsh", "fish", "dash", "ash", "ksh", "rbash", "tmux", "pwsh", "powershell", "cmd", "nu"}

func programName(s string) string {
	s = strings.ToLower(s[strings.LastIndexAny(s, `/\\`)+1:])
	return strings.TrimSuffix(s, ".exe")
}

func isWSL(s *model.Session) bool { return programName(s.Local.Command) == onWSL }

const kubePatience = 25 * time.Second

var errKubeOther = errors.New("this command names an access of its own, such as another kubeconfig. Add that one under Automation, Connection, Kubernetes, and its workloads open from the sidebar")

// KubeTargets looks up in the cluster what the output of a tab names. Nothing
// of the text is taken for true but the names, and those only if they exist.
func (a *App) KubeTargets(tab string, x KubeText) (out KubeTargets, err error) {
	t, err := a.tab(tab)
	if err != nil {
		return out, err
	}
	info := t.info()
	s := info.Session
	if err := KubeFromText(&s, info.Temporary); err != nil {
		return out, err
	}
	// kubectl tries again and again while a cluster does not answer.
	ctx, cancel := context.WithTimeout(a.ctx, kubePatience)
	defer cancel()
	asked, k := automation.ReadKubeCommand(x.Command), model.KubeOptions{On: s.ID}
	switch s.Protocol {
	case model.ProtoKube: // one of the same cluster
		k = model.KubeOptions{On: s.Kube.On, Tool: s.Kube.Tool, Config: s.Kube.Config, Context: s.Kube.Context}
		asked = automation.KubeAsked{Asked: true, Namespace: s.Kube.Namespace}
		x.Command = ""
	case model.ProtoLocal:
		if k.On = ""; isWSL(&s) {
			k.On = onWSL
		}
	}
	if asked.Other {
		return out, errKubeOther
	}
	tries := []model.KubeOptions{k}
	if s.Protocol != model.ProtoKube { // the way that was typed, then the usual one
		usual := a.usualKube(k)
		if tries[0] = usual; asked.Tool != "" {
			tries[0].Tool, tries[0].Config = asked.Tool, ""
			if usual != tries[0] && (usual.Tool != "" || usual.Config != "") {
				tries = append(tries, usual)
			}
		}
	}
	// Someone can have gone on to another computer or user in the terminal.
	// kubectl runs where the connection of the tab leads to.
	elsewhere, asRoot := "", false
	if x.Set {
		elsewhere = "KUBECONFIG was set by hand in this terminal. A new tile does not know it, and can lead to another cluster."
	}
	own := make(chan string, 1)
	go func() { own <- a.ownKubeconfig(ctx, t, k) }()
	if user, host := history.Prompted(x.Command); host != "" {
		me, here := "", ""
		if k.On == "" {
			here, _ = os.Hostname()
		} else if run, err := a.kube(k, false); err == nil {
			me, here = run.Whoever(ctx)
		}
		if here != "" && !sameName(host, here) {
			elsewhere = "The output comes from " + host + ", but this tab leads to " + here + ". kubectl runs there, and it can know another cluster."
		} else if first := tries[0]; user == "root" && me != "" && me != "root" && !strings.HasPrefix(first.Tool, "sudo ") {
			first.Tool = "sudo " + or(first.Tool, "kubectl")
			tries, asRoot = slices.Insert(tries, 0, first), true
		}
	}
	config, doubt := <-own, elsewhere
	for i, k := range tries {
		if k.Config == "" && !strings.HasPrefix(k.Tool, "sudo ") {
			k.Config = config
		}
		if i > 0 && asRoot && elsewhere == "" {
			elsewhere = "kubectl does not run as root here without a password, but it does as the account that signed in. That one can know another cluster."
		}
		var e error
		if out, e = a.kubeTargets(ctx, &s, k, asked, x.Things, elsewhere); e == nil {
			return out, nil
		}
		if ctx.Err() != nil {
			return KubeTargets{}, fmt.Errorf("kubectl got no answer from the cluster within %d seconds", kubePatience/time.Second)
		}
		if i == 0 {
			err = e
		}
		if _, missing := errors.AsType[automation.KubeMissing](e); missing { // it was the right way
			err = e
			break
		}
	}
	if elsewhere != "" && !automation.KubeClosed(err) {
		if _, missing := errors.AsType[automation.KubeMissing](err); missing {
			return KubeTargets{}, automation.KubeMissing(elsewhere + " " + err.Error())
		}
		err = errors.New(elsewhere + " " + err.Error())
	}
	return KubeTargets{Doubt: doubt}, err
}

// ownKubeconfig asks once for each tab. On this computer the program has what
// its user has set already.
func (a *App) ownKubeconfig(ctx context.Context, t *Tab, k model.KubeOptions) string {
	if k.On == "" || k.On == onWSL {
		return ""
	}
	t.mu.Lock()
	known := t.kubeconfig
	t.mu.Unlock()
	if known != nil {
		return *known
	}
	run, err := a.kube(k, false)
	if err != nil {
		return ""
	}
	s := run.OwnConfig(ctx)
	t.mu.Lock()
	t.kubeconfig = &s
	t.mu.Unlock()
	return s
}

func (a *App) kubeTargets(ctx context.Context, s *model.Session, k model.KubeOptions, asked automation.KubeAsked, things []automation.KubeThing, elsewhere string) (out KubeTargets, err error) {
	run, err := a.kube(k, false)
	if err != nil {
		return out, err
	}
	for _, thing := range things {
		if !thing.MadeUp() {
			out.Doubt = elsewhere
		}
		if thing.Kind == "node" {
			address, err := run.Node(ctx, asked, thing)
			if err != nil {
				return out, err
			}
			out.Sessions = append(out.Sessions, a.nodeSession(s, k.On, thing.Name, address))
			continue
		}
		var found *automation.KubeFound
		if thing.End {
			found, err = run.Writer(ctx, s.Kube.Namespace, s.Kube.Workload, s.Kube.Selector, thing.Name)
		} else {
			found, err = run.Find(ctx, asked, thing)
		}
		if err != nil {
			return out, err
		}
		n := model.Session{Name: found.Name, Protocol: model.ProtoKube, Production: s.Production, Criticality: s.Criticality, Kube: k}
		n.Kube.Context, n.Kube.Namespace, n.Kube.Workload, n.Kube.Selector = run.Context, found.Namespace, found.Workload, found.Selector
		out.Sessions = append(out.Sessions, a.savedKube(n))
	}
	return out, nil
}

// nodeSession is the saved session of a node, or one that signs in the way the
// server does on which kubectl runs.
func (a *App) nodeSession(s *model.Session, on, name, address string) model.Session {
	if tree, err := a.store.Sessions(); err == nil {
		for _, x := range tree.Sessions {
			if x.Protocol == model.ProtoSSH && (sameHost(x.Host, address) || sameHost(x.Host, name)) {
				return x
			}
		}
	}
	n := model.Session{Name: name, Protocol: model.ProtoSSH, Host: address, Port: model.DefaultPort(model.ProtoSSH), Production: s.Production, Criticality: s.Criticality}
	if on != "" && on != onWSL {
		if from, err := a.session(on); err == nil {
			n.Username = from.Username
			n.SSH = model.SSHOptions{Jump: from.SSH.Jump, IdentityFiles: from.SSH.IdentityFiles, Certificates: from.SSH.Certificates, NoAgent: from.SSH.NoAgent, NoPublicKey: from.SSH.NoPublicKey}
		}
	}
	return n
}

// sameName compares names of computers, of which one can have its domain.
func sameName(a, b string) bool {
	a, _, _ = strings.Cut(a, ".")
	b, _, _ = strings.Cut(b, ".")
	return strings.EqualFold(a, b)
}

// usualKube is how kubectl is run on a computer when the command, as with an
// alias, does not tell.
func (a *App) usualKube(k model.KubeOptions) model.KubeOptions {
	v, err := a.store.Automation()
	if err != nil {
		return k
	}
	n := 0
	for _, c := range v.Connections {
		if c.Kind == model.ConnKubernetes && c.On == k.On {
			k.Tool, k.Config = c.Tool, c.Config
			n++
		}
	}
	if n != 1 {
		k.Tool, k.Config = "", ""
	}
	return k
}

// savedKube prefers the session that an inventory has for the same thing.
func (a *App) savedKube(n model.Session) model.Session {
	tree, err := a.store.Sessions()
	if err != nil {
		return n
	}
	for _, s := range tree.Sessions {
		if s.Protocol == model.ProtoKube && s.Kube.On == n.Kube.On && s.Kube.Context == n.Kube.Context && s.Kube.Config == n.Kube.Config && s.Kube.Namespace == n.Kube.Namespace && s.Kube.Workload == n.Kube.Workload {
			return s
		}
	}
	return n
}
