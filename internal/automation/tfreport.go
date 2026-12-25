package automation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Change is what a plan does with one resource, and how that went.
type Change struct {
	Address    string      `json:"address"`
	Action     string      `json:"action"` // create, update, delete, replace, read, import, move, forget
	State      string      `json:"state"`  // planned, done, failed, unfinished, not made
	ID         string      `json:"id,omitempty"`
	Seconds    *float64    `json:"seconds,omitempty"`
	Attributes []Attribute `json:"attributes,omitempty"`
	Problems   []Problem   `json:"problems,omitempty"`
}

// Attribute is a value of a resource. What is nil is not there.
type Attribute struct {
	Name    string  `json:"name"`
	Before  *string `json:"before,omitempty"`
	After   *string `json:"after,omitempty"`
	Secret  bool    `json:"secret,omitempty"`  // then neither is told
	Unknown bool    `json:"unknown,omitempty"` // the new value is only known after the apply
}

// Problem is an error or a warning.
type Problem struct {
	Warning bool   `json:"warning,omitempty"`
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
	Where   string `json:"where,omitempty"`
	Code    string `json:"code,omitempty"`
}

// tfLine is a line of the output of terraform with -json.
type tfLine struct {
	Message    string `json:"@message"`
	Type       string `json:"type"`
	Diagnostic struct {
		Severity string `json:"severity"`
		Summary  string `json:"summary"`
		Detail   string `json:"detail"`
		Address  string `json:"address"`
		Range    *struct {
			File  string `json:"filename"`
			Start struct {
				Line int `json:"line"`
			} `json:"start"`
		} `json:"range"`
		Snippet *struct {
			Context string `json:"context"`
			Code    string `json:"code"`
		} `json:"snippet"`
	} `json:"diagnostic"`
	Change tfHook `json:"change"`
	Hook   tfHook `json:"hook"`
}

type tfHook struct {
	Resource struct {
		Addr string `json:"addr"`
	} `json:"resource"`
	Action string   `json:"action"`
	ID     string   `json:"id_value"`
	Took   *float64 `json:"elapsed_seconds"`
}

// planned is a plan as "terraform show -json" writes it.
type planned struct {
	Changes []struct {
		Address string `json:"address"`
		Mode    string `json:"mode"`
		Change  struct {
			Actions         []string        `json:"actions"`
			Before          any             `json:"before"`
			After           any             `json:"after"`
			Unknown         any             `json:"after_unknown"`
			SecretBefore    any             `json:"before_sensitive"`
			SecretAfter     any             `json:"after_sensitive"`
			Importing       json.RawMessage `json:"importing"`
			PreviousAddress string          `json:"previous_address"`
		} `json:"change"`
	} `json:"resource_changes"`
}

const maxAttributes = 400

// attributes lists what differs. Values that are secret somewhere in the plan
// are secret everywhere, also where the provider does not say so.
func (p *planned) changes() []Change {
	hidden := map[string]bool{}
	for i := range p.Changes {
		c := &p.Changes[i].Change
		secrets(c.Before, c.SecretBefore, hidden)
		secrets(c.After, c.SecretAfter, hidden)
	}
	out := []Change{}
	for i := range p.Changes {
		x, c := &p.Changes[i], &p.Changes[i].Change
		action := ""
		switch a := strings.Join(c.Actions, " "); a {
		case "delete create", "create delete":
			action = "replace"
		case "no-op", "":
			if len(c.Importing) == 0 || string(c.Importing) == "null" {
				continue
			}
			action = "import"
		default:
			action = a
		}
		ch := Change{Address: x.Address, Action: action, State: "planned"}
		walk("", c.Before, c.After, c.SecretBefore, c.SecretAfter, c.Unknown, hidden, &ch.Attributes)
		out = append(out, ch)
	}
	slices.SortStableFunc(out, func(a, b Change) int { return strings.Compare(a.Address, b.Address) })
	return out
}

