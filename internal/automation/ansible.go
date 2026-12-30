package automation

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Ansible runs playbooks: with a controller, or with the programs.
type Ansible interface {
	Inventory
	Templates(ctx context.Context) ([]Template, error)
	Template(ctx context.Context, id string) (*TemplateDetail, error)
	// Launch runs a template and passes on its output until it ends. When ctx
	// ends, the job is canceled.
	Launch(ctx context.Context, l Launch, w Watch) (Result, error)
}

// Watch receives what a run does.
type Watch struct {
	// Authorize runs after resolving the current inventory, before launch.
	Authorize func(hosts []Known, check bool) error
	Text      func(string) // output
	Note      func(string) // what it is doing, like the number of the job
	// Report is called at the end, unless the server keeps the details itself.
	// It may be nil.
	Report func(*Report)
	// ID is called with the number that the run has on the server. It may be nil.
	ID func(string)
}

// Template is something that can be started.
type Template struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	About    string    `json:"about,omitempty"`
	Playbook string    `json:"playbook,omitempty"`
	State    string    `json:"state,omitempty"` // of the last run: ok, changed, failed, running, stopped
	Text     string    `json:"text,omitempty"`
	At       time.Time `json:"at,omitzero"`
	URL      string    `json:"url,omitempty"`

	// What may be chosen at the start. A controller ignores a choice that it
	// does not offer, and changes devices although a dry run was asked for.
	DryRun bool   `json:"dryRun"`
	Limit  bool   `json:"limit"`
	Diff   bool   `json:"diff"`
	Always string `json:"always,omitempty"` // where it runs without Limit
	Checks bool   `json:"checks,omitempty"` // it is a dry run in any case
}

// TemplateDetail is what the start needs.
type TemplateDetail struct {
	inventory int
	Template
	Questions []Question `json:"questions"`
	Hosts     []Known    `json:"hosts"`
}

// Known is a host of the inventory of a template.
type Known struct {
	Name string `json:"name"`
	Addr string `json:"addr,omitempty"`
}

// Question is asked before a start.
type Question struct {
	Variable string   `json:"variable"`
	Label    string   `json:"label"`
	About    string   `json:"about,omitempty"`
	Kind     string   `json:"kind"` // text, area, password, number, choice, choices
	Choices  []string `json:"choices,omitempty"`
	Default  string   `json:"default,omitempty"`
	Required bool     `json:"required,omitempty"`
	Password bool     `json:"password,omitempty"` // for the sign-in, no variable
}

// Launch says how to start a template.
type Launch struct {
	Template string            `json:"template"`
	Hosts    []string          `json:"hosts"`
	All      bool              `json:"all"` // everywhere where the template runs
	DryRun   bool              `json:"dryRun"`
	Diff     bool              `json:"diff"`
	Answers  map[string]string `json:"answers"`
}

// Result is how a run ended.
type Result struct {
	State string `json:"state"` // ok, changed, failed, stopped, running, waiting
	Text  string `json:"text"`
}

var hostName = regexp.MustCompile(`^[\p{L}\p{N}_][\p{L}\p{N}_ .:/@+-]*$`)

// limit makes a pattern of host names. A name that Ansible would read as a
// pattern could stand for more than one host.
func (l *Launch) limit() (string, error) {
	if len(l.Hosts) == 0 {
		if l.All {
			return "", nil
		}
		return "", errors.New("choose at least one session to run on")
	}
	if l.All {
		return "", errors.New("choose either specific hosts or the entire inventory")
	}
	seen := make(map[string]bool)
	for _, h := range l.Hosts {
		if !hostName.MatchString(h) || strings.TrimSpace(h) != h || h == "all" || h == "ungrouped" || seen[h] {
			return "", fmt.Errorf("the host name %q cannot be used to limit a run", h)
		}
		seen[h] = true
	}
	s := strings.Join(l.Hosts, ",")
	if len(l.Hosts) == 1 && strings.Contains(s, ":") {
		s += "," // otherwise it would be split
	}
	return s, nil
}

