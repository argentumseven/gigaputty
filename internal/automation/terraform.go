package automation

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	pathpkg "path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Terraform plans and applies: with a server, or with the program.
type Terraform interface {
	Inventory
	Workspaces(ctx context.Context) ([]Workspace, error)
	// Plan describes the latest plan of a workspace.
	Plan(ctx context.Context, workspace string) (*Plan, error)
	// Start makes a new plan, which is never applied by itself.
	Start(ctx context.Context, workspace string, w Watch) (Result, error)
	Apply(ctx context.Context, workspace, run string, w Watch) (Result, error)
	Discard(ctx context.Context, workspace, run string) error
}

// Keeper is a server that keeps its runs, so that they can be looked at later.
type Keeper interface {
	// Runs lists the latest runs of a template or workspace.
	Runs(ctx context.Context, key string) ([]Past, error)
	Detail(ctx context.Context, key, run string) (*Detail, error)
}

// Workspace is a configuration with its state.
type Workspace struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	State string    `json:"state"` // waiting, ok, drifted, failed, running, stopped or nothing
	Text  string    `json:"text"`
	At    time.Time `json:"at,omitzero"`
	URL   string    `json:"url,omitempty"`
}

// Plan is what would change.
type Plan struct {
	Run     string   `json:"run"`
	State   string   `json:"state"`
	Text    string   `json:"text"`
	Add     int      `json:"add"`
	Change  int      `json:"change"`
	Destroy int      `json:"destroy"`
	Import  int      `json:"import"`
	Known   bool     `json:"known"` // whether the numbers are
	Apply   bool     `json:"apply"` // whether it can be applied now
	Discard bool     `json:"discard"`
	Output  string   `json:"output"`
	Outputs []Output `json:"outputs"`

	changes []Change
}

// Output is a value that a workspace gives away.
type Output struct {
	Name   string  `json:"name"`
	Value  string  `json:"value"`
	Secret bool    `json:"secret,omitempty"`
	Hosts  []Known `json:"hosts"` // the addresses in it
}

var (
	dnsName = regexp.MustCompile(`^(?i)[a-z0-9_]([a-z0-9_-]*[a-z0-9])?(\.[a-z0-9_]([a-z0-9_-]*[a-z0-9])?)+\.?$`)
	ending  = regexp.MustCompile(`(?i)[-_](?:public|private)?[-_]?(?:ip|ipv4|ipv6|address|addr|dns|dns_name|fqdn|hostname|host)(?:e?s)?$`)
	number  = regexp.MustCompile(`^[\d.]+$`)
)

func address(s string) bool {
	if a, err := netip.ParseAddr(s); err == nil {
		return !a.IsUnspecified()
	}
	return len(s) < 254 && dnsName.MatchString(s) && !number.MatchString(s)
}

// newOutput finds the addresses in a value.
func newOutput(name string, secret bool, raw json.RawMessage) Output {
	o := Output{Name: name, Secret: secret, Hosts: []Known{}}
	if secret {
		return o
	}
	if o.Value = strings.TrimSpace(string(raw)); json.Unmarshal(raw, &o.Value) != nil {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			o.Value = clip(pretty(v))
		}
		if l, ok := v.([]any); ok && !slices.ContainsFunc(l, func(x any) bool { _, plain := x.(string); return !plain }) {
			o.Value = clip(strings.ReplaceAll(said(v), "\n", ", "))
		}
	}
	short := or(ending.ReplaceAllString(name, ""), name)
	var v any
	json.Unmarshal(raw, &v)
	add := func(name string, v any) {
		if s, ok := v.(string); ok && address(s) {
			o.Hosts = append(o.Hosts, Known{name, s})
		}
	}
	switch v := v.(type) {
	case string:
		add(short, v)
	case []any:
		for i, x := range v {
			add(short+"-"+strconv.Itoa(i+1), x)
		}
	case map[string]any:
		for k, x := range v {
			add(k, x)
		}
		slices.SortFunc(o.Hosts, func(a, b Known) int { return strings.Compare(a.Name, b.Name) })
	}
	return o
}