func secrets(v, mark any, out map[string]bool) {
	if mark == true {
		switch v := v.(type) {
		case string:
			if len(v) > 3 { // a shorter one says nothing, and is everywhere
				out[v] = true
			}
		case map[string]any:
			for _, x := range v {
				secrets(x, true, out)
			}
		case []any:
			for _, x := range v {
				secrets(x, true, out)
			}
		}
		return
	}
	switch m := mark.(type) {
	case map[string]any:
		if v, ok := v.(map[string]any); ok {
			for k, x := range m {
				secrets(v[k], x, out)
			}
		}
	case []any:
		if v, ok := v.([]any); ok {
			for i, x := range m {
				if i < len(v) {
					secrets(v[i], x, out)
				}
			}
		}
	}
}

func child(v any, k string) any { m, _ := v.(map[string]any); return m[k] }
func at(v any, i int) any {
	if l, _ := v.([]any); i < len(l) {
		return l[i]
	}
	return nil
}

func walk(name string, a, b, secretA, secretB, unknown any, hidden map[string]bool, out *[]Attribute) {
	if len(*out) >= maxAttributes {
		return
	}
	if secretA == true || secretB == true {
		if x, y := pretty(a), pretty(b); x != y || unknown == true {
			*out = append(*out, Attribute{Name: name, Secret: true})
		}
		return
	}
	am, ok1 := a.(map[string]any)
	bm, ok2 := b.(map[string]any)
	um, ok3 := unknown.(map[string]any)
	if (ok1 || ok2 || ok3) && (ok1 || a == nil) && (ok2 || b == nil) && unknown != true {
		var keys []string
		for _, m := range []map[string]any{am, bm, um} {
			for k := range m {
				keys = append(keys, k)
			}
		}
		slices.Sort(keys)
		for _, k := range slices.Compact(keys) {
			walk(strings.TrimPrefix(name+"."+k, "."), am[k], bm[k], child(secretA, k), child(secretB, k), um[k], hidden, out)
		}
		return
	}
	al, ok1 := a.([]any)
	bl, ok2 := b.([]any)
	if (ok1 || ok2) && (ok1 || a == nil) && (ok2 || b == nil) && unknown != true {
		// Lists of plain values are shown in one piece.
		nested := func(v any) bool {
			_, m := v.(map[string]any)
			_, l := v.([]any)
			return m || l || v == true
		}
		sa, _ := secretA.([]any)
		sb, _ := secretB.([]any)
		ul, _ := unknown.([]any)
		if slices.ContainsFunc(al, nested) || slices.ContainsFunc(bl, nested) || slices.ContainsFunc(sa, nested) || slices.ContainsFunc(sb, nested) || slices.ContainsFunc(ul, nested) {
			for i := range max(len(al), len(bl), len(ul)) {
				walk(name+"["+strconv.Itoa(i)+"]", at(a, i), at(b, i), at(secretA, i), at(secretB, i), at(unknown, i), hidden, out)
			}
			return
		}
	}
	x := Attribute{Name: name, Before: value(a, hidden), After: value(b, hidden), Unknown: unknown == true}
	if !x.Unknown && (x.Before == nil && x.After == nil || x.Before != nil && x.After != nil && *x.Before == *x.After) {
		return
	}
	if x.Unknown {
		x.After = nil
	}
	if x.Before != nil && *x.Before == masked || x.After != nil && *x.After == masked {
		x.Before, x.After, x.Secret = nil, nil, true
	}
	*out = append(*out, x)
}

const masked = "\x00"

// tells reports whether a secret is in a value.
func tells(v any, hidden map[string]bool) bool {
	switch v := v.(type) {
	case string:
		for h := range hidden {
			if v == h || len(h) > 5 && strings.Contains(v, h) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, func(x any) bool { return tells(x, hidden) })
	case map[string]any:
		for _, x := range v {
			if tells(x, hidden) {
				return true
			}
		}
	}
	return false
}

// value writes one for people. A text stands there without quotes.
func value(v any, hidden map[string]bool) *string {
	if v == nil {
		return nil
	}
	s, ok := v.(string)
	if !ok {
		var b strings.Builder
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		e.Encode(v)
		s = strings.TrimSpace(b.String())
	}
	if tells(v, hidden) {
		s = masked
	}
	s = clip(s)
	return &s
}