var (
	ansi  = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\r`)
	recap = regexp.MustCompile(`^(\S.*?)\s*:\s+ok=(\d+)\s+changed=(\d+)\s+unreachable=(\d+)\s+failed=(\d+)`)
)

// tally reads the recap at the end of the output.
type tally struct {
	line                            string
	in                              bool
	hosts, changed, failed, missing int
}

func (t *tally) add(text string) {
	t.line += text
	for {
		l, rest, ok := strings.Cut(t.line, "\n")
		if !ok {
			return
		}
		t.line = rest
		if strings.HasPrefix(l, "PLAY RECAP") {
			*t = tally{line: rest, in: true}
		} else if m := recap.FindStringSubmatch(l); t.in && m != nil {
			t.hosts++
			for i, n := range []*int{&t.changed, &t.missing, &t.failed} {
				if m[i+3] != "0" {
					*n++
				}
			}
		}
	}
}

func (t *tally) result(failed bool) Result {
	t.add("\n")
	switch {
	case t.missing > 0 && t.failed == 0:
		return Result{"failed", plural(t.missing, "host not reached", "hosts not reached")}
	case t.failed+t.missing > 0:
		return Result{"failed", "Failed on " + strconv.Itoa(t.failed+t.missing)}
	case failed:
		return Result{"failed", "Failed"}
	case t.hosts == 0:
		return Result{"failed", "No host matched"}
	case t.changed > 0:
		return Result{"changed", "Changed " + strconv.Itoa(t.changed)}
	}
	return Result{"ok", "OK"}
}

// ---- controller

// AWX is the web interface of a controller.
type AWX struct {
	c     *Client
	every time.Duration

	mu   sync.Mutex // several windows can ask at the same time
	api  string     // for example /api/v2/
	next bool       // the newer window, with other addresses
}

func NewAWX(c *Client, user, secret string) *AWX {
	if i := strings.Index(c.Base.Path, "/api"); i >= 0 {
		c.Base.Path = c.Base.Path[:i]
	}
	if user != "" {
		c.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+secret)))
	} else if secret != "" {
		c.Header.Set("Authorization", "Bearer "+strings.TrimSpace(secret))
	}
	return &AWX{c: c, every: time.Second}
}

func (a *AWX) root(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.api != "" {
		return a.api, nil
	}
	p := a.c.Base.Path + "/api/"
	for range 2 {
		var v struct {
			Current string            `json:"current_version"`
			APIs    map[string]string `json:"apis"`
		}
		if err := a.c.Do(ctx, http.MethodGet, p, nil, nil, &v); err != nil {
			return "", err
		}
		if v.Current != "" {
			a.api = v.Current
			return a.api, nil
		}
		if p = v.APIs["controller"]; p == "" {
			break
		}
		a.next = true
	}
	return "", errors.New("this address has no Ansible controller")
}

func (a *AWX) do(ctx context.Context, method, p string, q url.Values, in, out any) error {
	root, err := a.root(ctx)
	if err != nil {
		return err
	}
	return a.c.Do(ctx, method, root+p, q, in, out)
}

// pages reads every page of a list.
func pages[T any](ctx context.Context, a *AWX, p string, q url.Values) ([]T, error) {
	root, err := a.root(ctx)
	if err != nil {
		return nil, err
	}
	var out []T
	q.Set("page_size", "200")
	for p = root + p; p != ""; q = nil {
		var v struct {
			Next    string `json:"next"`
			Results []T    `json:"results"`
		}
		if err := a.c.Do(ctx, http.MethodGet, p, q, nil, &v); err != nil {
			return nil, err
		}
		if v.Results == nil {
			return nil, errors.New("the controller returned an incomplete inventory or job list")
		}
		out = append(out, v.Results...)
		p = v.Next
	}
	return out, nil
}

func (a *AWX) Check(ctx context.Context) (string, error) {
	var ping struct {
		Version string `json:"version"`
	}
	if err := a.do(ctx, http.MethodGet, "ping/", nil, nil, &ping); err != nil {
		return "", err
	}
	var me struct {
		Results []struct {
			Username string `json:"username"`
		} `json:"results"`
	}
	if err := a.do(ctx, http.MethodGet, "me/", nil, nil, &me); err != nil {
		return "", err
	}
	s := "Controller " + ping.Version
	if len(me.Results) > 0 {
		s += ", signed in as " + me.Results[0].Username
	}
	return s, nil
}

type awxTemplate struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	About     string `json:"description"`
	Playbook  string `json:"playbook"`
	JobType   string `json:"job_type"`
	Limit     string `json:"limit"`
	Inventory int    `json:"inventory"`
	AskLimit  bool   `json:"ask_limit_on_launch"`
	AskType   bool   `json:"ask_job_type_on_launch"`
	AskDiff   bool   `json:"ask_diff_mode_on_launch"`
	Survey    bool   `json:"survey_enabled"`
	Summary   struct {
		Inventory struct {
			Name string `json:"name"`
		} `json:"inventory"`
		Last struct {
			Status   string    `json:"status"`
			Finished time.Time `json:"finished"`
		} `json:"last_job"`
		Can struct {
			Start *bool `json:"start"`
		} `json:"user_capabilities"`
	} `json:"summary_fields"`
}

var awxStates = map[string]Result{
	"new": {"running", "Waiting"}, "pending": {"running", "Waiting"}, "waiting": {"running", "Waiting"}, "running": {"running", "Running"},
	"successful": {"ok", "OK"}, "failed": {"failed", "Failed"}, "error": {"failed", "Failed"}, "canceled": {"stopped", "Canceled"},
}

func (a *AWX) page(kind string, id string) string {
	base := strings.TrimSuffix(a.c.Base.String(), "/")
	a.mu.Lock()
	next := a.next
	a.mu.Unlock()
	switch {
	case kind == "job" && next:
		return base + "/execution/jobs/playbook/" + id + "/output"
	case kind == "job":
		return base + "/#/jobs/playbook/" + id + "/output"
	case next:
		return base + "/execution/templates/job-template/" + id + "/details"
	}
	return base + "/#/templates/job_template/" + id + "/details"
}

func (a *AWX) template(t *awxTemplate) Template {
	id := strconv.Itoa(t.ID)
	last := awxStates[t.Summary.Last.Status]
	v := Template{
		ID: id, Name: t.Name, About: t.About, Playbook: t.Playbook, State: last.State, Text: last.Text, At: t.Summary.Last.Finished, URL: a.page("template", id),
		DryRun: t.AskType || t.JobType == "check", Checks: t.JobType == "check" && !t.AskType, Limit: t.AskLimit, Diff: t.AskDiff,
	}
	if !t.AskLimit {
		v.Always = or(t.Limit, "all hosts of "+or(t.Summary.Inventory.Name, "its inventory"))
	}
	return v
}

func (a *AWX) Templates(ctx context.Context) ([]Template, error) {
	list, err := pages[awxTemplate](ctx, a, "job_templates/", url.Values{"order_by": {"name"}})
	if err != nil {
		return nil, err
	}
	out := []Template{}
	for i := range list {
		if can := list[i].Summary.Can.Start; can == nil || *can {
			out = append(out, a.template(&list[i]))
		}
	}
	return out, nil
}

type awxHost struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	About     string `json:"description"`
	Enabled   bool   `json:"enabled"`
	Variables string `json:"variables"`
	Summary   struct {
		Inventory struct {
			Name string `json:"name"`
		} `json:"inventory"`
		Groups struct {
			Results []struct {
				Name string `json:"name"`
			} `json:"results"`
		} `json:"groups"`
	} `json:"summary_fields"`
}

// variable finds a value in variables that are written as YAML or JSON.
func variable(text, name string) string {
	m := regexp.MustCompile(`(?m)(?:^|[{,])\s*"?` + regexp.QuoteMeta(name) + `"?\s*:\s*(?:"([^"\n]*)"|'([^'\n]*)'|([^\s,}#]+))`).FindStringSubmatch(text)
	if m == nil {
		return ""
	}
	if v := m[1] + m[2] + m[3]; !strings.Contains(v, "{{") {
		return v
	}
	return ""
}

