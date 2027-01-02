package automation

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Kube is an inventory of what runs in a Kubernetes cluster. kubectl does the
// work with the access of its user, so that no access is kept here.
type Kube struct {
	Run        Runner
	Tool       string // empty = kubectl, may have several words
	Config     string // kubeconfig file, empty = the usual one
	Context    string // cluster in that file, empty = the current one
	Namespaces []string

	mu    sync.Mutex
	ready bool
}

var (
	kubeName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	kubeKind = regexp.MustCompile(`^[a-z]+$`)
)

// KubeSafe tells whether names can be passed on to kubectl.
func KubeSafe(names ...string) bool {
	return !slices.ContainsFunc(names, func(s string) bool { return !kubeName.MatchString(s) })
}

// KubeWorkload splits a name like deployment/web.
func KubeWorkload(s string) (kind, name string, ok bool) {
	kind, name, ok = strings.Cut(s, "/")
	return kind, name, ok && kubeKind.MatchString(kind) && KubeSafe(name)
}

// Words splits a program with its arguments. What has spaces stands in quotes.
func Words(s string) (out []string) {
	word, quoted, any := "", false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted, any = !quoted, true
		case (r == ' ' || r == '\t') && !quoted:
			if any {
				out = append(out, word)
			}
			word, any = "", false
		default:
			word, any = word+string(r), true
		}
	}
	if any {
		out = append(out, word)
	}
	return out
}

// KubeCommand is how kubectl is started, in the home folder of the user. ask
// tells that someone is there to answer sudo.
func KubeCommand(tool, config, cluster string, ask bool) []string {
	w := Words(tool)
	if len(w) == 0 {
		w = []string{"kubectl"}
	}
	if w[0] == "sudo" && !ask && !slices.Contains(w, "-n") {
		w = slices.Insert(w, 1, "-n")
	}
	if config != "" {
		w = append(w, "--kubeconfig="+strings.TrimPrefix(config, "~/"))
	}
	if cluster != "" {
		w = append(w, "--context="+cluster)
	}
	return w
}

func (k *Kube) kubectl(ctx context.Context, args ...string) ([]byte, error) {
	b, err := output(ctx, k.Run, "", append(KubeCommand(k.Tool, k.Config, k.Context, false), args...)...)
	return b, kubeHelp(err)
}

const (
	noAccess  = "This account cannot read the access file of the cluster. Choose sudo in front of the program, or give the account a kubeconfig of its own."
	noCluster = "kubectl knows no cluster here. Choose a kubeconfig file, or another program such as k3s kubectl."
)

const noSudo = "This server has no sudo. kubectl runs here as the account that signed in, not as the user that su switched to in the terminal. Give that account a kubeconfig of its own, or sign in as root."

const (
	askedBySudo = "sudo asks for a password here. Allow this account to run kubectl without one, or give it a kubeconfig of its own."
	sudoRefuses = "sudo does not allow this account to run kubectl. Give it a kubeconfig of its own, or sign in as root."
)

// KubeClosed tells that kubectl did not get as far as to ask the cluster, for
// want of a password, of the program or of an access that this user has. In a
// terminal of its own it can.
func KubeClosed(err error) bool {
	var e *ExitError
	return errors.As(err, &e) && (e.Code == 127 || slices.ContainsFunc([]string{askedBySudo, sudoRefuses, noSudo, noAccess, noCluster}, func(s string) bool { return strings.HasSuffix(e.Text, s) }))
}

// kubeHelp adds what to do about the usual troubles.
func kubeHelp(err error) error {
	var e *ExitError
	if !errors.As(err, &e) {
		return err
	}
	if e.Code == 127 && e.Program == "sudo" {
		return &ExitError{e.Program, e.Code, noSudo}
	}
	for _, x := range []struct{ has, then string }{
		{"permission denied", noAccess},
		{"a password is required", askedBySudo},
		{"interactive authentication is required", askedBySudo}, // the one of newer Ubuntu
		{"sudo: not found", noSudo},
		{"sudo: command not found", noSudo},
		{"sudoers", sudoRefuses},
		{"is not allowed to execute", sudoRefuses},
		{"I'm afraid I can't do that", sudoRefuses},
		{"localhost:8080", noCluster},
		{"devicelogin", "kubelogin wants a code in a browser. Run kubelogin convert-kubeconfig -l azurecli once, and it uses the sign-in of az."},
		{"at the cluster scope", "This account may not look into all namespaces. Enter those that it may use."},
	} {
		if strings.Contains(e.Text, x.has) {
			return &ExitError{e.Program, e.Code, e.Text + " " + x.then}
		}
	}
	return err
}