func outputHosts(workspace string, list []Output, want func(*Host) bool) (out []Host) {
	for _, o := range list {
		for _, k := range o.Hosts {
			h := Host{ID: workspace + "/" + o.Name + "/" + k.Name, Name: k.Name, Attrs: map[string][]string{}, Addr: map[string]string{"": k.Addr, "name": k.Name}}
			h.attr("name", k.Name)
			h.attr("workspace", workspace)
			h.attr("output", o.Name)
			h.attr("address", k.Addr)
			if want(&h) {
				out = append(out, h)
			}
		}
	}
	return out
}

// ---- server

// TFE is HCP Terraform or a Terraform Enterprise server.
type TFE struct {
	c     *Client
	every time.Duration

	mu  sync.Mutex // several windows can ask at the same time
	org string
}

func NewTFE(c *Client, org, token string) *TFE {
	c.Header.Set("Authorization", "Bearer "+strings.TrimSpace(token))
	c.Header.Set("Content-Type", "application/vnd.api+json")
	c.Header.Set("Accept", "application/vnd.api+json")
	return &TFE{c: c, org: org, every: 1500 * time.Millisecond}
}

func (t *TFE) do(ctx context.Context, method, p string, q url.Values, in, out any) error {
	return t.c.Do(ctx, method, t.c.Base.Path+"/api/v2/"+p, q, in, out)
}

// resource is an object of a JSON:API answer.
type resource[T any] struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Attributes T      `json:"attributes"`
	Relations  map[string]struct {
		Data json.RawMessage `json:"data"`
	} `json:"relationships"`
}

func (r *resource[T]) related(name string) string {
	var v struct {
		ID string `json:"id"`
	}
	json.Unmarshal(r.Relations[name].Data, &v)
	return v.ID
}

type tfRun struct {
	Status  string    `json:"status"`
	Created time.Time `json:"created-at"`
	Changes *bool     `json:"has-changes"`
	Only    bool      `json:"plan-only"`
	Destroy bool      `json:"is-destroy"`
	Actions struct {
		Confirm bool `json:"is-confirmable"`
		Discard bool `json:"is-discardable"`
		Cancel  bool `json:"is-cancelable"`
	} `json:"actions"`
	May struct {
		Apply   *bool `json:"can-apply"`
		Discard *bool `json:"can-discard"`
	} `json:"permissions"`
}

// state translates the many states of a run.
func (r *tfRun) state() Result {
	if r.Actions.Confirm {
		return Result{"waiting", "Plan waiting"}
	}
	switch r.Status {
	case "applied":
		return Result{"ok", "Applied"}
	case "planned_and_finished", "planned_and_saved":
		if r.Changes != nil && *r.Changes {
			return Result{"changed", "Would change"}
		}
		return Result{"ok", "No changes"}
	case "errored":
		return Result{"failed", "Failed"}
	case "policy_soft_failed", "policy_override", "tf_policy_override":
		return Result{"failed", "Stopped by a policy"}
	case "discarded":
		return Result{"stopped", "Discarded"}
	case "canceled", "force_canceled":
		return Result{"stopped", "Canceled"}
	case "":
		return Result{}
	case "pending":
		return Result{"running", "Waits its turn"}
	case "confirmed", "apply_queued", "queuing_apply", "pre_apply_running", "pre_apply_completed", "applying":
		return Result{"running", "Applying"}
	}
	return Result{"running", "Planning"}
}

type tfWorkspace struct {
	Name     string `json:"name"`
	Assessed bool   `json:"assessments-enabled"`
}

func (t *TFE) name(ctx context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.org != "" {
		return t.org, nil
	}
	var v struct {
		Data []resource[struct{}] `json:"data"`
	}
	if err := t.do(ctx, http.MethodGet, "organizations", nil, nil, &v); err != nil {
		return "", err
	}
	if len(v.Data) != 1 {
		var names []string
		for _, o := range v.Data {
			names = append(names, o.ID)
		}
		return "", errors.New("enter the organization of this connection" + map[bool]string{true: ", one of " + strings.Join(names, ", ")}[len(names) > 0])
	}
	t.org = v.Data[0].ID
	return t.org, nil
}