func (a *AWX) Template(ctx context.Context, id string) (*TemplateDetail, error) {
	var t awxTemplate
	p := "job_templates/" + path(id) + "/"
	if err := a.do(ctx, http.MethodGet, p, nil, nil, &t); err != nil {
		return nil, err
	}
	d := &TemplateDetail{inventory: t.Inventory, Template: a.template(&t), Questions: []Question{}, Hosts: []Known{}}
	var l struct {
		Passwords []string `json:"passwords_needed_to_start"`
		Variables []string `json:"variables_needed_to_start"`
		Inventory bool     `json:"inventory_needed_to_start"`
	}
	if err := a.do(ctx, http.MethodGet, p+"launch/", nil, nil, &l); err != nil {
		return nil, err
	}
	if l.Inventory {
		return nil, errors.New("this template has no inventory of its own. Start it in the browser")
	}
	for _, n := range l.Passwords {
		if strings.TrimSpace(n) == "" {
			return nil, errors.New("the controller returned an empty credential field name")
		}
		d.Questions = append(d.Questions, Question{Variable: n, Label: strings.ToUpper(n[:1]) + strings.ReplaceAll(n[1:], "_", " "), Kind: "password", Required: true, Password: true})
	}
	if t.Survey {
		var s struct {
			Spec []struct {
				Name     string `json:"question_name"`
				About    string `json:"question_description"`
				Required bool   `json:"required"`
				Type     string `json:"type"`
				Variable string `json:"variable"`
				Choices  any    `json:"choices"`
				Default  any    `json:"default"`
			} `json:"spec"`
		}
		if err := a.do(ctx, http.MethodGet, p+"survey_spec/", nil, nil, &s); err != nil {
			return nil, err
		}
		for _, x := range s.Spec {
			q := Question{Variable: x.Variable, Label: x.Name, About: x.About, Required: x.Required}
			q.Kind = map[string]string{"textarea": "area", "password": "password", "integer": "number", "float": "number", "multiplechoice": "choice", "multiselect": "choices"}[x.Type]
			q.Kind = or(q.Kind, "text")
			switch c := x.Choices.(type) {
			case string:
				q.Choices = strings.FieldsFunc(c, func(r rune) bool { return r == '\n' })
			case []any:
				for _, v := range c {
					q.Choices = append(q.Choices, fmt.Sprint(v))
				}
			}
			switch v := x.Default.(type) {
			case nil:
			case float64:
				q.Default = strconv.FormatFloat(v, 'f', -1, 64)
			default:
				q.Default = fmt.Sprint(v)
			}
			if q.Default == "$encrypted$" { // the controller fills it in
				q.Default, q.Required = "", false
			}
			d.Questions = append(d.Questions, q)
		}
	}
	if t.Inventory != 0 {
		hosts, err := pages[awxHost](ctx, a, "inventories/"+strconv.Itoa(t.Inventory)+"/hosts/", url.Values{"order_by": {"name"}})
		if err != nil && !isStatus(err, 403) {
			return nil, err
		}
		for _, h := range hosts {
			if h.Enabled {
				d.Hosts = append(d.Hosts, Known{h.Name, variable(h.Variables, "ansible_host")})
			}
		}
	}
	return d, nil
}

