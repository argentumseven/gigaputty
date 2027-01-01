package automation

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Reason is one thing that keeps pods from running.
type Reason struct {
	Title string `json:"title"`
	Text  string `json:"text,omitempty"`
	Log   bool   `json:"log,omitempty"` // the text is the end of a log
}

// Trouble is what some pods of a workload have in common.
type Trouble struct {
	Pods    []string `json:"pods"` // none = the cluster does not even make them
	Reasons []Reason `json:"reasons"`
}

const (
	quotedWhy = `{{printf "%q" (or .reason "")}}|{{printf "%q" (or .message "")}}{{"\n"}}`
	oneOfThem = `{{if .ready}}{{else}}{{$n := .name}}{{$runs := .restartCount}}{{with .state.waiting}}waiting|{{$n}}|0|{{$runs}}|` + quotedWhy + `{{end}}` +
		`{{with .state.terminated}}ended|{{$n}}|{{.exitCode}}|{{$runs}}|` + quotedWhy + `{{end}}` +
		`{{with .lastState.terminated}}before|{{$n}}|{{.exitCode}}|{{$runs}}|` + quotedWhy + `{{end}}{{end}}`
	kubeWhy = `{{range .items}}pod|{{.metadata.name}}|{{if .metadata.deletionTimestamp}}Terminating{{else}}{{.status.phase}}{{end}}|0|{{with .status}}` + quotedWhy +
		`{{range .conditions}}{{if eq .type "PodScheduled"}}{{if eq .status "False"}}waiting||0|0|` + quotedWhy + `{{end}}{{end}}{{end}}` +
		`{{range .initContainerStatuses}}` + oneOfThem + `{{end}}{{range .containerStatuses}}` + oneOfThem + `{{end}}{{end}}{{end}}`
	kubeState  = `{{range .items}}{{$want := .spec.replicas}}{{range .status.conditions}}{{.type}}|{{.status}}|{{$want}}|0|` + quotedWhy + `{{end}}{{end}}`
	kubeEvents = `{{range .items}}{{.involvedObject.name}}|{{or .lastTimestamp ""}}|{{with .series}}{{or .lastObservedTime ""}}{{end}}|{{or .eventTime .metadata.creationTimestamp ""}}|` + quotedWhy + `{{end}}`
)

// whyLine has six fields, of which the last two are in quotes.
func whyLine(line string) (f [6]string, ok bool) {
	v := strings.SplitN(strings.TrimRight(line, "\r\n"), "|", 5)
	if len(v) != 5 {
		return f, false
	}
	first, err := strconv.QuotedPrefix(v[4])
	if err != nil || !strings.HasPrefix(v[4][len(first):], "|") {
		return f, false
	}
	copy(f[:], v[:4])
	f[4], err = strconv.Unquote(first)
	if err == nil {
		f[5], err = strconv.Unquote(v[4][len(first)+1:])
	}
	f[4], f[5] = plainText(f[4]), plainText(f[5])
	return f, err == nil
}

