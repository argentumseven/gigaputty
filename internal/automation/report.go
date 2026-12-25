package automation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Past is a run that was made, by whomever.
type Past struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind,omitempty"` // dry run, plan, apply, destroy
	State   string    `json:"state"`
	Text    string    `json:"text"`
	By      string    `json:"by,omitempty"`
	At      time.Time `json:"at,omitzero"`
	Seconds float64   `json:"seconds,omitempty"`
}

// Detail is a run with everything that is known about it.
type Detail struct {
	Output string  `json:"output"`
	Report *Report `json:"report,omitempty"` // nothing when only the output is there
}

// Report is what a run did, step by step.
type Report struct {
	Hosts    []HostResult `json:"hosts,omitempty"`    // Ansible
	Changes  []Change     `json:"changes,omitempty"`  // Terraform
	Problems []Problem    `json:"problems,omitempty"` // that belong to none of them
	Applied  bool         `json:"applied,omitempty"`  // it was more than a plan
	Notes    []string     `json:"notes,omitempty"`    // what is missing, and why
}

// HostResult is what happened on one device.
type HostResult struct {
	Name    string `json:"name"`
	State   string `json:"state"` // ok, changed, failed, unreachable, skipped
	Changed int    `json:"changed"`
	Steps   []Step `json:"steps"`
}

// Step is a task on one device.
type Step struct {
	Name    string   `json:"name"`
	Play    string   `json:"play,omitempty"`
	Module  string   `json:"module,omitempty"`
	State   string   `json:"state"` // ok, changed, failed, ignored (failed, but that does not matter), skipped, unreachable
	Seconds *float64 `json:"seconds,omitempty"`
	Hidden  bool     `json:"hidden,omitempty"` // no_log
	Message string   `json:"message,omitempty"`
	Diff    string   `json:"diff,omitempty"`
	Sent    []string `json:"sent,omitempty"` // commands
	Output  string   `json:"output,omitempty"`
	Errors  string   `json:"errors,omitempty"`
	Code    *int     `json:"code,omitempty"`
	Rest    string   `json:"rest,omitempty"` // what else it returned, as JSON
	Items   []Step   `json:"items,omitempty"`
}

const (
	maxField  = 128 << 10
	maxSteps  = 20000
	maxReport = 8 << 20
)

func clip(s string) string {
	if len(s) <= maxField {
		return s
	}
	return strings.ToValidUTF8(s[:maxField], "") + "\n… " + strconv.Itoa((len(s)-maxField)>>10) + " KB more"
}

// known are parts of a result that a step has a place for, or that say nothing.
var known = []string{"changed", "msg", "stdout", "stderr", "stdout_lines", "stderr_lines", "rc", "diff", "commands", "updates", "cmd", "invocation", "censored", "results", "exception",
	"start", "end", "delta", "item", "ansible_loop_var", "ansible_index_var", "ansible_loop", "failed", "skipped", "unreachable", "ansible_facts", "warnings", "deprecations", "attempts", "failed_when_result", "changed_when_result"}

// fill puts what a module returned into a step.
func (s *Step) fill(res map[string]any) {
	if _, ok := res["censored"]; ok {
		s.Hidden = true
		return
	}
	s.Message = clip(said(res["msg"]))
	s.Output, s.Errors = clip(said(res["stdout"])), clip(said(res["stderr"]))
	if x := said(res["exception"]); x != "" && x != "(traceback unavailable)" {
		s.Errors = clip(strings.TrimSpace(s.Errors + "\n" + x))
	}
	if n, ok := res["rc"].(float64); ok {
		n := int(n)
		s.Code = &n
	}
	s.Diff = clip(differences(res["diff"]))
	for _, k := range []string{"commands", "updates", "cmd"} {
		if len(s.Sent) > 0 {
			break
		}
		switch v := res[k].(type) {
		case string:
			if k == "cmd" {
				s.Sent = []string{clip(v)}
			}
		case []any:
			words := []string{}
			for _, x := range v {
				words = append(words, clip(said(x)))
			}
			if k == "cmd" && len(words) > 0 {
				for i := range words {
					words[i] = Quote(words[i])
				}
				words = []string{strings.Join(words, " ")}
			}
			s.Sent = words[:min(len(words), 2000)]
		}
	}
	rest := map[string]any{}
	for k, v := range res {
		if !slices.Contains(known, k) && !strings.HasPrefix(k, "_ansible") && v != nil {
			rest[k] = v
		}
	}
	if len(rest) > 0 {
		s.Rest = clip(pretty(rest))
	}
}