func (a *AWX) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	list, err := pages[awxHost](ctx, a, "hosts/", url.Values{"order_by": {"name"}})
	if err != nil {
		return nil, err
	}
	var out []Host
	for _, x := range list {
		h := ansibleHost(x.Name, func(n string) string { return variable(x.Variables, n) })
		h.ID = strconv.Itoa(x.ID)
		h.Notes = x.About
		h.attr("inventory", x.Summary.Inventory.Name)
		h.attr("enabled", strconv.FormatBool(x.Enabled))
		for _, g := range x.Summary.Groups.Results {
			h.attr("group", g.Name)
			h.Tags = append(h.Tags, g.Name)
		}
		if want(&h) {
			out = append(out, h)
		}
	}
	return out, nil
}

func ansibleHost(name string, v func(string) string) Host {
	h := Host{ID: name, Name: name, Attrs: map[string][]string{}, Addr: map[string]string{"": or(v("ansible_host"), name), "name": name}}
	for key, n := range map[string]string{"user": "ansible_user", "port": "ansible_port"} {
		h.Addr[key] = or(v(n), v(strings.Replace(n, "ansible_", "ansible_ssh_", 1)))
	}
	h.attr("name", name)
	h.attr("address", h.Addr[""])
	h.attr("system", v("ansible_network_os"))
	return h
}

