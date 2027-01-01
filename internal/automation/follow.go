package automation

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// kubectl logs --follow reads only from the pods that are there when it starts.
// After a rollout or a restart it shows nothing any more, although it goes on.
// Follow watches the pods and reads from each new one as well.

// Logs says whose logs to follow.
type Logs struct {
	Namespace, Workload, Selector string
}

// LogLine is one that a pod wrote. Without a pod it is a note about them.
type LogLine struct{ Pod, Text string }

const (
	followed = 10      // pods at once. Each takes a kubectl.
	earlier  = "500"   // lines from before
	longest  = 1 << 20 // bytes of one line
	// With a tab between them kubectl would line these up with spaces.
	kubeWatch = `{{.type}}|{{with .object}}{{.metadata.name}}|{{.status.phase}}|` +
		`{{with .metadata.annotations}}{{with index . "kubectl.kubernetes.io/default-container"}}{{.}}{{end}}{{end}}|` +
		`{{range .spec.containers}}{{.name}},{{end}}|` +
		`{{range .status.containerStatuses}}{{.name}}={{.restartCount}}={{if .state.running}}running{{else if .state.terminated}}ended{{else}}{{with .state.waiting}}{{.reason}}{{end}}{{end}},{{end}}{{end}}{{"\n"}}`
)

// each hands on complete lines as they are.
type each struct {
	rest []byte
	line func(string)
}

func (l *each) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 && len(l.rest)+len(p) < longest {
			l.rest = append(l.rest, p...)
			break
		}
		cut := len(p)
		if i >= 0 {
			cut = i
		}
		l.line(strings.TrimSuffix(string(append(l.rest, p[:cut]...)), "\r"))
		l.rest, p = nil, p[min(cut+1, len(p)):]
	}
	return n, nil
}

func (l *each) end() {
	if len(l.rest) > 0 {
		l.Write([]byte("\n"))
	}
}

// podNow is the last that was heard of a pod.
type podNow struct {
	container, state string
	run              int // how often it was started again
	new              bool
	began            bool // this run is or was read
	reading          bool
	last             string // time of the last line
}

func (p *podNow) ready() bool {
	return !p.began && !p.reading && p.container != "" && (p.state == "running" || p.state == "ended" || p.run > 0)
}

// Follow calls say for every line until ctx ends. The logs of a single pod end
// with it.
func (k *Kube) Follow(ctx context.Context, l Logs, say func(LogLine)) error {
	kind, name, ok := KubeWorkload(l.Workload)
	if !ok || !KubeSafe(l.Namespace) {
		return errors.New(l.Namespace + "/" + l.Workload + " is no workload")
	}
	if err := k.prepare(ctx); err != nil {
		return err
	}
	which := []string{"get", "pods", "-n", l.Namespace, "--watch", "--output-watch-events", "-o", "go-template=" + kubeWatch}
	switch {
	case kind == "pod":
		which = append(which, name)
	case l.Selector != "":
		which = append(which, "--selector="+l.Selector)
	default:
		return errors.New(name + " does not say which pods belong to it")
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	type ended struct {
		pod, why string
		run      int
	}
	type watched struct{ err error }
	events, read := make(chan any), make(chan LogLine)
	send := func(v any) {
		select {
		case events <- v:
		case <-ctx.Done():
		}
	}
	watch := func(after time.Duration) {
		select {
		case <-time.After(after):
		case <-ctx.Done():
			return
		}
		err := k.Lines(ctx, func(s string) { send(strings.Split(s, "|")) }, which...)
		send(watched{err})
	}
	follow := func(pod string, p podNow) {
		args := []string{"logs", "--follow", "--timestamps", "-n", l.Namespace, pod, "-c", p.container}
		switch {
		case p.last != "":
			args = append(args, "--since-time="+p.last)
		case !p.new: // of a new one everything counts
			args = append(args, "--tail="+earlier)
		}
		e := ended{pod: pod, run: p.run}
		if err := k.Lines(ctx, func(s string) {
			at, text, ok := strings.Cut(s, " ")
			if _, err := time.Parse(time.RFC3339Nano, at); err != nil || !ok && text != "" {
				at, text = "", s
			}
			select {
			case read <- LogLine{pod, at + "\t" + text}:
			case <-ctx.Done():
			}
		}, args...); err != nil {
			e.why = err.Error()
		}
		select { // the watch needs a moment to tell that it ended as well
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
		}
		send(e)
	}

	pods, reading, told, silent := map[string]*podNow{}, 0, false, 0
	note := func(s string) { say(LogLine{Text: s}) }
	fill := func() {
		var wait []string
		for n, p := range pods {
			if p.ready() {
				wait = append(wait, n)
			}
		}
		slices.Sort(wait)
		for _, n := range wait {
			if reading == followed {
				if !told {
					told = true
					note("There are more than " + strconv.Itoa(followed) + " pods. The others follow as these end.")
				}
				return
			}
			p := pods[n]
			p.began, p.reading = true, true
			reading++
			if p.new {
				note(n + pick(p.run > 0, " was started again", " started"))
			}
			go follow(n, *p)
		}
	}
	over := func() bool { // a single pod that does not come back
		p := pods[name]
		return kind == "pod" && p != nil && p.state == "gone" && !p.reading
	}
	go watch(0)
	heard := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case x := <-read:
			p := pods[x.Pod]
			at, text, _ := strings.Cut(x.Text, "\t")
			if p != nil && at != "" {
				if p.last != "" && !later(at, p.last) {
					continue // it was shown already
				}
				p.last = at
			}
			say(LogLine{x.Pod, CleanLog(text)})
		case v := <-events:
			switch v := v.(type) {
			case []string:
				heard, silent = true, 0
				if len(v) != 6 || !KubeSafe(v[1]) {
					break
				}
				k.heard(v, pods, note)
			case ended:
				reading--
				p := pods[v.pod]
				if p == nil {
					break
				}
				p.reading = false
				if v.why != "" && p.state != "gone" {
					note(v.pod + ": " + CleanLog(firstLine(v.why)))
				}
				if p.run == v.run && p.state == "running" {
					p.began, p.new = false, false // the connection was cut, not the pod
				}
				if p.state == "gone" && kind != "pod" {
					delete(pods, v.pod)
				}
			case watched:
				if silent++; v.err != nil && (!heard || silent > 5) {
					return v.err
				}
				if over() {
					return nil
				}
				go watch(time.Duration(silent) * 2 * time.Second) // servers end it now and then
			}
			fill()
			if over() {
				return nil
			}
		}
	}
}