// tfReport puts together what a plan says and what an apply prints.
type tfReport struct {
	Report
	structured bool // there were lines that tell something
	began      map[string]string
	done       map[string][]string
}

func (r *tfReport) change(address, action string) *Change {
	for i := range r.Changes {
		if r.Changes[i].Address == address {
			return &r.Changes[i]
		}
	}
	r.Changes = append(r.Changes, Change{Address: address, Action: action, State: "planned"})
	return &r.Changes[len(r.Changes)-1]
}

// read takes the output of terraform with -json, line by line.
func (r *tfReport) read(log string) {
	for line := range strings.Lines(strings.NewReplacer("\x02", "", "\x03", "").Replace(log)) {
		var v tfLine
		if !strings.HasPrefix(line, "{") || json.Unmarshal([]byte(line), &v) != nil || v.Message == "" {
			continue
		}
		r.structured = true
		addr := v.Hook.Resource.Addr
		switch v.Type {
		case "planned_change":
			action := map[string]string{"remove": "forget"}[v.Change.Action]
			r.change(v.Change.Resource.Addr, or(action, v.Change.Action))
		case "apply_start", "apply_complete", "apply_errored":
			if v.Hook.Action == "read" || addr == "" { // a data source, which changes nothing
				continue
			}
			r.Applied = true
			if r.began == nil {
				r.began, r.done = map[string]string{}, map[string][]string{}
			}
			c := r.change(addr, v.Hook.Action)
			if v.Hook.ID != "" && v.Hook.Action != "delete" {
				c.ID = v.Hook.ID
			} else if c.ID == "" {
				c.ID = v.Hook.ID
			}
			if v.Hook.Took != nil {
				n := *v.Hook.Took
				if c.Seconds != nil {
					n += *c.Seconds
				}
				c.Seconds = &n
			}
			switch v.Type {
			case "apply_start":
				r.began[addr] = v.Hook.Action
			case "apply_complete":
				r.done[addr] = append(r.done[addr], v.Hook.Action)
			case "apply_errored":
				c.State = "failed"
			}
		case "diagnostic":
			d := v.Diagnostic
			p := Problem{Warning: d.Severity == "warning", Summary: d.Summary, Detail: clip(strings.TrimSpace(d.Detail))}
			if d.Range != nil {
				p.Where = fmt.Sprintf("%s, line %d", d.Range.File, d.Range.Start.Line)
			}
			if d.Snippet != nil {
				if p.Code = d.Snippet.Code; d.Snippet.Context != "" && p.Where != "" {
					p.Where += ", in " + d.Snippet.Context
				}
			}
			if i := slices.IndexFunc(r.Changes, func(c Change) bool { return c.Address == d.Address }); i >= 0 {
				r.Changes[i].Problems = append(r.Changes[i].Problems, p)
				if !p.Warning && r.Applied {
					r.Changes[i].State = "failed"
				}
			} else {
				if d.Address != "" {
					p.Where = strings.TrimPrefix(p.Where+", with "+d.Address, ", ")
				}
				r.Problems = append(r.Problems, p)
			}
		}
	}
}

// finish says how each change ended, after an apply.
func (r *tfReport) finish(applied bool) *Report {
	r.Applied = r.Applied || applied
	if r.Applied && r.structured {
		for i := range r.Changes {
			c := &r.Changes[i]
			need := 1
			if c.Action == "replace" {
				need = 2
			}
			switch n := len(r.done[c.Address]); {
			case c.State == "failed" || c.Action == "read":
			case n >= need:
				c.State = "done"
			case n > 0 || r.began[c.Address] != "":
				c.State = "unfinished"
			case c.Action == "move" || c.Action == "forget":
				c.State = "planned" // nothing is printed about those
			default:
				c.State = "not made"
			}
		}
	} else if r.Applied && len(r.Changes) > 0 {
		r.Notes = append(r.Notes, "The output does not tell how each change went. Look at the log.")
	}
	order := []string{"failed", "unfinished", "not made", "done", "planned"}
	slices.SortStableFunc(r.Changes, func(a, b Change) int { return slices.Index(order, a.State) - slices.Index(order, b.State) })
	x := r.Report
	return &x
}