func (a *AWX) Launch(ctx context.Context, l Launch, w Watch) (Result, error) {
	d, err := a.Template(ctx, l.Template) // as it is now, not as the window has it
	if err != nil {
		return Result{}, err
	}
	limit, err := l.limit()
	if err != nil {
		return Result{}, err
	}
	switch {
	case l.DryRun && !d.DryRun:
		return Result{}, errors.New("this template would not make a dry run. In the controller, switch on “Prompt on launch” at its job type")
	case limit != "" && !d.Limit:
		return Result{}, fmt.Errorf("this template always runs on %s. In the controller, switch on “Prompt on launch” at its limit", d.Always)
	}
	in := map[string]any{}
	if limit != "" {
		in["limit"] = limit
	}
	kind := "run"
	if l.DryRun {
		kind = "check"
	}
	if !d.Checks && d.DryRun {
		in["job_type"] = kind
	}
	if d.Diff {
		in["diff_mode"] = l.Diff
	}
	vars, passwords := map[string]any{}, map[string]string{}
	for _, q := range d.Questions {
		v := l.Answers[q.Variable]
		if v == "" {
			if q.Required {
				return Result{}, fmt.Errorf("%s: a value is needed", q.Label)
			}
			continue
		}
		switch {
		case q.Password:
			passwords[q.Variable] = v
		case q.Kind == "number":
			if _, err := strconv.ParseFloat(v, 64); err != nil {
				return Result{}, fmt.Errorf("%s: %q is no number", q.Label, v)
			}
			vars[q.Variable] = json.Number(v)
		case q.Kind == "choices":
			vars[q.Variable] = strings.Split(v, "\n")
		default:
			vars[q.Variable] = v
		}
	}
	if len(vars) > 0 {
		in["extra_vars"] = vars
	}
	if len(passwords) > 0 {
		in["credential_passwords"] = passwords
	}
	var job struct {
		Job     int            `json:"job"`
		ID      int            `json:"id"`
		Type    string         `json:"type"`
		JobType string         `json:"job_type"`
		Limit   string         `json:"limit"`
		Ignored map[string]any `json:"ignored_fields"`
	}
	targets := d.Hosts
	if limit != "" {
		if d.inventory == 0 || len(d.Hosts) == 0 {
			return Result{}, errInventory
		}
		groups, err := pages[struct{ Name string }](ctx, a, "inventories/"+strconv.Itoa(d.inventory)+"/groups/", url.Values{"order_by": {"name"}})
		if err != nil {
			return Result{}, fmt.Errorf("cannot verify inventory groups: %w", err)
		}
		names := map[string]bool{}
		for _, g := range groups {
			if g.Name == "" {
				return Result{}, errInventory
			}
			names[g.Name] = true
		}
		targets, err = resolveTargets(l.Hosts, d.Hosts, names)
		if err != nil {
			return Result{}, err
		}
	}
	if w.Authorize != nil {
		if err := w.Authorize(targets, l.DryRun || d.Checks); err != nil {
			return Result{}, err
		}
	}
	if err := a.do(ctx, http.MethodPost, "job_templates/"+path(l.Template)+"/launch/", nil, in, &job); err != nil {
		return Result{}, err
	}
	kinds := "jobs"
	if job.Type == "workflow_job" { // it is cut into slices
		kinds = "workflow_jobs"
	}
	if job.Job <= 0 && job.ID <= 0 {
		return Result{}, errors.New("the controller did not identify the launched job. Check it in the controller immediately")
	}
	id := strconv.Itoa(job.Job)
	if job.Job <= 0 {
		id = strconv.Itoa(job.ID)
	}
	w.Note("Job " + id)
	if w.ID != nil && kinds == "jobs" {
		w.ID(id)
	}
	resource := kinds + "/" + id + "/"
	cancel := func() Result { return a.cancelJob(ctx, resource, id) }
	_, ignoredLimit := job.Ignored["limit"]
	_, ignoredType := job.Ignored["job_type"]
	check := l.DryRun || d.Checks
	if !ignoredLimit && !ignoredType && (check && job.JobType == "" || limit != "" && job.Limit == "") {
		// Some controller versions send only the job number after launch.
		var current struct {
			JobType string `json:"job_type"`
			Limit   string
		}
		if err := a.do(ctx, http.MethodGet, resource, nil, nil, &current); err == nil {
			if job.JobType == "" {
				job.JobType = current.JobType
			}
			if job.Limit == "" {
				job.Limit = current.Limit
			}
		}
	}
	if ignoredLimit || ignoredType || check && job.JobType != "check" || limit != "" && job.Limit != limit {
		res := cancel()
		return res, fmt.Errorf("the controller did not confirm the requested hosts or check mode. %s", res.Text)
	}
	if kinds == "workflow_jobs" {
		return Result{"running", "Job " + id + " runs in slices. Follow it in the browser"}, nil
	}
	return a.follow(ctx, id, cancel, w)
}

func (a *AWX) follow(ctx context.Context, id string, cancel func() Result, w Watch) (Result, error) {
	var t tally
	line, patience := 0, 30
	for {
		var j struct {
			Status      string `json:"status"`
			Explanation string `json:"job_explanation"`
			Complete    *bool  `json:"event_processing_finished"`
		}
		var out struct {
			Range struct {
				End int `json:"end"`
			} `json:"range"`
			Content string `json:"content"`
		}
		err := a.do(ctx, http.MethodGet, "jobs/"+id+"/", nil, nil, &j)
		if err == nil {
			err = a.do(ctx, http.MethodGet, "jobs/"+id+"/stdout/", url.Values{"format": {"json"}, "start_line": {strconv.Itoa(line)}}, nil, &out)
		}
		if ctx.Err() != nil {
			return cancel(), ctx.Err()
		}
		if err != nil {
			if patience--; patience < 0 || isStatus(err, 401, 403, 404) {
				return Result{}, fmt.Errorf("job %s was started, but cannot be watched: %w", id, err)
			}
		} else {
			if text := ansi.ReplaceAllString(out.Content, ""); text != "" && out.Range.End > line {
				if !strings.HasSuffix(text, "\n") {
					text += "\n"
				}
				line = out.Range.End
				t.add(text)
				w.Text(text)
				patience = 30
			}
			s := awxStates[j.Status]
			if s.State != "running" && s.State != "" {
				if (j.Complete == nil || *j.Complete) || patience <= 0 {
					if j.Explanation != "" {
						w.Text(j.Explanation + "\n")
					}
					if s.State == "stopped" {
						return s, nil
					}
					return t.result(s.State == "failed"), nil
				}
				patience--
			}
		}
		select {
		case <-time.After(a.every):
		case <-ctx.Done():
		}
	}
}