// heard takes in what the watch says about a pod.
func (k *Kube) heard(v []string, pods map[string]*podNow, note func(string)) {
	name := v[1]
	p, known := pods[name]
	if !known {
		p = &podNow{new: v[0] == "ADDED" && v[5] == "" && v[2] == "Pending"}
		pods[name] = p
	}
	was := p.state
	switch {
	case v[0] == "DELETED":
		p.state = "gone"
		note(name + " is gone")
		if !p.reading {
			delete(pods, name)
			if was != "" { // a single one is waited for
				pods[name] = p
			}
		}
		return
	case v[0] == "ERROR":
		return
	}
	all := commas(v[4])
	if p.container = v[3]; p.container == "" && len(all) > 0 {
		p.container = all[0]
	}
	for _, s := range commas(v[5]) {
		f := strings.SplitN(s, "=", 3)
		if len(f) != 3 || f[0] != p.container {
			continue
		}
		run, _ := strconv.Atoi(f[1])
		if run > p.run {
			if known {
				p.began, p.new, p.last = false, true, ""
			}
			p.run = run
		}
		p.state = f[2]
	}
	if p.state != was && p.state != "" && !slices.Contains([]string{"running", "ended", "ContainerCreating", "PodInitializing"}, p.state) {
		note(name + ": " + p.state)
	} else if !known && v[2] == "Pending" {
		note(name + " is pending")
	}
}

func pick(ok bool, a, b string) string {
	if ok {
		return a
	}
	return b
}

func firstLine(s string) string { s, _, _ = strings.Cut(s, "\n"); return s }

func later(a, b string) bool {
	x, err := time.Parse(time.RFC3339Nano, a)
	y, err2 := time.Parse(time.RFC3339Nano, b)
	return err != nil || err2 != nil || x.After(y)
}

// Lines runs kubectl and hands on each line that it prints.
func (k *Kube) Lines(ctx context.Context, line func(string), args ...string) error {
	if k.Run == nil {
		return errors.New("no program can be run")
	}
	out := &each{line: line}
	var errs tail
	err := k.Run.Run(ctx, "", quietEnv, append(KubeCommand(k.Tool, k.Config, k.Context, false), args...), out, &errs)
	out.end()
	var e *ExitError
	if errors.As(err, &e) && e.Text == "" {
		e.Text = strings.TrimSpace(errs.String())
	}
	return kubeHelp(err)
}

// Feed runs kubectl with something to read.
func (k *Kube) Feed(ctx context.Context, in io.Reader, out io.Writer, args ...string) error {
	f, ok := k.Run.(Feeder)
	if !ok {
		return errors.New("no program can be run")
	}
	var errs tail
	err := f.Feed(ctx, append(KubeCommand(k.Tool, k.Config, k.Context, false), args...), in, out, &errs)
	var e *ExitError
	if errors.As(err, &e) && e.Text == "" {
		e.Program, e.Text = "kubectl", strings.TrimSpace(errs.String())
	}
	return kubeHelp(err)
}

var colorOnly = regexp.MustCompile(`^\x1b\[[0-9;:]*m`)

// CleanLog keeps the colors of a line and nothing else that a terminal acts on.
// kubectl hands on what a pod wrote as it is. Anyone who can write into a log
// could otherwise hide lines, write over others or ask the terminal for things.
func CleanLog(s string) string {
	// Broken bytes could form something else when what is between them goes.
	s = strings.ToValidUTF8(s, "\ufffd")
	if !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' && r != '\t' || hidden(r) }) {
		return s
	}
	var b strings.Builder
	color := false
	for i := 0; i < len(s); {
		if c := colorOnly.FindString(s[i:]); c != "" {
			b.WriteString(c)
			color = true
			i += len(c)
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == 0x1b:
			n = escape(s[i:])
		case r >= 0x80 && r < 0xa0:
			n = escape("\x1b"+string(r-0x40)+s[i+n:]) - 2 + n
		case r < ' ' && r != '\t' || hidden(r):
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	if color {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// hidden runes change how others are shown.
func hidden(r rune) bool {
	return r == 0x7f || r >= 0x80 && r < 0xa0 || unicode.Is(unicode.Bidi_Control, r)
}

// escape is how long the sequence is that a text starts with.
func escape(s string) int {
	if len(s) < 2 {
		return len(s)
	}
	switch s[1] {
	case '[':
		for i := 2; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return len(s)
	case ']', 'P', 'X', '^', '_': // up to BEL or ESC \
		for i := 2; i < len(s); i++ {
			if s[i] == 7 {
				return i + 1
			}
			if s[i] == 0x1b {
				return min(i+2, len(s))
			}
		}
		return len(s)
	case '(', ')', '*', '+', '#', '%', ' ':
		return min(3, len(s))
	}
	return 2
}