func (t *TFE) Check(ctx context.Context) (string, error) {
	org, err := t.name(ctx)
	if err != nil {
		return "", err
	}
	var v struct {
		Meta struct {
			Pages struct {
				Total int `json:"total-count"`
			} `json:"pagination"`
		} `json:"meta"`
	}
	err = t.do(ctx, http.MethodGet, "organizations/"+path(org)+"/workspaces", url.Values{"page[size]": {"1"}}, nil, &v)
	return org + ", " + plural(v.Meta.Pages.Total, "workspace", "workspaces"), err
}

func (t *TFE) Workspaces(ctx context.Context) ([]Workspace, error) {
	org, err := t.name(ctx)
	if err != nil {
		return nil, err
	}
	out := []Workspace{}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	var drifted sync.Map
	for page := 1; page > 0; {
		var v struct {
			Data     []resource[tfWorkspace] `json:"data"`
			Included []resource[tfRun]       `json:"included"`
			Meta     struct {
				Pages struct {
					Next int `json:"next-page"`
				} `json:"pagination"`
			} `json:"meta"`
		}
		q := url.Values{"page[size]": {"100"}, "page[number]": {strconv.Itoa(page)}, "include": {"current_run"}}
		if err := t.do(ctx, http.MethodGet, "organizations/"+path(org)+"/workspaces", q, nil, &v); err != nil {
			return nil, err
		}
		for _, w := range v.Data {
			x := Workspace{ID: w.ID, Name: w.Attributes.Name, URL: t.c.Base.String() + "/app/" + path(org, "workspaces", w.Attributes.Name), Text: "No runs yet"}
			run := w.related("current-run")
			for _, r := range v.Included {
				if r.Type == "runs" && r.ID == run && run != "" {
					s := r.Attributes.state()
					x.State, x.Text, x.At = s.State, s.Text, r.Attributes.Created
				}
			}
			if w.Attributes.Assessed {
				wg.Go(func() {
					slots <- struct{}{}
					defer func() { <-slots }()
					var a struct {
						Data resource[struct {
							Drifted bool `json:"drifted"`
						}] `json:"data"`
					}
					// Not every server has this. Then nothing is said about drift.
					if t.do(ctx, http.MethodGet, "workspaces/"+path(w.ID)+"/current-assessment-result", nil, nil, &a) == nil && a.Data.Attributes.Drifted {
						drifted.Store(w.ID, true)
					}
				})
			}
			out = append(out, x)
		}
		page = v.Meta.Pages.Next
	}
	wg.Wait()
	for i := range out {
		if _, ok := drifted.Load(out[i].ID); ok && out[i].State == "ok" {
			out[i].State, out[i].Text = "drifted", "Drifted"
		}
	}
	return out, ctx.Err()
}

// step is a plan or an apply.
type step struct {
	Status  string `json:"status"`
	Add     int    `json:"resource-additions"`
	Change  int    `json:"resource-changes"`
	Destroy int    `json:"resource-destructions"`
	Import  int    `json:"resource-imports"`
	Log     string `json:"log-read-url"`
}

func (t *TFE) run(ctx context.Context, id string) (r resource[tfRun], err error) {
	v := struct {
		Data *resource[tfRun] `json:"data"`
	}{&r}
	return r, t.do(ctx, http.MethodGet, "runs/"+path(id), nil, nil, &v)
}

func (t *TFE) step(ctx context.Context, r *resource[tfRun], kind string) (s step) {
	id := r.related(kind)
	if id == "" {
		return s
	}
	var v struct {
		Data resource[step] `json:"data"`
	}
	kinds := map[string]string{"plan": "plans/", "apply": "applies/"}
	t.do(ctx, http.MethodGet, kinds[kind]+path(id), nil, nil, &v)
	return v.Data.Attributes
}