// plainText is for a window, which shows no colors of a terminal.
func plainText(s string) string {
	var out []string
	for line := range strings.Lines(s) {
		out = append(out, strings.TrimRight(anyColor.ReplaceAllString(CleanLog(strings.TrimRight(line, "\r\n")), ""), " "))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

var anyColor = regexp.MustCompile(`\x1b\[[0-9;:]*m`)

type podWhy struct {
	name    string
	reasons []Reason
	crash   string // how it ended
}

// Why tells what keeps the pods of a workload from running, or nothing if all
// is well.
func (k *Kube) Why(ctx context.Context, namespace, workload, selector string) ([]Trouble, error) {
	which, err := podsOf(namespace, workload, selector)
	if err != nil {
		return nil, err
	}
	b, err := k.kubectl(ctx, append([]string{"get", "pods", "-o", "go-template=" + kubeWhy}, which...)...)
	if err != nil {
		return nil, err
	}
	var bad []*podWhy
	var p *podWhy
	any := false
	for line := range strings.Lines(string(b)) {
		f, ok := whyLine(line)
		if !ok {
			continue
		}
		at := pick(f[1] != "", "Container "+f[1]+": ", "")
		switch f[0] {
		case "pod":
			any = true
			p = &podWhy{name: f[1]}
			if f[2] != "Succeeded" {
				bad = append(bad, p)
			}
			if f[4] != "" && f[2] != "Running" && f[2] != "Pending" {
				p.reasons = append(p.reasons, Reason{Title: f[4], Text: f[5]})
			}
		case "waiting":
			switch f[4] {
			case "CrashLoopBackOff": // what it did before tells more
			case "ContainerCreating", "PodInitializing": // something else is the reason
				p.reasons = append(p.reasons, Reason{})
			default:
				p.reasons = append(p.reasons, Reason{Title: at + f[4], Text: f[5]})
			}
		case "ended", "before":
			if p.crash == "" && (f[0] == "before" || f[2] != "0") {
				p.crash = "Container " + f[1] + " ended with " + f[2] + pick(f[4] != "", " ("+f[4]+")", "")
			}
		}
	}
	events := k.warnings(ctx, namespace)
	_, name, _ := KubeWorkload(workload)
	var out []Trouble
	seen := map[string]int{}
	for _, p := range bad {
		if p.crash != "" {
			p.reasons = append(p.reasons, Reason{Title: p.crash, Log: true})
		}
		waits := len(p.reasons) > 0
		p.reasons = slices.DeleteFunc(p.reasons, func(r Reason) bool { return r.Title == "" })
		for _, e := range events[p.name] {
			known := e.Title == "BackOff" && p.crash != "" || slices.ContainsFunc(p.reasons, func(r Reason) bool {
				return r.Text != "" && strings.Contains(e.Text, r.Text) || e.Text == "Error: "+r.Text || strings.HasSuffix(r.Title, strings.TrimPrefix(e.Text, "Error: "))
			})
			if !known {
				p.reasons = append(p.reasons, e)
			}
		}
		if len(p.reasons) == 0 {
			if waits {
				p.reasons = []Reason{{Title: "It is being prepared", Text: "The cluster reports no trouble so far."}}
			} else {
				continue
			}
		}
		key := ""
		for _, r := range p.reasons {
			key += r.Title + "\n"
		}
		key = strings.ReplaceAll(key, p.name, "")
		if i, ok := seen[key]; ok {
			out[i].Pods = append(out[i].Pods, p.name)
			continue
		}
		seen[key] = len(out)
		out = append(out, Trouble{[]string{p.name}, p.reasons})
	}
	for _, t := range out { // one log speaks for all that ended in the same way
		for i := range t.Reasons {
			if r := &t.Reasons[i]; r.Log {
				if c, err := k.Crash(ctx, namespace, "pod/"+t.Pods[0], ""); err == nil && c != nil {
					r.Title, r.Text = "Container "+c.Container+" ended with "+strconv.Itoa(c.Code)+c.why()+c.times(), k.lastWords(ctx, namespace, c)
				}
			}
		}
	}
	if kind, _, _ := KubeWorkload(workload); !any && kind != "pod" {
		t := Trouble{Reasons: events[name]}
		if b, err := k.kubectl(ctx, "get", kind+"s", "-n", namespace, "--field-selector=metadata.name="+name, "-o", "go-template="+kubeState); err == nil {
			for line := range strings.Lines(string(b)) {
				if f, ok := whyLine(line); ok && f[0] == "ReplicaFailure" && f[1] == "True" {
					t.Reasons = append(t.Reasons, Reason{Title: f[4], Text: f[5]})
				} else if ok && f[2] == "0" && len(t.Reasons) == 0 {
					t.Reasons = append(t.Reasons, Reason{Title: "It is scaled to 0"})
				}
			}
		}
		if len(t.Reasons) == 0 {
			t.Reasons = []Reason{{Title: "It has no pods now"}}
		}
		out = append(out, t)
	}
	return out, nil
}

// warnings are the latest ones of each kind, by the thing they are about.
func (k *Kube) warnings(ctx context.Context, namespace string) map[string][]Reason {
	out := map[string][]Reason{}
	b, err := k.kubectl(ctx, "get", "events", "-n", namespace, "--field-selector=type=Warning", "-o", "go-template="+kubeEvents)
	if err != nil {
		return out // an account may not be allowed to see them
	}
	type event struct {
		on string
		at time.Time
		Reason
	}
	var all []event
	for line := range strings.Lines(string(b)) {
		f, ok := whyLine(line)
		if !ok {
			continue
		}
		e := event{on: f[0], Reason: Reason{Title: f[4], Text: f[5]}}
		for _, s := range f[1:4] {
			if at, err := time.Parse(time.RFC3339, s); err == nil && at.After(e.at) {
				e.at = at
			}
		}
		all = append(all, e)
	}
	slices.SortStableFunc(all, func(a, b event) int { return b.at.Compare(a.at) })
	for _, e := range all {
		if !slices.ContainsFunc(out[e.on], func(r Reason) bool { return r.Title == e.Title }) {
			out[e.on] = append(out[e.on], e.Reason)
		}
	}
	return out
}

// lastWords is the end of what a container wrote before it crashed.
func (k *Kube) lastWords(ctx context.Context, namespace string, c *Crash) string {
	args := c.Log(namespace)
	args[slices.IndexFunc(args, func(s string) bool { return strings.HasPrefix(s, "--tail") })] = "--tail=12"
	b, err := k.kubectl(ctx, args...)
	if err != nil {
		return ""
	}
	return plainText(string(b))
}

// Version is how the pods of a workload were to be made at some time.
type Version struct {
	Number int       `json:"number"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
}

// ErrOneVersion is for a workload that was never changed.
var ErrOneVersion = KubeMissing("the cluster has only one version of it. It was not changed since, or the older ones were cleared")

const kubeVersions = `{{range .items}}{{$x := .}}{{range .metadata.ownerReferences}}{{if .controller}}{{.kind}}/{{.name}}|{{$x.metadata.name}}|` +
	`{{with $x.revision}}{{.}}{{else}}{{with $x.metadata.annotations}}{{index . "deployment.kubernetes.io/revision"}}{{end}}{{end}}|{{$x.metadata.creationTimestamp}}{{"\n"}}{{end}}{{end}}{{end}}`

// Versions are the last two of a workload, the older one first.
func (k *Kube) Versions(ctx context.Context, namespace, workload, selector string) ([]Version, error) {
	kind, name, ok := KubeWorkload(workload)
	if !ok || !KubeSafe(namespace) || selector == "" {
		return nil, errors.New("only workloads have versions")
	}
	what := "controllerrevisions"
	if kind == "deployment" {
		what = "replicasets"
	}
	b, err := k.kubectl(ctx, "get", what, "-n", namespace, "--selector="+selector, "-o", "go-template="+kubeVersions)
	if err != nil {
		return nil, err
	}
	type kept struct {
		name string
		Version
	}
	var list []kept
	for line := range strings.Lines(string(b)) {
		f := strings.Split(strings.TrimSpace(line), "|")
		if len(f) != 4 || !strings.EqualFold(f[0], kind+"/"+name) || !KubeSafe(f[1]) {
			continue
		}
		v := kept{name: f[1]}
		v.Number, _ = strconv.Atoi(f[2])
		v.At, _ = time.Parse(time.RFC3339, f[3])
		list = append(list, v)
	}
	if len(list) < 2 {
		return nil, ErrOneVersion
	}
	slices.SortFunc(list, func(a, b kept) int { return a.Number - b.Number })
	var out []Version
	for _, v := range list[len(list)-2:] {
		b, err := k.kubectl(ctx, "get", what, v.name, "-n", namespace, "-o", "yaml")
		if err != nil {
			return nil, err
		}
		if v.Text = podTemplate(string(b)); v.Text == "" {
			return nil, errors.New(v.name + " does not tell how its pods are made")
		}
		out = append(out, v.Version)
	}
	return out, nil
}

// podTemplate cuts the template out of what kubectl prints, without what the
// cluster adds to tell versions apart. Its text is always set out the same way.
func podTemplate(yaml string) string {
	var out []string
	section, in, indent := "", false, 0
	for line := range strings.Lines(yaml) {
		line = strings.TrimRight(line, "\r\n")
		deep := len(line) - len(strings.TrimLeft(line, " "))
		switch {
		case in && (deep > indent || line == ""):
			switch s := strings.TrimSpace(line); {
			case strings.HasPrefix(s, "pod-template-hash:"), s == "creationTimestamp: null", s == "$patch: replace":
			default:
				out = append(out, line[min(len(line), indent+2):])
			}
			continue
		case in:
			return strings.Join(out, "\n") + "\n"
		case deep == 0 && line != "":
			section = line
		}
		if section == "spec:" && line == "  template:" || section == "data:" && line == "    template:" {
			in, indent = true, deep
		}
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

// Container is the one of a pod that kubectl takes when none is named.
func (k *Kube) Container(ctx context.Context, namespace, pod string) (string, error) {
	if !KubeSafe(namespace, pod) {
		return "", errors.New(pod + " is no pod")
	}
	b, err := k.kubectl(ctx, "get", "pod", pod, "-n", namespace, "-o", `go-template={{with .metadata.annotations}}{{with index . "kubectl.kubernetes.io/default-container"}}{{.}}{{end}}{{end}}|{{(index .spec.containers 0).name}}`)
	if err != nil {
		return "", err
	}
	chosen, one, _ := strings.Cut(strings.TrimSpace(string(b)), "|")
	if one = or(chosen, one); !KubeSafe(one) {
		return "", errors.New(pod + " does not tell its containers")
	}
	return one, nil
}

// Secret is one value of a secret of a cluster.
type Secret struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Size  int    `json:"size"`
	Text  bool   `json:"text"` // else it has no value here
}

// Secrets reads the values of a secret. They come back from the cluster and
// are on no command line.
func (k *Kube) Secrets(ctx context.Context, namespace, name string) ([]Secret, error) {
	if !KubeSafe(namespace, name) {
		return nil, errors.New(name + " is no secret")
	}
	b, err := k.kubectl(ctx, "get", "secret", name, "-n", namespace, "-o", `go-template={{range $k, $v := .data}}{{$k}}|{{$v}}{{"\n"}}{{end}}`)
	if err != nil {
		return nil, err
	}
	defer clear(b)
	var out []Secret
	for line := range strings.Lines(string(b)) {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "|")
		v, err := base64.StdEncoding.DecodeString(value)
		if !ok || err != nil || plainText(key) != key {
			continue
		}
		s := Secret{Key: key, Size: len(v), Text: utf8.Valid(v) && !slices.Contains(v, 0)}
		if s.Text {
			s.Value = string(v)
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil, KubeMissing(name + " has no values")
	}
	return out, nil
}