// Runs lists the latest jobs of a template.
func (a *AWX) Runs(ctx context.Context, template string) ([]Past, error) {
	var v struct {
		Results []struct {
			ID       int       `json:"id"`
			Status   string    `json:"status"`
			JobType  string    `json:"job_type"`
			Launched string    `json:"launch_type"`
			Created  time.Time `json:"created"`
			Started  time.Time `json:"started"`
			Elapsed  float64   `json:"elapsed"`
			Summary  struct {
				By struct {
					Username string `json:"username"`
				} `json:"created_by"`
				Schedule struct {
					Name string `json:"name"`
				} `json:"schedule"`
				Hosts map[string]int `json:"host_status_counts"`
			} `json:"summary_fields"`
		} `json:"results"`
	}
	if err := a.do(ctx, http.MethodGet, "job_templates/"+path(template)+"/jobs/", url.Values{"order_by": {"-id"}, "page_size": {"30"}}, nil, &v); err != nil {
		return nil, err
	}
	out := []Past{}
	for _, j := range v.Results {
		s := awxStates[j.Status]
		if n := j.Summary.Hosts["changed"]; n > 0 && s.State == "ok" {
			s = Result{"changed", "Changed " + strconv.Itoa(n)}
		}
		p := Past{ID: strconv.Itoa(j.ID), State: s.State, Text: s.Text, By: j.Summary.By.Username, At: j.Started, Seconds: j.Elapsed}
		if p.At.IsZero() {
			p.At = j.Created
		}
		if j.Launched == "scheduled" {
			p.By = or(j.Summary.Schedule.Name, "a schedule")
		}
		if j.JobType == "check" {
			p.Kind = "dry run"
		}
		out = append(out, p)
	}
	return out, nil
}

// awxEvent is the result of a task on a device.
type awxEvent struct {
	Event string `json:"event"`
	Data  struct {
		Play     string         `json:"play"`
		Task     string         `json:"task"`
		Module   string         `json:"task_action"`
		Host     string         `json:"host"`
		Role     string         `json:"role"`
		Duration *float64       `json:"duration"`
		Ignore   bool           `json:"ignore_errors"`
		Res      map[string]any `json:"res"`

		// At the end, by device.
		OK      map[string]int `json:"ok"`
		Changed map[string]int `json:"changed"`
		Failed  map[string]int `json:"failures"`
		Dark    map[string]int `json:"dark"`
		Skipped map[string]int `json:"skipped"`
	} `json:"event_data"`
}

var awxResults = map[string]string{"runner_on_ok": "ok", "runner_on_failed": "failed", "runner_on_unreachable": "unreachable", "runner_on_skipped": "skipped", "runner_item_on_ok": "ok", "runner_item_on_failed": "failed", "runner_item_on_skipped": "skipped"}