func (t *TFE) Plan(ctx context.Context, workspace string) (*Plan, error) {
	var w struct {
		Data resource[tfWorkspace] `json:"data"`
	}
	if err := t.do(ctx, http.MethodGet, "workspaces/"+path(workspace), nil, nil, &w); err != nil {
		return nil, err
	}
	p := &Plan{Text: "No runs yet"}
	var err error
	if p.Outputs, err = t.outputs(ctx, workspace); err != nil && !isStatus(err, 403, 404, 503) {
		return nil, err
	}
	id := w.Data.related("current-run")
	if id == "" {
		return p, nil
	}
	r, err := t.run(ctx, id)
	if err != nil {
		return nil, err
	}
	x, s := &r.Attributes, r.Attributes.state()
	plan := t.step(ctx, &r, "plan")
	p.Run, p.State, p.Text = id, s.State, s.Text
	p.Add, p.Change, p.Destroy, p.Import, p.Known = plan.Add, plan.Change, plan.Destroy, plan.Import, plan.Status == "finished"
	may := func(b *bool) bool { return b == nil || *b }
	p.Apply = x.Actions.Confirm && may(x.May.Apply)
	p.Discard = x.Actions.Discard && may(x.May.Discard)
	l := t.log(plan.Log)
	p.Output, _ = l.read(ctx)
	if x.Status == "applied" || x.Status == "errored" {
		l := t.log(t.step(ctx, &r, "apply").Log)
		more, _ := l.read(ctx)
		p.Output += more
	}
	return p, nil
}

func (t *TFE) outputs(ctx context.Context, workspace string) ([]Output, error) {
	var v struct {
		Data []resource[struct {
			Name   string          `json:"name"`
			Secret bool            `json:"sensitive"`
			Value  json.RawMessage `json:"value"`
		}] `json:"data"`
	}
	out := []Output{}
	err := t.do(ctx, http.MethodGet, "workspaces/"+path(workspace)+"/current-state-version-outputs", nil, nil, &v)
	for _, o := range v.Data {
		out = append(out, newOutput(o.Attributes.Name, o.Attributes.Secret, o.Attributes.Value))
	}
	return out, err
}

func (t *TFE) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	list, err := t.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	var out []Host
	for _, w := range list {
		o, err := t.outputs(ctx, w.ID)
		if err != nil && !isStatus(err, 403, 404) {
			return nil, err
		}
		out = append(out, outputHosts(w.Name, o, want)...)
	}
	return out, nil
}

// tfLog reads a log that grows. Its address is signed and needs no token.
type tfLog struct {
	t    *TFE
	url  string
	at   int
	rest string
	ends bool
}

func (t *TFE) log(address string) *tfLog { return &tfLog{t: t, url: address} }

func (l *tfLog) read(ctx context.Context) (string, error) {
	s, err := l.raw(ctx)
	return readable(s), err
}

// all reads a log that has ended, as the server has it.
func (l *tfLog) all(ctx context.Context) (string, error) {
	s, err := l.raw(ctx)
	return s + l.rest, err
}

func (l *tfLog) raw(ctx context.Context) (string, error) {
	u, err := url.Parse(l.url)
	if err != nil || l.url == "" || u.Scheme != "https" && u.Scheme != l.t.c.Base.Scheme {
		return "", err
	}
	var out strings.Builder
	for range 200 {
		q := u.Query()
		q.Set("limit", "65536")
		q.Set("offset", strconv.Itoa(l.at))
		u.RawQuery = q.Encode()
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return out.String(), err
		}
		resp, err := l.t.c.HTTP.Do(r)
		if err != nil {
			return out.String(), plain(l.t.c.Name, err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode >= 400 || len(b) == 0 {
			break
		}
		l.at += len(b)
		l.rest += string(b)
		if i := strings.LastIndexByte(l.rest, '\n'); i >= 0 {
			out.WriteString(l.rest[:i+1])
			l.rest = l.rest[i+1:]
		}
		if strings.HasSuffix(l.rest, "\x03") { // the end
			out.WriteString(l.rest)
			l.rest = ""
			break
		}
	}
	return out.String(), nil
}

// readable turns a log into text. Newer versions write one JSON object a line.
func readable(s string) string {
	s = ansi.ReplaceAllString(strings.NewReplacer("\x02", "", "\x03", "").Replace(s), "")
	var out strings.Builder
	for line := range strings.Lines(s) {
		var v tfLine
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &v) != nil || v.Message == "" {
			out.WriteString(line)
			continue
		}
		switch d := v.Diagnostic; {
		case v.Type == "diagnostic":
			fmt.Fprintf(&out, "%s: %s\n", map[bool]string{true: "Warning", false: "Error"}[d.Severity == "warning"], d.Summary)
			if d.Address != "" {
				fmt.Fprintf(&out, "  with %s\n", d.Address)
			}
			if d.Detail != "" {
				out.WriteString("  " + strings.ReplaceAll(d.Detail, "\n", "\n  ") + "\n")
			}
		case v.Type == "planned_change" && v.Change.Resource.Addr != "":
			verb := map[string]string{"create": "will be created", "update": "will be updated in-place", "delete": "will be destroyed", "replace": "must be replaced", "read": "will be read during apply", "move": "has moved", "import": "will be imported"}[v.Change.Action]
			fmt.Fprintf(&out, "  # %s %s\n", v.Change.Resource.Addr, or(verb, v.Change.Action))
		default:
			out.WriteString(v.Message + "\n")
		}
	}
	return out.String()
}