// Runs lists the latest runs of a workspace.
func (t *TFE) Runs(ctx context.Context, workspace string) ([]Past, error) {
	var v struct {
		Data     []resource[tfRun] `json:"data"`
		Included []resource[struct {
			Name string `json:"username"`
		}] `json:"included"`
	}
	q := url.Values{"page[size]": {"30"}, "include": {"created_by"}}
	if err := t.do(ctx, http.MethodGet, "workspaces/"+path(workspace)+"/runs", q, nil, &v); err != nil {
		return nil, err
	}
	out := []Past{}
	for _, r := range v.Data {
		s := r.Attributes.state()
		p := Past{ID: r.ID, State: s.State, Text: s.Text, At: r.Attributes.Created}
		by := r.related("created-by")
		for _, u := range v.Included {
			if u.Type == "users" && u.ID == by && by != "" {
				p.By = u.Attributes.Name
			}
		}
		if r.Attributes.Destroy {
			p.Kind = "destroy"
		}
		out = append(out, p)
	}
	return out, nil
}

// Detail tells what a run has planned and done.
func (t *TFE) Detail(ctx context.Context, workspace, run string) (*Detail, error) {
	r, err := t.run(ctx, run)
	if err != nil {
		return nil, err
	}
	plan := t.step(ctx, &r, "plan")
	l := t.log(plan.Log)
	text, err := l.all(ctx)
	if err != nil {
		return nil, err
	}
	rep := tfReport{}
	d := &Detail{Output: readable(text)}
	var p planned
	switch err := t.planned(ctx, r.related("plan"), &p); {
	case err == nil:
		rep.Changes = p.changes()
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case plan.Status == "finished":
		rep.Notes = append(rep.Notes, "The values are missing here: "+err.Error()+".")
	}
	rep.read(text)
	status := r.Attributes.Status
	applied := status == "applied" || status == "applying"
	if id := r.related("apply"); id != "" && (applied || status == "errored" || status == "canceled" || status == "force_canceled") {
		l := t.log(t.step(ctx, &r, "apply").Log)
		text, err := l.all(ctx)
		if err != nil {
			return nil, err
		}
		if text != "" {
			applied = true
			rep.read(text)
			d.Output += readable(text)
		}
	}
	if d.Report = rep.finish(applied); !rep.structured && len(d.Report.Changes) == 0 {
		d.Report = nil
	}
	return d, nil
}

// planned fetches the plan with its values. The server points to a signed
// address, which may be on another host and must not get the token.
func (t *TFE) planned(ctx context.Context, plan string, out *planned) error {
	if plan == "" {
		return errors.New("there is no plan")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	here := *t.c.HTTP
	here.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	u := t.c.Base.JoinPath("api/v2/plans", path(plan), "json-output")
	for hop := range 4 {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return err
		}
		if hop == 0 {
			for k, v := range t.c.Header {
				r.Header[k] = v
			}
		}
		resp, err := here.Do(r)
		if err != nil {
			return plain(t.c.Name, err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
		resp.Body.Close()
		switch {
		case err != nil:
			return plain(t.c.Name, err)
		case resp.StatusCode >= 300 && resp.StatusCode < 400:
			next, err := u.Parse(resp.Header.Get("Location"))
			if err != nil || !Encrypted(next) {
				return errors.New("the server points to an address that is not encrypted")
			}
			u = next
			continue
		case resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusUnauthorized:
			return errors.New("the server does not show them to your token")
		case resp.StatusCode != http.StatusOK || len(b) == 0:
			return fmt.Errorf("the server answers %d", resp.StatusCode)
		}
		if json.Unmarshal(b, out) != nil {
			return errors.New("the plan cannot be read")
		}
		return nil
	}
	return errors.New("the server redirects in circles")
}