// Detail tells what a job has done on each device.
func (a *AWX) Detail(ctx context.Context, _, job string) (*Detail, error) {
	d := &Detail{}
	var log struct {
		Content string `json:"content"`
	}
	if err := a.do(ctx, http.MethodGet, "jobs/"+path(job)+"/stdout/", url.Values{"format": {"json"}}, nil, &log); err != nil {
		return nil, err
	}
	d.Output = ansi.ReplaceAllString(log.Content, "")
	kinds := []string{"playbook_on_stats"}
	for k := range awxResults {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)
	var all steps
	var ends map[string]string
	root, err := a.root(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{"event__in": {strings.Join(kinds, ",")}, "order_by": {"counter"}, "page_size": {"200"}}
	for p := root + "jobs/" + path(job) + "/job_events/"; p != "" && !all.full; q = nil {
		var v struct {
			Next    string     `json:"next"`
			Results []awxEvent `json:"results"`
		}
		if err := a.c.Do(ctx, http.MethodGet, p, q, nil, &v); err != nil {
			return nil, err
		}
		for i := range v.Results {
			x := &v.Results[i].Data
			if v.Results[i].Event == "playbook_on_stats" {
				ends = map[string]string{}
				for _, m := range []struct {
					state string
					hosts map[string]int
				}{{"skipped", x.Skipped}, {"ok", x.OK}, {"changed", x.Changed}, {"failed", x.Failed}, {"unreachable", x.Dark}} {
					for h, n := range m.hosts {
						if n > 0 {
							ends[h] = worse(ends[h], m.state)
						}
					}
				}
				continue
			}
			state := awxResults[v.Results[i].Event]
			if state == "" || x.Host == "" {
				continue
			}
			if state == "ok" && x.Res["changed"] == true {
				state = "changed"
			}
			if state == "failed" && x.Ignore {
				state = "ignored"
			}
			s := Step{Name: x.Task, Play: x.Play, Module: x.Module, State: state, Seconds: x.Duration}
			if x.Role != "" {
				s.Name = x.Role + " : " + x.Task
			}
			isItem := strings.HasPrefix(v.Results[i].Event, "runner_item_")
			results, _ := x.Res["results"].([]any)
			s.fill(x.Res)
			if isItem {
				all.add(x.Host, s, itemName(x.Res), true)
				continue
			}
			// The end of a loop repeats its items.
			if h := all.host(x.Host); len(results) > 0 && len(h.Steps) > 0 {
				if last := &h.Steps[len(h.Steps)-1]; last.Items != nil && last.Name == s.Name && last.Play == s.Play {
					last.State, last.Seconds, last.Message = s.State, s.Seconds, s.Message
					continue
				}
			}
			all.add(x.Host, s, "", false)
		}
		p = v.Next
	}
	if len(all.hosts) > 0 {
		d.Report = all.report(ends)
	}
	return d, nil
}

func itemName(res map[string]any) string {
	name, _ := res["ansible_loop_var"].(string)
	if v, ok := res["_ansible_item_label"]; ok {
		return said(v)
	}
	return said(res[or(name, "item")])
}

// ---- programs

// Playbooks runs the playbooks of a folder with the programs of Ansible.
type Playbooks struct {
	Run       Runner
	Dir       string
	Inventory string
	Tool      string // folder of the programs, or ansible-playbook with its folder
}

func (p *Playbooks) tool(name string) string {
	dir := strings.TrimRight(strings.TrimSuffix(p.Tool, "ansible-playbook"), "/")
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func (p *Playbooks) inventory(args ...string) []string {
	if p.Inventory != "" {
		args = append(args, "-i", p.Inventory)
	}
	return args
}

func (p *Playbooks) Check(ctx context.Context) (string, error) {
	b, err := output(ctx, p.Run, p.Dir, p.tool("ansible-playbook"), "--version")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(first) + " on " + p.Run.Where(), nil
}

var (
	isPlay   = regexp.MustCompile(`(?m)^(?:- |  )(?:hosts|(?:ansible\.builtin\.)?import_playbook)\s*:`)
	isMap    = regexp.MustCompile(`(?m)^["'\w]`) // like an inventory, playbooks are lists
	playName = regexp.MustCompile(`(?m)^- name:\s*(.+?)\s*$`)
	noPlays  = regexp.MustCompile(`(?:^|/)(?:roles|tasks|handlers|vars|defaults|meta|templates|group_vars|host_vars|collections|molecule|\.\w+)/`)
)

func (p *Playbooks) Templates(ctx context.Context) ([]Template, error) {
	files, err := p.Run.Files(ctx, p.Dir, ".yml", ".yaml")
	if err != nil {
		return nil, err
	}
	out := []Template{}
	for _, f := range files {
		if noPlays.MatchString(f.Name) || !isPlay.MatchString(f.Head) || isMap.MatchString(f.Head) {
			continue
		}
		t := Template{ID: f.Name, Name: f.Name, Playbook: f.Name, DryRun: true, Limit: true, Diff: true}
		if m := playName.FindStringSubmatch(f.Head); m != nil {
			t.Name = strings.Trim(m[1], `"'`)
		}
		out = append(out, t)
	}
	return out, nil
}

func (p *Playbooks) list(ctx context.Context) ([]Host, error) {
	return p.inventoryList(ctx, nil)
}
func (p *Playbooks) inventoryList(ctx context.Context, groupNames map[string]bool) ([]Host, error) {
	b, err := output(ctx, p.Run, p.Dir, p.inventory(p.tool("ansible-inventory"), "--list")...)
	if err != nil {
		return nil, err
	}
	// Warnings may come before the JSON.
	if i := strings.IndexByte(string(b), '{'); i > 0 {
		b = b[i:]
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, errors.New("ansible-inventory sent an answer that cannot be read")
	}
	var meta struct {
		Vars map[string]map[string]any `json:"hostvars"`
	}
	json.Unmarshal(raw["_meta"], &meta)
	groups := map[string][]string{}
	for name, r := range raw {
		var g struct {
			Hosts []string `json:"hosts"`
		}
		if name != "_meta" {
			if json.Unmarshal(r, &g) != nil {
				return nil, errInventory
			}
			if groupNames != nil {
				groupNames[name] = true
			}
			for _, h := range g.Hosts {
				groups[h] = append(groups[h], name)
			}
		}
	}
	out := []Host{}
	for name, g := range groups {
		h := ansibleHost(name, func(n string) string {
			if v := meta.Vars[name][n]; v != nil && !strings.Contains(fmt.Sprint(v), "{{") {
				return fmt.Sprint(v)
			}
			return ""
		})
		slices.Sort(g)
		h.attr("group", g...)
		h.Tags = slices.DeleteFunc(slices.Clone(g), func(s string) bool { return s == "ungrouped" || s == "all" })
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b Host) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (p *Playbooks) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	list, err := p.list(ctx)
	return slices.DeleteFunc(list, func(h Host) bool { return !want(&h) }), err
}

func (p *Playbooks) Template(ctx context.Context, id string) (*TemplateDetail, error) {
	list, err := p.Templates(ctx)
	if err != nil {
		return nil, err
	}
	for _, t := range list {
		if t.ID != id {
			continue
		}
		hosts, err := p.list(ctx)
		if err != nil {
			return nil, err
		}
		d := &TemplateDetail{Template: t, Questions: []Question{}, Hosts: []Known{}}
		for _, h := range hosts {
			d.Hosts = append(d.Hosts, Known{h.Name, h.Addr[""]})
		}
		return d, nil
	}
	return nil, errors.New("this playbook does not exist any more")
}

func (p *Playbooks) Launch(ctx context.Context, l Launch, w Watch) (Result, error) {
	limit, err := l.limit()
	if err != nil {
		return Result{}, err
	}
	// -v prints what each task returned, which becomes the report.
	args := p.inventory(p.tool("ansible-playbook"), "-v")
	if limit != "" {
		args = append(args, "--limit", limit)
	}
	if l.DryRun {
		args = append(args, "--check")
	}
	if l.Diff {
		args = append(args, "--diff")
	}
	var targets []Known
	if limit != "" {
		groups := map[string]bool{}
		list, err := p.inventoryList(ctx, groups)
		if err != nil {
			return Result{}, err
		}
		var inventory []Known
		for _, h := range list {
			inventory = append(inventory, Known{h.Name, h.Addr[""]})
		}
		targets, err = resolveTargets(l.Hosts, inventory, groups)
		if err != nil {
			return Result{}, err
		}
		probe := append(slices.Clone(args), "--list-hosts", "--", l.Template)
		out, err := output(ctx, p.Run, p.Dir, probe...)
		if err != nil {
			return Result{}, fmt.Errorf("cannot verify playbook targets: %w", err)
		}
		if err := verifyHostList(out, l.Hosts); err != nil {
			return Result{}, err
		}
	}
	if w.Authorize != nil {
		if err := w.Authorize(targets, l.DryRun); err != nil {
			return Result{}, err
		}
	}
	args = append(args, "--", l.Template)
	w.Note("On " + p.Run.Where())
	var t tally
	read := &playbookOutput{now: time.Now}
	o := &lines{func(s string) {
		var out strings.Builder
		for l := range strings.Lines(s) {
			out.WriteString(read.line(strings.TrimSuffix(l, "\n")))
		}
		t.add(out.String())
		w.Text(out.String())
	}, ""}
	err = p.Run.Run(ctx, p.Dir, append(slices.Clone(quietEnv), verbose...), args, o, o)
	o.flush()
	if w.Report != nil {
		w.Report(read.report(read.ends))
	}
	if ctx.Err() != nil {
		return Result{"stopped", "Stopped"}, ctx.Err()
	}
	if incompleteOutput(err) {
		r := t.result(false)
		w.Text("\n" + outputWarning + "\n")
		if t.hosts == 0 {
			return Result{}, errors.New("playbook exited successfully but its recap is missing. Check the hosts before running it again")
		}
		r.Text += " · " + outputWarning
		return r, nil
	}
	if err != nil && (ExitCode(err) < 0 || ExitCode(err) == 127) {
		return Result{}, err
	}
	return t.result(err != nil), nil
}