func (t *TFE) Start(ctx context.Context, workspace string, w Watch) (Result, error) {
	in := map[string]any{"data": map[string]any{
		"type": "runs",
		// Without this a workspace may apply the plan by itself.
		"attributes":    map[string]any{"auto-apply": false, "message": "Started from GigaPuTTY"},
		"relationships": map[string]any{"workspace": map[string]any{"data": map[string]string{"type": "workspaces", "id": workspace}}},
	}}
	var v struct {
		Data resource[tfRun] `json:"data"`
	}
	if err := t.do(ctx, http.MethodPost, "runs", nil, in, &v); err != nil {
		return Result{}, err
	}
	r, err := t.follow(ctx, v.Data.ID, "plan", w)
	if ctx.Err() != nil {
		ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer stop()
		if x, err := t.run(ctx, v.Data.ID); err == nil {
			if x.Attributes.Actions.Cancel {
				t.do(ctx, http.MethodPost, "runs/"+path(v.Data.ID)+"/actions/cancel", nil, map[string]string{}, nil)
			} else if x.Attributes.Actions.Discard {
				t.Discard(ctx, workspace, v.Data.ID)
			}
		}
		return Result{"stopped", "Canceled"}, ctx.Err()
	}
	return r, err
}

func (t *TFE) follow(ctx context.Context, id, kind string, w Watch) (Result, error) {
	w.Note(id)
	if w.ID != nil {
		w.ID(id)
	}
	var log *tfLog
	bad, idle, last := 0, 0, ""
	for {
		r, err := t.run(ctx, id)
		if ctx.Err() != nil {
			return Result{"stopped", "No longer watched"}, ctx.Err()
		}
		if err != nil {
			if bad++; bad > 5 || isStatus(err, 401, 403, 404) {
				return Result{}, err
			}
		} else {
			bad = 0
			s := r.Attributes.state()
			if log == nil {
				if a := t.step(ctx, &r, kind).Log; a != "" {
					log = t.log(a)
				}
			}
			if log != nil {
				if text, _ := log.read(ctx); text != "" {
					w.Text(text)
				}
			}
			if last != r.Attributes.Status {
				last, idle = r.Attributes.Status, 0
				w.Note(id + ", " + strings.ToLower(s.Text))
			}
			if s.State != "running" && (kind != "apply" || s.State != "waiting") {
				if kind == "plan" && r.Attributes.Status == "applied" {
					return Result{"ok", "Applied"}, nil
				}
				return s, nil
			}
			// Someone else has to confirm it, or a check is waiting.
			if idle++; slices.Contains([]string{"planned", "cost_estimated", "policy_checked", "post_plan_completed"}, last) && idle > 10 && kind == "plan" {
				return Result{"waiting", "Plan waiting"}, nil
			}
		}
		select {
		case <-time.After(t.every):
		case <-ctx.Done():
		}
	}
}