// prepare makes sure that kubectl knows the cluster, and stays with the same
// one when its user switches to another.
func (k *Kube) prepare(ctx context.Context) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.ready {
		return nil
	}
	if k.Context == "" {
		// A server of the cluster may have access without a file.
		if b, err := k.kubectl(ctx, "config", "current-context"); err == nil {
			k.Context = strings.TrimSpace(string(b))
		}
	}
	k.ready = true
	return ctx.Err()
}

// Clusters lists what the kubeconfig file knows.
func (k *Kube) Clusters(ctx context.Context) ([]string, error) {
	b, err := output(ctx, k.Run, "", append(KubeCommand(k.Tool, k.Config, "", false), "config", "get-contexts", "-o", "name")...)
	return strings.Fields(string(b)), kubeHelp(err)
}

func (k *Kube) Check(ctx context.Context) (string, error) {
	if err := k.prepare(ctx); err != nil {
		return "", err
	}
	b, err := k.kubectl(ctx, "version", "-o", "json")
	var v struct {
		Server struct {
			Version string `json:"gitVersion"`
		} `json:"serverVersion"`
	}
	json.Unmarshal(b, &v)
	return strings.TrimSpace("Kubernetes " + v.Server.Version), err
}

// The whole objects of a large cluster would be many megabytes. These are the
// fields that count, divided by tabs.
const (
	kubeLabels = `{{range $k, $v := .metadata.labels}}{{$k}}={{$v}},{{end}}`
	kubePick   = `{{with .spec.selector}}{{range $k, $v := .matchLabels}}{{$k}}={{$v}},{{end}}{{range .matchExpressions}}` +
		`{{if eq .operator "Exists"}}{{.key}}{{else if eq .operator "DoesNotExist"}}!{{.key}}{{else}}{{.key}}{{if eq .operator "In"}} in ({{else}} notin ({{end}}{{range $i, $v := .values}}{{if $i}},{{end}}{{$v}}{{end}}){{end}},{{end}}{{end}}`
	kubeList = `{{range .items}}{{.kind}}{{"\t"}}{{.metadata.namespace}}{{"\t"}}{{.metadata.name}}{{"\t"}}` +
		`{{if eq .kind "Pod"}}{{range .spec.containers}}{{.name}},{{end}}{{"\t"}}{{"\t"}}{{.status.phase}}{{"\t"}}{{range .metadata.ownerReferences}}{{if .controller}}{{.kind}}/{{.name}}{{end}}{{end}}` +
		`{{else}}{{range .spec.template.spec.containers}}{{.name}},{{end}}{{"\t"}}` + kubePick + `{{"\t"}}{{"\t"}}{{end}}` +
		`{{"\t"}}` + kubeLabels + `{{"\n"}}{{end}}`
	kubePorts = `{{range .items}}{{.metadata.name}}{{"\t"}}{{.spec.clusterIP}}{{"\t"}}{{range .spec.ports}}{{.port}}/{{.protocol}}/{{if .name}}{{.name}}{{end}},{{end}}{{"\t"}}{{range $k, $v := .spec.selector}}{{$k}}={{$v}},{{end}}{{"\n"}}{{end}}`
)

func commas(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' })
}