// pretty writes JSON for people.
func pretty(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(v)
	return strings.TrimSpace(b.String())
}

// said makes a text of something that should be one, or of several.
func said(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimRight(ansi.ReplaceAllString(v, ""), "\n")
	case []any:
		var out []string
		for _, x := range v {
			out = append(out, said(x))
		}
		return strings.Join(out, "\n")
	}
	return pretty(v)
}

// differences shows what a module says about before and after.
func differences(v any) string {
	switch v := v.(type) {
	case string:
		return strings.TrimRight(v, "\n")
	case []any:
		var out []string
		for _, x := range v {
			if s := differences(x); s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, "\n\n")
	case map[string]any:
		if s, ok := v["prepared"].(string); ok {
			return strings.TrimRight(ansi.ReplaceAllString(s, ""), "\n")
		}
		a, b := said(v["before"]), said(v["after"])
		if a == b {
			return ""
		}
		head := ""
		if x, y := said(v["before_header"]), said(v["after_header"]); x != "" || y != "" {
			head = "--- " + or(x, "before") + "\n+++ " + or(y, "after") + "\n"
		}
		return head + unified(a, b)
	}
	return ""
}

// unified compares two texts line by line, with three lines around a change.
func unified(a, b string) string {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, "\n")
	}
	x, y := split(a), split(b)
	start := 0
	for start < len(x) && start < len(y) && x[start] == y[start] {
		start++
	}
	end := 0
	for end < len(x)-start && end < len(y)-start && x[len(x)-1-end] == y[len(y)-1-end] {
		end++
	}
	p, q := x[start:len(x)-end], y[start:len(y)-end]
	type line struct {
		sign byte
		text string
	}
	var out []line
	for _, l := range x[:start] {
		out = append(out, line{' ', l})
	}
	if len(p)*len(q) > 4<<20 { // too much to look for what stayed
		for _, l := range p {
			out = append(out, line{'-', l})
		}
		for _, l := range q {
			out = append(out, line{'+', l})
		}
	} else {
		// The longest common part, from the end.
		best := make([][]int32, len(p)+1)
		for i := range best {
			best[i] = make([]int32, len(q)+1)
		}
		for i := len(p) - 1; i >= 0; i-- {
			for j := len(q) - 1; j >= 0; j-- {
				if p[i] == q[j] {
					best[i][j] = best[i+1][j+1] + 1
				} else {
					best[i][j] = max(best[i+1][j], best[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(p) || j < len(q) {
			switch {
			case i < len(p) && j < len(q) && p[i] == q[j]:
				out = append(out, line{' ', p[i]})
				i++
				j++
			case i < len(p) && (j == len(q) || best[i+1][j] >= best[i][j+1]):
				out = append(out, line{'-', p[i]})
				i++
			default:
				out = append(out, line{'+', q[j]})
				j++
			}
		}
	}
	for _, l := range x[len(x)-end:] {
		out = append(out, line{' ', l})
	}
	near := make([]bool, len(out))
	for i, l := range out {
		if l.sign != ' ' {
			for k := max(0, i-3); k <= min(len(out)-1, i+3); k++ {
				near[k] = true
			}
		}
	}
	var s strings.Builder
	gap := false
	for i, l := range out {
		if !near[i] {
			gap = true
			continue
		}
		if gap {
			s.WriteString("@@\n")
			gap = false
		}
		s.WriteByte(l.sign)
		s.WriteString(l.text + "\n")
	}
	return strings.TrimRight(s.String(), "\n")
}

// ---- Ansible

// steps collects the results of tasks by device.
type steps struct {
	hosts map[string]*HostResult
	total int
	size  int
	full  bool // too many steps
	long  bool // too much text in them
}

func (s *steps) host(name string) *HostResult {
	if s.hosts == nil {
		s.hosts = map[string]*HostResult{}
	}
	h := s.hosts[name]
	if h == nil {
		h = &HostResult{Name: name, Steps: []Step{}}
		s.hosts[name] = h
	}
	return h
}

// ignore marks the last failure as one that does not matter.
func (h *HostResult) ignore() bool {
	if len(h.Steps) == 0 {
		return false
	}
	x := &h.Steps[len(h.Steps)-1]
	x.State = "ignored"
	for i := range x.Items {
		if x.Items[i].State == "failed" {
			x.Items[i].State = "ignored"
		}
	}
	return true
}

// add appends a step. An item of a loop goes to the step that it belongs to.
func (s *steps) add(host string, x Step, item string, isItem bool) {
	if s.total++; s.total > maxSteps {
		s.full = true
		return
	}
	h := s.host(host)
	if s.size += len(x.Message) + len(x.Diff) + len(x.Output) + len(x.Errors) + len(x.Rest) + len(strings.Join(x.Sent, "")); s.size > maxReport {
		s.long = true
		x.Diff, x.Output, x.Rest, x.Sent = "", "", "", nil
		if len(x.Message)+len(x.Errors) > 4000 {
			x.Message, x.Errors = x.Message[:min(len(x.Message), 2000)], x.Errors[:min(len(x.Errors), 2000)]
		}
	}
	if isItem {
		it := x
		it.Name, it.Play, it.Module = item, "", ""
		if n := len(h.Steps) - 1; n >= 0 && h.Steps[n].Items != nil && h.Steps[n].Name == x.Name && h.Steps[n].Play == x.Play {
			p := &h.Steps[n]
			p.Items = append(p.Items, it)
			p.State = worse(p.State, x.State)
			p.Seconds = x.Seconds
			return
		}
		h.Steps = append(h.Steps, Step{Name: x.Name, Play: x.Play, Module: x.Module, State: x.State, Seconds: x.Seconds, Items: []Step{it}})
		return
	}
	h.Steps = append(h.Steps, x)
}

var weight = []string{"", "skipped", "ok", "changed", "ignored", "failed", "unreachable"}

func worse(a, b string) string { return weight[max(slices.Index(weight, a), slices.Index(weight, b))] }

// report sorts the devices, those with a problem first. ends tells which have
// failed in the end, as far as that is known: a playbook may repair something.
func (s *steps) report(ends map[string]string) *Report {
	r := &Report{Hosts: []HostResult{}}
	for name, end := range ends {
		s.host(name).State = end
	}
	for _, h := range s.hosts {
		state := ""
		for _, x := range h.Steps {
			if x.State == "changed" {
				h.Changed++
			}
			if x.State == "ignored" {
				x.State = "ok"
			}
			state = worse(state, x.State)
		}
		if h.State == "" {
			h.State = or(state, "skipped")
		}
		r.Hosts = append(r.Hosts, *h)
	}
	slices.SortFunc(r.Hosts, func(a, b HostResult) int {
		if x, y := slices.Index(weight, a.State), slices.Index(weight, b.State); x != y {
			return y - x
		}
		return strings.Compare(a.Name, b.Name)
	})
	if s.full {
		r.Notes = append(r.Notes, fmt.Sprintf("Only the first %d results are here. The log has all of them.", maxSteps))
	}
	if s.long {
		r.Notes = append(r.Notes, "The steps returned too much to keep all of it. The later ones are here without their output.")
	}
	return r
}

// playbookOutput reads what ansible-playbook -v prints, and gives back what it
// prints without that option.
type playbookOutput struct {
	steps
	play, task string
	began      time.Time
	items      map[string]bool // devices with items in this task
	diff       []string
	inDiff     bool
	lastHost   string // whose failure may be ignored
	ends       map[string]string
	recap      bool
	now        func() time.Time
}

// verbose are the settings that make the output readable for playbookOutput,
// whatever the configuration of Ansible says.
var verbose = []string{"ANSIBLE_STDOUT_CALLBACK=default", "ANSIBLE_CALLBACK_RESULT_FORMAT=json", "ANSIBLE_CALLBACK_FORMAT_PRETTY=False", "ANSIBLE_DISPLAY_OK_HOSTS=True", "ANSIBLE_DISPLAY_SKIPPED_HOSTS=True", "ANSIBLE_DISPLAY_FAILED_STDERR=False", "ANSIBLE_SHOW_PER_HOST_START=False"}

var (
	heading  = regexp.MustCompile(`^(PLAY|TASK|RUNNING HANDLER|CLEANUP TASK|PLAY RECAP) (?:\[(.*)\] )?\*+$`)
	taskLine = regexp.MustCompile(`^(ok|changed|skipping|failed|fatal): \[([^\]]+?)(?: -> [^\]]*)?\](.*)$`)
)

func (p *playbookOutput) line(l string) string {
	if m := heading.FindStringSubmatch(l); m != nil {
		p.diff, p.inDiff, p.lastHost = nil, false, ""
		switch m[1] {
		case "PLAY":
			p.play, p.task = m[2], ""
		case "PLAY RECAP":
			p.recap, p.ends = true, map[string]string{}
		default:
			p.task, p.began, p.items = m[2], p.now(), map[string]bool{}
		}
		return l + "\n"
	}
	if p.recap {
		if m := recap.FindStringSubmatch(l); m != nil {
			switch {
			case m[4] != "0":
				p.ends[m[1]] = "unreachable"
			case m[5] != "0":
				p.ends[m[1]] = "failed"
			case m[3] != "0":
				p.ends[m[1]] = "changed"
			case m[2] != "0":
				p.ends[m[1]] = "ok"
			default:
				p.ends[m[1]] = "skipped"
			}
		}
		return l + "\n"
	}
	if m := taskLine.FindStringSubmatch(l); m != nil && p.task != "" {
		return p.result(m[1], m[2], m[3], l)
	}
	switch {
	case l == "...ignoring" && p.lastHost != "" && p.host(p.lastHost).ignore():
	case strings.HasPrefix(l, "--- "):
		p.inDiff = true
	}
	if p.inDiff {
		p.diff = append(p.diff, l)
	}
	return l + "\n"
}

// result reads such as
//
//	changed: [core-01] => (item=a) => {"changed": true}
//	fatal: [core-01]: FAILED! => {"msg": "…"}
func (p *playbookOutput) result(word, host, rest, whole string) string {
	diff := strings.TrimSpace(strings.Join(p.diff, "\n"))
	p.diff, p.inDiff = nil, false
	state := map[string]string{"ok": "ok", "changed": "changed", "skipping": "skipped", "failed": "failed", "fatal": "failed"}[word]
	if strings.HasPrefix(rest, ": UNREACHABLE!") {
		state = "unreachable"
	}
	var res map[string]any
	item, isItem := "", strings.HasPrefix(strings.TrimPrefix(rest, " =>"), " (item=")
	if isItem {
		item = strings.TrimSuffix(rest[strings.Index(rest, "(item=")+6:], ")")
	}
	at := -1
	for i := 0; ; {
		k := strings.Index(rest[i:], " => {")
		if k < 0 {
			break
		}
		i += k
		if json.Unmarshal([]byte(rest[i+4:]), &res) == nil {
			at = i
			break
		}
		res = nil
		i += 4
	}
	if at >= 0 && isItem {
		item = strings.TrimSuffix(rest[strings.Index(rest, "(item=")+6:at], ")")
	}
	took := p.now().Sub(p.began).Seconds()
	x := Step{Name: p.task, Play: p.play, State: state, Seconds: &took}
	x.fill(res)
	if isItem {
		p.items[host] = true
	} else {
		x.Diff = clip(diff)
	}
	p.lastHost = host
	p.add(host, x, item, isItem)
	if diff != "" && isItem && len(p.items) == 1 {
		// They come after the last item. With several devices nobody can tell whose
		// they are.
		if h := p.host(host); len(h.Steps) > 0 {
			h.Steps[len(h.Steps)-1].Diff = clip(diff)
		}
	}
	if at < 0 || state == "failed" || state == "unreachable" {
		return whole + "\n"
	}
	head := strings.TrimSuffix(whole, rest[at:])
	if _, ok := res["changed"]; !ok && state == "ok" { // as from debug, which is there to be read
		return head + " => " + strings.ReplaceAll(pretty(res), "\n  ", "\n    ") + "\n"
	}
	return head + "\n"
}