func (t *TFE) Apply(ctx context.Context, workspace, run string, w Watch) (Result, error) {
	if err := t.do(ctx, http.MethodPost, "runs/"+path(run)+"/actions/apply", nil, map[string]string{"comment": "Confirmed in GigaPuTTY"}, nil); err != nil {
		if isStatus(err, 409) {
			return Result{}, errors.New("this plan is not waiting any more. Look at the workspace again")
		}
		return Result{}, err
	}
	return t.follow(ctx, run, "apply", w)
}

func (t *TFE) Discard(ctx context.Context, workspace, run string) error {
	err := t.do(ctx, http.MethodPost, "runs/"+path(run)+"/actions/discard", nil, map[string]string{"comment": "Discarded in GigaPuTTY"}, nil)
	if isStatus(err, 409) {
		return errors.New("this plan is not waiting any more. Look at the workspace again")
	}
	return err
}

// ---- program

// Configurations are folders with Terraform files that the program works on.
type Configurations struct {
	Run  Runner
	Dir  string
	Tool string // terraform, tofu

	mu    sync.Mutex
	plans map[string]*Plan
	// One operation owns the CLI directory until publication or cleanup.
	operation sync.Mutex
	retired   bool
	leftovers map[string]bool
	Track     func(file string, pending bool) error
}

// A plan has secret values in it, so its folder is only for its owner.
const (
	planFolder = ".terraform/gigaputty"
	planFile   = planFolder + "/plan-"
)

func (c *Configurations) args(ws string, args ...string) []string {
	return append([]string{or(c.Tool, "terraform"), "-chdir=" + ws}, args...)
}

func (c *Configurations) Check(ctx context.Context) (string, error) {
	b, err := output(ctx, c.Run, c.Dir, or(c.Tool, "terraform"), "version")
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimSpace(first) + " on " + c.Run.Where(), err
}