func (k *Kube) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	if err := k.prepare(ctx); err != nil {
		return nil, err
	}
	places := [][]string{{"-A"}}
	if len(k.Namespaces) > 0 {
		places = nil
		for _, n := range k.Namespaces {
			if !KubeSafe(n) {
				return nil, errors.New(n + " is no namespace")
			}
			places = append(places, []string{"-n", n})
		}
	}
	var rows [][]string
	for _, p := range places {
		b, err := k.kubectl(ctx, append([]string{"get", "deployments,statefulsets,daemonsets,pods", "-o", "go-template=" + kubeList}, p...)...)
		if err != nil {
			return nil, err // part of a list would remove what is missing in it
		}
		for line := range strings.Lines(string(b)) {
			f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
			if len(f) == 8 && KubeSafe(f[1], f[2]) {
				rows = append(rows, f)
			}
		}
	}
	managed := map[string]bool{}
	for _, f := range rows {
		if f[0] != "Pod" {
			managed[f[1]+"/"+f[0]+"/"+f[2]] = true
		}
	}
	var out []Host
	for _, f := range rows {
		kind, space, name := strings.ToLower(f[0]), f[1], f[2]
		if kind == "pod" && (f[5] == "Succeeded" || f[5] == "Failed" || replaced(managed, space, f[6])) {
			continue
		}
		h := Host{ID: space + "." + kind + "." + name, Name: name, Below: space, Attrs: map[string][]string{}, Notes: f[0] + " in " + space}
		h.Addr = map[string]string{"": name, "namespace": space, "workload": kind + "/" + name, "selector": strings.TrimRight(f[4], ",")}
		h.attr("name", name)
		h.attr("namespace", space)
		h.attr("kind", kind)
		h.attr("container", commas(f[3])...)
		h.attr("label", commas(f[7])...)
		if want(&h) {
			out = append(out, h)
		}
	}
	return out, nil
}

// replaced tells whether a pod belongs to something that is listed itself, or
// that runs once. Others, such as those of an operator, stand for themselves.
func replaced(managed map[string]bool, space, owner string) bool {
	kind, name, _ := strings.Cut(owner, "/")
	switch kind {
	case "Job":
		return true
	case "ReplicaSet":
		i := strings.LastIndexByte(name, '-')
		return i > 0 && managed[space+"/Deployment/"+name[:i]]
	}
	return managed[space+"/"+owner]
}

// podsOf is the part of a command that means the pods of a workload. Without it
// kubectl would take all that the namespace has.
func podsOf(namespace, workload, selector string) ([]string, error) {
	kind, name, ok := KubeWorkload(workload)
	switch {
	case !ok || !KubeSafe(namespace):
		return nil, errors.New(namespace + "/" + workload + " is no workload")
	case kind == "pod":
		return []string{"-n", namespace, "--field-selector=metadata.name=" + name}, nil
	case selector == "":
		return nil, errors.New(name + " does not say which pods belong to it")
	}
	return []string{"-n", namespace, "--selector=" + selector}, nil
}

// Pod is one as kubectl get pods lists it.
type Pod struct{ Name, Ready, Status string }

var columnName = regexp.MustCompile(`\S+(?: \S+)*`)

// Pods lists the pods of a workload.
func (k *Kube) Pods(ctx context.Context, namespace, workload, selector string) ([]Pod, error) {
	which, err := podsOf(namespace, workload, selector)
	if err != nil {
		return nil, err
	}
	b, err := k.kubectl(ctx, append([]string{"get", "pods"}, which...)...)
	if err != nil {
		return nil, err
	}
	return readPods(string(b)), nil
}

// readPods goes by where the headings stand, because values can have spaces.
func readPods(text string) []Pod {
	head, rest, _ := strings.Cut(text, "\n")
	at := columnName.FindAllStringIndex(head, -1)
	out := []Pod{}
	for line := range strings.Lines(rest) {
		v := map[string]string{}
		for i, p := range at {
			end := len(line)
			if i+1 < len(at) {
				end = min(end, at[i+1][0])
			}
			if p[0] < end {
				v[head[p[0]:p[1]]] = strings.TrimSpace(line[p[0]:end])
			}
		}
		if KubeSafe(v["NAME"]) {
			out = append(out, Pod{v["NAME"], v["READY"], v["STATUS"]})
		}
	}
	return out
}

// Crash is the end of a container that was not meant to end.
type Crash struct {
	Pod, Container string
	Runs           int // how often it was started again
	Code           int
	Reason         string
	At             time.Time
	Last           bool // nothing was started after it
}

// NoCrash says so where a log was asked for.
const NoCrash = "None of its pods has crashed. A pod that was replaced took its log with it."

