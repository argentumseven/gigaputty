package automation

import (
	"context"
	"errors"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What kubectl has printed in a terminal is enough to go on from there. This
// only reads text. Anyone who can write into an output can make it up, so that
// Find asks the cluster before anything is opened.

// KubeThing is a part of a cluster that a text names.
type KubeThing struct {
	Kind      string   `json:"kind"` // pod, deployment, statefulset, daemonset, service, node, secret, ingress
	Name      string   `json:"name"`
	End       bool     `json:"end,omitempty"`       // the name is only the end of it
	Namespace string   `json:"namespace,omitempty"` // empty = the text does not tell
	State     string   `json:"state,omitempty"`     // of a pod, empty = the text does not tell
	Ready     int      `json:"ready,omitempty"`     // containers, or pods of a workload
	Want      int      `json:"want,omitempty"`      // of them, 0 = the text does not tell
	Restarts  int      `json:"restarts,omitempty"`
	Ports     []int    `json:"ports,omitempty"` // TCP, of a service
	Hosts     []string `json:"hosts,omitempty"` // web addresses, of an ingress
}

// KubeAsked is what a command line says about where kubectl looks.
type KubeAsked struct {
	Asked     bool   // it runs kubectl
	Tool      string // one of KubeTools, empty for an alias
	Namespace string
	Context   string
	All       bool // of all namespaces
	Other     bool // with an access of its own, such as another kubeconfig
}

// KubeTools are the usual ways to run kubectl.
var KubeTools = []string{"kubectl", "sudo kubectl", "k3s kubectl", "sudo k3s kubectl", "microk8s kubectl", "sudo microk8s kubectl", "oc"}

const (
	someName = `([a-z0-9](?:[a-z0-9.\-]*[a-z0-9])?)`
	someAge  = `(?:(?:\d+[smhdy])+|<unknown>|<invalid>)(?:\s|$)`
	// The cluster makes up the end of a name from these, so that it is no word.
	madeUp = `[bcdfghjklmnpqrstvwxz2456789]`
)

func rowOf(kind, rest string) *regexp.Regexp {
	return regexp.MustCompile(`^(?:` + someName + `\s+)?(` + kind + `/)?` + someName + `\s+` + rest)
}

var (
	rowPod     = rowOf(`pod`, `(\d+)/(\d+)\s+([A-Z][\w:/]+)\s+(\d+)(?:\s+\([^)]* ago\))?\s+`+someAge)
	rowDeploy  = rowOf(`deployment\.apps`, `(\d+)/(\d+)\s+\d+\s+\d+\s+`+someAge)
	rowState   = rowOf(`statefulset\.apps`, `(\d+)/(\d+)\s+`+someAge+`\s*(?:[a-z]\S*\s+\S+\s*)?$`)
	rowDaemon  = rowOf(`daemonset\.apps`, `(\d+)\s+\d+\s+(\d+)\s+\d+\s+\d+\s+\S+\s+`+someAge)
	rowTop     = rowOf(`pod`, `\d+m\s+\d+[KMGT]i\s*$`)
	rowSecret  = rowOf(`secret`, `(?:Opaque|kubernetes\.io/[\w.\-]+|helm\.sh/[\w.\-]+)\s+[1-9]\d*\s+`+someAge)
	rowSecret2 = rowOf(`secret`, `[a-z0-9.\-]+\.[a-z]+/[\w.\-]+\s+[1-9]\d*\s+`+someAge)
	rowIngress = rowOf(`ingress\.networking\.k8s\.io`, `\S+\s+(\S+)(?: \+ \d+ more\.\.\.)?\s+(?:\S+\s+)?(80|80, 443)\s+`+someAge)
	webName    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9\-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9\-]*[a-z0-9])?)+$`)
	rowService = rowOf(`service`, `(?:ClusterIP|NodePort|LoadBalancer)\s+\S+\s+\S+\s+(\S+)\s+`+someAge)
	rowNode    = regexp.MustCompile(`^(?:node/)?` + someName + `\s+((?:Not)?Ready\S*)\s+\S+\s+(?:\d+[smhdy])+\s+v\d\S+(?:\s|$)`)

	tableHead   = regexp.MustCompile(`^(?:NAMESPACE\s+)?NAME\s+(?:READY|DESIRED|TYPE|STATUS|CLASS|SCHEDULE)\s.*\bAGE\b|^(?:NAMESPACE\s+)?NAME\s+CPU\(cores\)`)
	kindAndName = regexp.MustCompile(`\b(pod|deployment|statefulset|daemonset|service)s?(\.apps)?/` + someName)
	podName     = regexp.MustCompile(`[a-z0-9][a-z0-9.\-]*-` + madeUp + `{6,10}-` + madeUp + `{5}`)
)

// KubeHead tells whether a line is the head of a list that kubectl printed.
func KubeHead(line string) bool { return tableHead.MatchString(line) }

// KubeLine finds what a line names. asked tells that kubectl printed it, which
// some lines need to be believed. Where a line names several things, those
// between from and to count.
func KubeLine(line string, asked bool, from, to int) []KubeThing {
	line = strings.TrimRight(line, " ")
	if m := rowPod.FindStringSubmatch(line); m != nil {
		up, _ := strconv.Atoi(m[4])
		n, _ := strconv.Atoi(m[7])
		want, _ := strconv.Atoi(m[5])
		return []KubeThing{{Kind: "pod", Namespace: m[1], Name: m[3], State: m[6], Ready: up, Want: want, Restarts: n}}
	}
	if m := rowService.FindStringSubmatch(line); m != nil {
		x := KubeThing{Kind: "service", Namespace: m[1], Name: m[3]}
		for _, p := range commas(m[4]) {
			if p, ok := strings.CutSuffix(p, "/TCP"); ok {
				p, _, _ = strings.Cut(p, ":")
				if n, _ := strconv.Atoi(p); n > 0 && n < 65536 {
					x.Ports = append(x.Ports, n)
				}
			}
		}
		return []KubeThing{x}
	}
	if m := rowNode.FindStringSubmatch(line); m != nil {
		return []KubeThing{{Kind: "node", Name: m[1], State: m[2]}}
	}
	for _, r := range []struct {
		kind string
		row  *regexp.Regexp
	}{{"deployment", rowDeploy}, {"daemonset", rowDaemon}, {"statefulset", rowState}} {
		if m := r.row.FindStringSubmatch(line); m != nil && (asked || m[2] != "") {
			x := KubeThing{Kind: r.kind, Namespace: m[1], Name: m[3]}
			x.Ready, _ = strconv.Atoi(m[4])
			x.Want, _ = strconv.Atoi(m[5])
			if r.kind == "daemonset" {
				x.Ready, x.Want = x.Want, x.Ready
			}
			return []KubeThing{x}
		}
	}
	if m := rowIngress.FindStringSubmatch(line); m != nil {
		x := KubeThing{Kind: "ingress", Namespace: m[1], Name: m[3]}
		for _, h := range commas(m[4]) {
			if webName.MatchString(h) {
				x.Hosts = append(x.Hosts, pick(m[5] == "80", "http://", "https://")+h)
			}
		}
		return []KubeThing{x}
	}
	for _, r := range []struct {
		kind string
		row  *regexp.Regexp
	}{{"pod", rowTop}, {"secret", rowSecret}, {"secret", rowSecret2}} {
		if m := r.row.FindStringSubmatch(line); m != nil && (asked || r.row != rowTop && r.row != rowSecret2) {
			return []KubeThing{{Kind: r.kind, Namespace: m[1], Name: m[3]}}
		}
	}
	type place struct {
		from, to int
		x        KubeThing
	}
	var all []place
	add := func(a, b int, x KubeThing) {
		if !slices.ContainsFunc(all, func(p place) bool { return a < p.to && p.from < b }) {
			all = append(all, place{a, b, x})
		}
	}
	alone := func(a, b int) bool { // not a part of a longer word
		in := func(c byte) bool {
			return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_'
		}
		return (a == 0 || !in(line[a-1]) && line[a-1] != '.') && (b == len(line) || !in(line[b]))
	}
	for _, m := range kindAndName.FindAllStringSubmatchIndex(line, -1) {
		if (asked || m[4] >= 0) && alone(m[0], m[1]) && (m[0] == 0 || line[m[0]-1] != '/') {
			add(m[0], m[1], KubeThing{Kind: line[m[2]:m[3]], Name: line[m[6]:m[7]]})
		}
	}
	for _, m := range podName.FindAllStringIndex(line, -1) {
		if alone(m[0], m[1]) {
			add(m[0], m[1], KubeThing{Kind: "pod", Name: line[m[0]:m[1]]})
		}
	}
	var here, out []KubeThing
	for _, p := range all {
		if p.from < max(to, from+1) && from < p.to {
			here = appendThing(here, p.x)
		}
		out = appendThing(out, p.x)
	}
	if len(here) > 0 {
		return here
	}
	if len(out) == 1 {
		return out
	}
	return nil
}

func appendThing(list []KubeThing, x KubeThing) []KubeThing {
	if slices.ContainsFunc(list, func(y KubeThing) bool {
		return x.Kind == y.Kind && x.Name == y.Name && x.Namespace == y.Namespace
	}) {
		return list
	}
	return append(list, x)
}

// KubeThings is KubeLine for several lines, without what comes twice.
func KubeThings(list []KubeThing, more []KubeThing) []KubeThing {
	for _, x := range more {
		list = appendThing(list, x)
	}
	return list
}

// MadeUp tells that the cluster gave a pod its name, so that no other has it.
func (x *KubeThing) MadeUp() bool {
	m := podName.FindStringIndex(x.Name)
	return x.Kind == "pod" && !x.End && m != nil && m[0] == 0 && m[1] == len(x.Name)
}

func lastPart(s string) string { return s[strings.LastIndexAny(s, `/\`)+1:] }

var commandEnds = regexp.MustCompile(`\|\|?|&&?|;`)

// ReadKubeCommand reads a line in which kubectl was given, with its prompt.
func ReadKubeCommand(line string) (x KubeAsked) {
	for _, part := range commandEnds.Split(line, -1) {
		w := Words(part)
		at := slices.IndexFunc(w, func(s string) bool {
			s = strings.TrimSuffix(lastPart(s), ".exe")
			return s == "kubectl" || s == "oc" || s == "k"
		})
		if at < 0 {
			continue
		}
		x.Asked = true
		x.Other = slices.ContainsFunc(w[:at], func(s string) bool { return strings.HasPrefix(s, "KUBECONFIG=") })
		if name := strings.TrimSuffix(lastPart(w[at]), ".exe"); name != "k" {
			before := at
			for before > 0 {
				s := lastPart(w[before-1])
				if slices.Contains([]string{"-E", "-H", "-EH", "-HE", "-n"}, s) && slices.Contains(w[:before-1], "sudo") {
					before--
					continue
				}
				if !slices.Contains([]string{"k3s", "microk8s", "sudo"}, s) {
					break
				}
				before--
				name = s + " " + name
			}
			if slices.Contains(KubeTools, name) {
				x.Tool = name
			}
			w, at = w[before:], at-before
		}
		x.flags(w[at+1:])
		return x
	}
	return x
}

func (x *KubeAsked) flags(w []string) {
	for i := 0; i < len(w) && w[i] != "--"; i++ {
		name, value, has := strings.Cut(w[i], "=")
		if !has && strings.HasPrefix(name, "-n") && len(name) > 2 {
			name, value, has = "-n", name[2:], true
		}
		next := func() string {
			if !has && i+1 < len(w) {
				i++
				return w[i]
			}
			return value
		}
		switch name {
		case "-n", "--namespace":
			if s := next(); KubeSafe(s) {
				x.Namespace = s
			}
		case "--context":
			if s := next(); s != "" && s[0] != '-' {
				x.Context = s
			}
		case "-A", "--all-namespaces":
			x.All = value != "false"
		case "--kubeconfig", "--config", "--server", "-s", "--cluster", "--user", "--token", "--as":
			x.Other = true
		}
	}
}

// KubeFound is something that the cluster has.
type KubeFound struct{ Namespace, Workload, Name, Selector string }

// KubeMissing is the error when the cluster answers, but does not have it, or
// has several.
type KubeMissing string

func (e KubeMissing) Error() string { return string(e) }

var noAnswer = regexp.MustCompile(`Unable to connect to the server|The connection to the server .* was refused`)

func (k *Kube) missing(x KubeThing) error {
	return KubeMissing("this cluster has no " + x.Kind + " " + x.Name + " now" + pick(k.Context != "", " (context "+k.Context+")", ""))
}

// Node asks for the address of a node inside its network.
func (k *Kube) Node(ctx context.Context, asked KubeAsked, x KubeThing) (string, error) {
	if !KubeSafe(x.Name) {
		return "", errors.New(x.Name + " is no name that a cluster allows")
	}
	if asked.Context != "" && k.Context == "" {
		k.Context = asked.Context
	}
	if err := k.prepare(ctx); err != nil {
		return "", err
	}
	b, err := k.kubectl(ctx, "get", "nodes", "--field-selector=metadata.name="+x.Name, "-o",
		`go-template={{range .items}}{{range .status.addresses}}{{if eq .type "InternalIP"}}{{.address}}{{"\n"}}{{end}}{{end}}{{end}}`)
	if err != nil {
		return "", err
	}
	for line := range strings.Lines(string(b)) {
		if ip, err := netip.ParseAddr(strings.TrimSpace(line)); err == nil {
			return ip.String(), nil
		}
	}
	return "", k.missing(x)
}

// Find looks a thing up where the command looked, or else in all namespaces.
func (k *Kube) Find(ctx context.Context, asked KubeAsked, x KubeThing) (*KubeFound, error) {
	if _, _, ok := KubeWorkload(x.Kind + "/" + x.Name); !ok {
		return nil, errors.New(x.Name + " is no name that a cluster allows")
	}
	if asked.Context != "" && k.Context == "" {
		k.Context = asked.Context
	}
	if err := k.prepare(ctx); err != nil {
		return nil, err
	}
	all, current := []string{"-A"}, []string{}
	places := [][]string{all, current}
	switch {
	case x.Namespace != "":
		places = [][]string{{"-n", x.Namespace}}
	case asked.Namespace != "":
		places = [][]string{{"-n", asked.Namespace}}
	case asked.Tool != "" && !asked.All:
		places = [][]string{current, all}
	}
	var first error
	for _, p := range places {
		args := append([]string{"get", x.Kind + "s", "--field-selector=metadata.name=" + x.Name, "--request-timeout=15s", "-o", "go-template=" + kubeList}, p...)
		b, err := k.kubectl(ctx, args...)
		if err != nil {
			if first == nil {
				first = err
			}
			if noAnswer.MatchString(err.Error()) { // it is not there anywhere else either
				break
			}
			continue
		}
		var found []KubeFound
		for line := range strings.Lines(string(b)) {
			f := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
			if len(f) == 8 && KubeSafe(f[1]) && f[2] == x.Name {
				found = append(found, KubeFound{f[1], x.Kind + "/" + x.Name, x.Name, strings.TrimRight(f[4], ",")})
			}
		}
		switch {
		case len(found) == 1:
			return &found[0], nil
		case len(found) > 1:
			var in []string
			for _, f := range found {
				in = append(in, f.Namespace)
			}
			return nil, KubeMissing("there is a " + x.Kind + " " + x.Name + " in " + strings.Join(in, " and ") + ". List it with -A or with -n, so that the output tells which one is meant")
		}
		first = nil
	}
	if first != nil {
		return nil, first
	}
	return nil, k.missing(x)
}

// Writer finds the pod of a workload by the end of its name, which is how a log
// tells its pods apart.
func (k *Kube) Writer(ctx context.Context, namespace, workload, selector, end string) (*KubeFound, error) {
	list, err := k.Pods(ctx, namespace, workload, selector)
	if err != nil {
		return nil, err
	}
	for _, p := range list {
		if p.Name == end || strings.HasSuffix(p.Name, "-"+end) {
			return &KubeFound{namespace, "pod/" + p.Name, p.Name, ""}, nil
		}
	}
	return nil, KubeMissing("the pod that wrote this is gone")
}

// OwnConfig is the kubeconfig that a terminal of the same user has, from what
// its shell reads at the begin. Most systems skip that for a command without a
// terminal, which would then ask another cluster, or none. Of several files at
// once it is none of them.
func (k *Kube) OwnConfig(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	b, _ := output(ctx, k.Run, "", "sh", "-c", `exec "${SHELL:-sh}" -ic 'printf "\n==%s==\n" "$KUBECONFIG"' </dev/null`)
	if m := ownConfig.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

var ownConfig = regexp.MustCompile(`(?m)^==(/[^:=\r\n]+)==\r?$`)

// Whoever tells who and where the programs run.
func (k *Kube) Whoever(ctx context.Context) (user, host string) {
	b, _ := output(ctx, k.Run, "", "sh", "-c", "id -un; hostname")
	user, host, _ = strings.Cut(strings.TrimSpace(string(b)), "\n")
	return strings.TrimSpace(user), strings.TrimSpace(host)
}