func (c *Configurations) Workspaces(ctx context.Context) ([]Workspace, error) {
	files, err := c.Run.Files(ctx, c.Dir, ".tf", ".tofu", ".tf.json")
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	out := []Workspace{}
	for _, f := range files {
		dir := pathpkg.Dir(f.Name)
		if slices.ContainsFunc(out, func(w Workspace) bool { return w.ID == dir }) {
			continue
		}
		w := Workspace{ID: dir, Name: dir, Text: "No plan yet"}
		if dir == "." {
			w.Name = pathpkg.Base(strings.ReplaceAll(strings.TrimRight(c.Dir, `/\`), `\`, "/"))
		}
		if p := c.plans[dir]; p != nil {
			w.State, w.Text = p.State, p.Text
		}
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b Workspace) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (c *Configurations) set(ws string, p *Plan) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.plans == nil {
		c.plans = map[string]*Plan{}
	}
	c.plans[ws] = p
}

func (c *Configurations) Plan(ctx context.Context, ws string) (*Plan, error) {
	if !validWorkspace(ws) {
		return nil, errors.New("invalid workspace folder")
	}
	p := Plan{Text: "No plan yet"}
	c.mu.Lock()
	if x := c.plans[ws]; x != nil {
		p = *x
	}
	c.mu.Unlock()
	p.Outputs, _ = c.outputs(ctx, ws) // there are none before the first apply
	return &p, nil
}

func (c *Configurations) outputs(ctx context.Context, ws string) ([]Output, error) {
	out := []Output{}
	b, err := output(ctx, c.Run, c.Dir, c.args(ws, "output", "-json", "-no-color")...)
	if err != nil {
		return out, err
	}
	var v map[string]struct {
		Sensitive bool
		Value     json.RawMessage
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return out, err
	}
	for k, x := range v {
		out = append(out, newOutput(k, x.Sensitive, x.Value))
	}
	slices.SortFunc(out, func(a, b Output) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (c *Configurations) Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error) {
	list, err := c.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	var out []Host
	var last error
	for _, w := range list {
		o, err := c.outputs(ctx, w.ID)
		if err != nil {
			last = err
		}
		out = append(out, outputHosts(w.Name, o, want)...)
	}
	if len(out) > 0 {
		last = nil
	}
	return out, last
}

// stream runs terraform with -json, which tells more. Versions before 0.15.3 do
// not know that, and are asked again without it. Neither has done anything yet
// when it does not understand its options.
func (c *Configurations) stream(ctx context.Context, w Watch, ws, command string, args ...string) (text, raw string, err error) {
	for _, option := range []string{"-json", "-no-color"} {
		var shown, all strings.Builder
		o := &lines{func(s string) {
			all.WriteString(s)
			var plain strings.Builder
			for l := range strings.Lines(s) {
				// What is planned is shown in full afterwards.
				if !strings.HasPrefix(l, "{") || !strings.Contains(l, `"type":"planned_change"`) {
					plain.WriteString(readable(l))
				}
			}
			shown.WriteString(plain.String())
			w.Text(plain.String())
		}, ""}
		err = c.Run.Run(ctx, c.Dir, quietEnv, c.args(ws, append([]string{command, "-input=false", option}, args...)...), o, o)
		o.flush()
		text, raw = shown.String(), all.String()
		if ctx.Err() != nil {
			return text, raw, ctx.Err()
		}
		if ExitCode(err) != 1 || !strings.Contains(raw, "not defined: -json") {
			break
		}
	}
	return text, raw, err
}

func validWorkspace(ws string) bool { return fs.ValidPath(ws) && !strings.ContainsAny(ws, "\\:") }

func (c *Configurations) cleanup(ctx context.Context, file string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := c.Run.Remove(ctx, c.Dir, file)
	if err == nil && c.Track != nil {
		err = c.Track(file, false)
	}
	if err != nil {
		return fmt.Errorf("could not remove temporary Terraform plan %s: %w", file, err)
	}
	delete(c.leftovers, file)
	return nil
}

func (c *Configurations) begin(ws string) error {
	if !validWorkspace(ws) {
		return errors.New("invalid workspace folder")
	}
	if !c.operation.TryLock() {
		return errors.New("another plan operation is running for this connection")
	}
	if c.retired {
		c.operation.Unlock()
		return errors.New("connection changed, reopen the workspace")
	}
	return nil
}

func (c *Configurations) Start(ctx context.Context, ws string, w Watch) (result Result, failure error) {
	if err := c.begin(ws); err != nil {
		return Result{}, err
	}
	defer c.operation.Unlock()
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	c.mu.Lock()
	old := c.plans[ws]
	c.mu.Unlock()
	if old != nil && old.Apply {
		c.set(ws, nil)
		if err := c.cleanup(ctx, pathpkg.Join(ws, planFile+old.Run)); err != nil {
			return Result{}, err
		}
	}
	run := rand.Text()
	file := planFile + run
	rel := pathpkg.Join(ws, file)
	w.Note("On " + c.Run.Where())
	c.set(ws, nil)
	if err := c.Run.Folder(ctx, c.Dir, pathpkg.Join(ws, planFolder)); err != nil {
		return Result{}, fmt.Errorf("there is no place for the plan in %s: %w", ws, err)
	}
	if c.Track != nil {
		if err := c.Track(rel, true); err != nil {
			return Result{}, err
		}
	}
	if c.leftovers == nil {
		c.leftovers = map[string]bool{}
	}
	c.leftovers[rel] = true
	defer func() {
		if result.State != "waiting" || failure != nil || ctx.Err() != nil {
			if ctx.Err() != nil {
				c.set(ws, nil)
				failure = errors.Join(failure, ctx.Err())
			}
			failure = errors.Join(failure, c.cleanup(ctx, rel))
		}
	}()
	text, raw, err := c.stream(ctx, w, ws, "plan", "-detailed-exitcode", "-out="+file)
	rep := tfReport{}
	tell := func() {
		if w.Report != nil && (rep.structured || len(rep.Changes) > 0) {
			w.Report(rep.finish(false))
		}
	}
	switch ExitCode(err) {
	case 2:
	case 1:
		p := &Plan{State: "failed", Text: "Failed", Output: text}
		c.set(ws, p)
		rep.read(raw)
		tell()
		if strings.Contains(text, `" init"`) || strings.Contains(text, "terraform init") || strings.Contains(text, "tofu init") {
			w.Text("\nThis folder is not prepared yet. Run “" + or(c.Tool, "terraform") + " init” in it once.\n")
		}
		return Result{p.State, p.Text}, nil
	default:
		if err != nil {
			return Result{"stopped", "Stopped"}, err
		}
		c.set(ws, &Plan{State: "ok", Text: "No changes", Output: text, Known: true})
		rep.read(raw)
		tell()
		return Result{"ok", "No changes"}, nil
	}
	b, err := output(ctx, c.Run, c.Dir, c.args(ws, "show", "-json", "-no-color", file)...)
	if err != nil {
		return Result{}, err
	}
	var v planned
	if err := json.Unmarshal(b, &v); err != nil {
		return Result{}, errors.New("the plan cannot be read")
	}
	if rep.read(raw); rep.structured { // then the output has only the names
		if b, err := output(ctx, c.Run, c.Dir, c.args(ws, "show", "-no-color", file)...); err == nil {
			full := "\n" + strings.TrimSpace(string(b)) + "\n"
			text += full
			w.Text(full)
		}
	}
	rep.Changes = v.changes()
	tell()
	p := &Plan{Run: run, State: "waiting", Text: "Plan waiting", Known: true, Apply: true, Discard: true, Output: text, changes: rep.Changes}
	for _, x := range v.Changes {
		for _, a := range x.Change.Actions {
			switch a {
			case "create":
				p.Add++
			case "update":
				p.Change++
			case "delete":
				p.Destroy++
			}
		}
		if len(x.Change.Importing) > 0 && string(x.Change.Importing) != "null" {
			p.Import++
		}
	}
	c.set(ws, p)
	return Result{p.State, p.Text}, nil
}

func (c *Configurations) waiting(ws, run string) (*Plan, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.plans[ws]
	if p == nil || p.Run != run || !p.Apply {
		return nil, errors.New("this plan is not waiting any more. Start a new one")
	}
	return p, nil
}

func (c *Configurations) Apply(ctx context.Context, ws, run string, w Watch) (Result, error) {
	if err := c.begin(ws); err != nil {
		return Result{}, err
	}
	defer c.operation.Unlock()
	p, err := c.waiting(ws, run)
	if err != nil {
		return Result{}, err
	}
	c.set(ws, &Plan{State: "running", Text: "Applying", Output: p.Output})
	w.Note("On " + c.Run.Where())
	text, raw, err := c.stream(ctx, w, ws, "apply", planFile+run)
	if w.Report != nil {
		rep := tfReport{Report: Report{Changes: slices.Clone(p.changes)}}
		rep.read(raw)
		w.Report(rep.finish(true))
	}
	r := Result{"ok", "Applied"}
	if ctx.Err() == nil && incompleteOutput(err) {
		err = nil
		r.Text += " · " + outputWarning
		text += "\n" + outputWarning + "\n"
		w.Text("\n" + outputWarning + "\n")
	}
	if err != nil {
		r = Result{"failed", "Failed"}
		if ctx.Err() != nil {
			r = Result{"stopped", "Stopped"}
		} else if ExitCode(err) == 1 {
			err = nil
		}
	}
	c.set(ws, &Plan{State: r.State, Text: r.Text, Output: p.Output + text})
	return r, errors.Join(err, c.cleanup(ctx, pathpkg.Join(ws, planFile+run)))
}

// Forget removes the files of all plans that wait.
func (c *Configurations) Forget(ctx context.Context) error {
	c.operation.Lock()
	defer c.operation.Unlock()
	c.retired = true
	c.mu.Lock()
	clear(c.plans)
	c.mu.Unlock()
	var failure error
	for file := range c.leftovers {
		failure = errors.Join(failure, c.cleanup(ctx, file))
	}
	return failure
}

func (c *Configurations) Discard(ctx context.Context, ws, run string) error {
	if err := c.begin(ws); err != nil {
		return err
	}
	defer c.operation.Unlock()
	p, err := c.waiting(ws, run)
	if err != nil {
		return err
	}
	c.set(ws, &Plan{State: "stopped", Text: "Discarded", Output: p.Output})
	return c.cleanup(ctx, pathpkg.Join(ws, planFile+run))
}