// Each container has what it does now and how it ended before.
const (
	crashEnd = `|{{.exitCode}}|{{.finishedAt}}|{{.reason}}{{"\n"}}{{end}}`
	crashOf  = `{{$c := .}}{{with .state.terminated}}{{$pod}}|{{$c.name}}|{{$c.restartCount}}|now` + crashEnd +
		`{{with .lastState.terminated}}{{$pod}}|{{$c.name}}|{{$c.restartCount}}|before` + crashEnd
	kubeCrash = `{{range .items}}{{$pod := .metadata.name}}{{with .status}}{{range .initContainerStatuses}}` + crashOf +
		`{{end}}{{range .containerStatuses}}` + crashOf + `{{end}}{{end}}{{end}}`
)

// Crash finds the latest one in the pods of a workload, or nil.
func (k *Kube) Crash(ctx context.Context, namespace, workload, selector string) (*Crash, error) {
	which, err := podsOf(namespace, workload, selector)
	if err != nil {
		return nil, err
	}
	b, err := k.kubectl(ctx, append([]string{"get", "pods", "-o", "go-template=" + kubeCrash}, which...)...)
	if err != nil {
		return nil, err
	}
	var last *Crash
	for line := range strings.Lines(string(b)) {
		f := strings.SplitN(strings.TrimRight(line, "\r\n"), "|", 7)
		if len(f) != 7 || !KubeSafe(f[0], f[1]) {
			continue
		}
		c := Crash{Pod: f[0], Container: f[1], Last: f[3] == "now", Reason: CleanLog(f[6])}
		c.Runs, _ = strconv.Atoi(f[2])
		c.Code, _ = strconv.Atoi(f[4])
		c.At, _ = time.Parse(time.RFC3339, f[5])
		if c.Last && c.Code == 0 {
			continue // it was done
		}
		if last == nil || c.At.After(last.At) {
			last = &c
		}
	}
	return last, nil
}

// Log is the command for what the container wrote until then.
func (c *Crash) Log(namespace string) []string {
	out := []string{"logs", "--tail=5000", "-n", namespace, c.Pod, "-c", c.Container}
	if !c.Last {
		out = append(out, "--previous")
	}
	return out
}

func (c *Crash) why() string {
	if c.Reason != "" && c.Reason != "<no value>" {
		return " (" + c.Reason + ")"
	}
	return ""
}

func (c *Crash) times() string {
	switch {
	case c.Runs == 1:
		return ". It was started again once"
	case c.Runs > 1:
		return ". It was started again " + strconv.Itoa(c.Runs) + " times"
	}
	return ""
}

func (c *Crash) String() string {
	s := c.Pod + ", container " + c.Container + ", ended with " + strconv.Itoa(c.Code) + c.why()
	if !c.At.IsZero() {
		s += " at " + c.At.UTC().Format("2006-01-02 15:04:05") + " UTC"
	}
	return s + c.times() + "."
}

// Service is a fixed address in front of pods.
type Service struct {
	Name, IP string // without an address IP is empty
	Ports    []ServicePort
	Fits     bool // it leads to the workload that was asked for
}

type ServicePort struct {
	Port int
	Name string
}

// Services lists those of a namespace, first the ones that lead to what the
// selector means.
func (k *Kube) Services(ctx context.Context, namespace, selector string) ([]Service, error) {
	if !KubeSafe(namespace) {
		return nil, errors.New(namespace + " is no namespace")
	}
	b, err := k.kubectl(ctx, "get", "services", "-n", namespace, "-o", "go-template="+kubePorts)
	if err != nil {
		return nil, err
	}
	out, mine := []Service{}, commas(selector)
	for line := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
		if len(f) != 4 || !KubeSafe(f[0]) {
			continue
		}
		s := Service{Name: f[0], IP: f[1]}
		if s.IP == "None" || strings.HasPrefix(s.IP, "<") {
			s.IP = ""
		}
		for _, p := range commas(f[2]) {
			v := strings.SplitN(p, "/", 3)
			if n, _ := strconv.Atoi(v[0]); len(v) == 3 && n > 0 && v[1] == "TCP" {
				s.Ports = append(s.Ports, ServicePort{n, v[2]})
			}
		}
		to := commas(f[3])
		s.Fits = len(to) > 0 && !slices.ContainsFunc(to, func(x string) bool { return !slices.Contains(mine, x) })
		if len(s.Ports) > 0 {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b Service) int {
		if a.Fits != b.Fits {
			if a.Fits {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, nil
}
