package automation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

type route func(w http.ResponseWriter, r *http.Request, body map[string]any)

func text(s string) route {
	return func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { io.WriteString(w, s) }
}

// fake is a server that answers by method and path. It notes the calls.
type fake struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string
}

func serve(t *testing.T, auth string, routes map[string]route) *fake {
	t.Helper()
	f := &fake{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI()+" "+string(b))
		f.mu.Unlock()
		key := r.Method + " " + r.URL.Path
		h := routes[key]
		if h == nil {
			http.Error(w, `{"detail": "Not found."}`, 404)
			return
		}
		if auth != "" && r.Header.Get("Authorization") != auth && !strings.HasPrefix(r.URL.Path, "/open/") && r.URL.Path != "/api/" {
			http.Error(w, `{"detail": "Invalid token"}`, 401)
			return
		}
		var body map[string]any
		json.Unmarshal(b, &body)
		h(w, r, body)
	}))
	t.Cleanup(f.Close)
	return f
}

func (f *fake) called(prefix string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			n++
		}
	}
	return n
}

func client(t *testing.T, f *fake) *Client {
	t.Helper()
	c, err := NewClient("Server", f.URL, f.Client())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type log struct {
	mu          sync.Mutex
	text, notes string
}

func (l *log) watch() Watch {
	return Watch{
		Text: func(s string) { l.mu.Lock(); l.text += s; l.mu.Unlock() },
		Note: func(s string) { l.mu.Lock(); l.notes += s + "\n"; l.mu.Unlock() },
	}
}

func all(*Host) bool { return true }

func TestFilter(t *testing.T) {
	h := &Host{Attrs: map[string][]string{"role": {"access-switch", "Access switch"}, "site": {"hq"}, "tag": {"core", "ospf"}}}
	for f, want := range map[string]bool{
		"": true, "role=access-switch": true, "Role = access Switch": true, "role=access": false, "role~access, site=HQ": true,
		"site!=hq": false, "site!=lab": true, "tag=ospf": true, "tag!=core": false, "rack=1": false, "rack!=1": true, "site=lab|hq": true, "site!=lab|hq": false, "tag!~cor": false,
	} {
		p, err := ParseFilter(f)
		if err != nil || p.Match(h) != want {
			t.Errorf("%q: %v, want %v (%v)", f, !want, want, err)
		}
	}
	for _, f := range []string{"role", "=x", "role=", "role!x"} {
		if _, err := ParseFilter(f); err == nil {
			t.Errorf("%q is accepted", f)
		}
	}
}

func TestClient(t *testing.T) {
	other := serve(t, "", map[string]route{"GET /x": text("{}")})
	f := serve(t, "", nil)
	f.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/away":
			http.Redirect(w, r, other.URL+"/x", 302)
		case "/page":
			io.WriteString(w, "<html>")
		case "/fields":
			http.Error(w, `{"limit": ["Too long."]}`, 400)
		case "/vault":
			http.Error(w, `{"errors": ["permission denied"]}`, 403)
		case "/tfe":
			http.Error(w, `{"errors": [{"status": "422", "title": "invalid attribute", "detail": "No configuration"}]}`, 422)
		}
	})
	c := client(t, f)
	c.Header.Set("X-Vault-Token", "s3cret")
	for p, want := range map[string]string{
		"/away": "points to another address", "/page": "web page", "/fields": "limit: Too long.", "/vault": "permission denied", "/tfe": "No configuration", other.URL + "/x": "another server",
	} {
		var v any
		err := c.Do(t.Context(), "GET", p, nil, nil, &v)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", p, err)
		}
	}
	if other.called("GET") != 0 {
		t.Error("the token went to another server")
	}
	for _, a := range []string{"", "ftp://x", "https://user:pass@x", "https://"} {
		if _, err := NewClient("x", a, http.DefaultClient); err == nil {
			t.Errorf("%q is accepted", a)
		}
	}
}

func awxRoutes(ask bool) map[string]route {
	polls := 0
	tpl := fmt.Sprintf(`{"id": 7, "name": "Set NTP servers", "playbook": "core.yml", "job_type": "run", "limit": "", "inventory": 3, "survey_enabled": true,
		"ask_limit_on_launch": %v, "ask_job_type_on_launch": %v, "ask_diff_mode_on_launch": true,
		"summary_fields": {"inventory": {"name": "Campus"}, "last_job": {"status": "failed", "finished": "2026-12-02T10:00:00Z"}, "user_capabilities": {"start": true}}}`, ask, ask)
	return map[string]route{
		"GET /api/":                           text(`{"current_version": "/api/v2/", "available_versions": {"v2": "/api/v2/"}}`),
		"GET /api/v2/ping/":                   text(`{"version": "24.6.1"}`),
		"GET /api/v2/me/":                     text(`{"results": [{"username": "ops"}]}`),
		"GET /api/v2/job_templates/7/":        text(tpl),
		"GET /api/v2/job_templates/7/launch/": text(`{"passwords_needed_to_start": ["ssh_password"], "variables_needed_to_start": ["servers"]}`),
		"GET /api/v2/job_templates/7/survey_spec/": text(`{"spec": [{"question_name": "Servers", "variable": "servers", "type": "text", "required": true, "default": "10.0.0.6"},
			{"question_name": "Mode", "variable": "mode", "type": "multiplechoice", "choices": ["a", "b"]}, {"question_name": "Count", "variable": "n", "type": "integer", "default": 3}]}`),
		"GET /api/v2/inventories/3/groups/": text("{\"results\":[]}"),
		"GET /api/v2/inventories/3/hosts/": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			if r.URL.Query().Get("page") == "2" {
				io.WriteString(w, `{"next": null, "results": [{"id": 2, "name": "dist-sw-2f", "enabled": true, "variables": "{\"ansible_host\": \"172.16.0.9\"}"}, {"id": 3, "name": "off", "enabled": false}]}`)
				return
			}
			io.WriteString(w, `{"next": "/api/v2/inventories/3/hosts/?page=2", "results": [{"id": 1, "name": "core-sw-01", "enabled": true, "variables": "---\nansible_host: 172.16.0.5\nansible_user: ops"}]}`)
		},
		"GET /api/v2/job_templates/": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			io.WriteString(w, `{"next": null, "results": [`+tpl+`, {"id": 8, "name": "Not mine", "summary_fields": {"user_capabilities": {"start": false}}}]}`)
		},
		"POST /api/v2/job_templates/7/launch/": func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]any{"job": 4821, "id": 4821, "type": "job", "job_type": b["job_type"], "limit": b["limit"], "ignored_fields": map[string]any{}})
		},
		"GET /api/v2/jobs/4821/": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			polls++
			io.WriteString(w, []string{`{"status": "pending"}`, `{"status": "running"}`, `{"status": "successful", "event_processing_finished": false}`, `{"status": "successful", "event_processing_finished": true}`}[min(polls-1, 3)])
		},
		"GET /api/v2/jobs/4821/stdout/": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			lines := []string{"", "\x1b[0;32mok: [core-sw-01]\x1b[0m", "", "PLAY RECAP ****", "core-sw-01 : ok=6 changed=0 unreachable=0 failed=0 skipped=1", "dist-sw-2f : ok=5 changed=1 unreachable=0 failed=0"}
			n := []int{0, 0, 2, 4, 6}[min(polls, 4)]
			var from int
			fmt.Sscan(r.URL.Query().Get("start_line"), &from)
			json.NewEncoder(w).Encode(map[string]any{"range": map[string]int{"start": from, "end": n, "absolute_end": n}, "content": strings.Join(lines[min(from, n):n], "\n")})
		},
		"GET /api/v2/job_templates/7/jobs/": text(`{"next": null, "results": [
			{"id": 4821, "status": "failed", "job_type": "run", "launch_type": "manual", "created": "2026-12-02T10:00:00Z", "started": "2026-12-02T10:00:05Z", "elapsed": 41.5, "summary_fields": {"created_by": {"username": "ops"}}},
			{"id": 4700, "status": "successful", "job_type": "check", "launch_type": "scheduled", "created": "2026-12-01T10:00:00Z", "started": null, "elapsed": 0, "summary_fields": {"schedule": {"name": "Nightly"}, "host_status_counts": {"ok": 3, "changed": 2}}}]}`),
		"GET /api/v2/jobs/4822/job_events/": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			b, _ := os.ReadFile("testdata/events.json")
			var v struct{ Results []map[string]any }
			json.Unmarshal(b, &v)
			next, half := any("/api/v2/jobs/4822/job_events/?page=2"), v.Results[:20]
			if r.URL.Query().Get("page") == "2" {
				next, half = nil, v.Results[20:]
			}
			json.NewEncoder(w).Encode(map[string]any{"next": next, "results": half})
		},
		"GET /api/v2/jobs/4822/stdout/":  text(`{"content": "\u001b[0;32mok: [core-01]\u001b[0m\n"}`),
		"POST /api/v2/jobs/4821/cancel/": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { w.WriteHeader(202) },
	}
}

func TestAWX(t *testing.T) {
	f := serve(t, "Bearer tok", awxRoutes(true))
	a := NewAWX(client(t, f), "", "tok")
	a.every = time.Millisecond
	if s, err := a.Check(t.Context()); err != nil || s != "Controller 24.6.1, signed in as ops" {
		t.Error(s, err)
	}
	list, err := a.Templates(t.Context())
	if err != nil || len(list) != 1 || list[0].State != "failed" || !list[0].Limit || !strings.HasSuffix(list[0].URL, "/#/templates/job_template/7/details") {
		t.Fatalf("%v %+v", err, list)
	}
	d, err := a.Template(t.Context(), "7")
	if err != nil || len(d.Questions) != 4 || !slices.Equal(d.Hosts, []Known{{"core-sw-01", "172.16.0.5"}, {"dist-sw-2f", "172.16.0.9"}}) {
		t.Fatalf("%v %+v", err, d)
	}
	var l log
	in := Launch{Template: "7", Hosts: []string{"core-sw-01", "dist-sw-2f"}, DryRun: true, Diff: true, Answers: map[string]string{"servers": "10.0.0.6", "ssh_password": "pw", "n": "4"}}
	r, err := a.Launch(t.Context(), in, l.watch())
	if err != nil || r != (Result{"changed", "Changed 1"}) {
		t.Fatal(r, err)
	}
	if !strings.HasPrefix(l.text, "\nok: [core-sw-01]\n\nPLAY RECAP") || !strings.Contains(l.notes, "Job 4821") {
		t.Errorf("%q", l.text)
	}
	if f.called(`POST /api/v2/job_templates/7/launch/ {"credential_passwords":{"ssh_password":"pw"},"diff_mode":true,"extra_vars":{"n":4,"servers":"10.0.0.6"},"job_type":"check","limit":"core-sw-01,dist-sw-2f"}`) != 1 {
		t.Errorf("%q", f.calls)
	}
	for _, bad := range []Launch{{Template: "7"}, {Template: "7", Hosts: []string{"all*"}}, {Template: "7", Hosts: []string{"!x"}}, {Template: "7", Hosts: []string{"a,b"}}, {Template: "7", Hosts: []string{"core-sw-01"}}} {
		if _, err := a.Launch(t.Context(), bad, l.watch()); err == nil {
			t.Errorf("%+v was started", bad)
		}
	}
	if n := f.called("POST /api/v2/job_templates"); n != 1 {
		t.Errorf("%d starts", n)
	}
	if _, err := NewAWX(client(t, f), "", "wrong").Templates(t.Context()); err == nil || !strings.Contains(err.Error(), "does not accept the token") {
		t.Error(err)
	}
}

// The events are what the runner of a controller writes about a real playbook.
func TestAWXDetail(t *testing.T) {
	f := serve(t, "Bearer tok", awxRoutes(true))
	a := NewAWX(client(t, f), "", "tok")
	list, err := a.Runs(t.Context(), "7")
	if err != nil || len(list) != 2 || list[0].By != "ops" || list[0].State != "failed" || list[0].Seconds != 41.5 || list[1].By != "Nightly" || list[1].Kind != "dry run" || list[1].Text != "Changed 2" || list[1].At.Day() != 1 {
		t.Fatalf("%v %+v", err, list)
	}
	d, err := a.Detail(t.Context(), "7", "4822")
	if err != nil || d.Output != "ok: [core-01]\n" || d.Report == nil {
		t.Fatalf("%v %+v", err, d)
	}
	want := `gone: unreachable, 0 changed
  unreachable Read the state
core-01: failed, 1 changed
  ok Read the state
  ok Write the config
  ok Store the key
  changed Many things
    changed a
    changed b
    changed c
  ok Only somewhere
  ignored A failure that is ignored
  ok ansible.builtin.debug
  skipped ansible.builtin.fail
  ok Gathering Facts
  failed ansible.builtin.fail
core-02: failed, 0 changed
  ok Read the state
  ok Write the config
  ok Store the key
  failed Many things
    changed a
    failed b
    changed c
`
	if got := shape(d.Report); !strings.HasPrefix(got, want) {
		t.Errorf("got\n%s", got)
	}
	s := d.Report.Hosts[1].Steps
	if x := s[0]; x.Module != "ansible.builtin.command" || x.Seconds == nil || x.Output != "out one\nout two" || len(x.Sent) != 1 {
		t.Errorf("%+v", x)
	}
	if !s[2].Hidden || s[2].Rest != "" {
		t.Errorf("%+v", s[2])
	}
}

// A controller ignores a limit and a dry run that its template does not offer,
// so nothing may be started then.
func TestAWXIgnores(t *testing.T) {
	in := Launch{Template: "7", Hosts: []string{"core-sw-01"}, Answers: map[string]string{"servers": "x", "ssh_password": "pw"}}
	f := serve(t, "", awxRoutes(false))
	a := NewAWX(client(t, f), "", "tok")
	if _, err := a.Launch(t.Context(), in, new(log).watch()); err == nil || !strings.Contains(err.Error(), "always runs on all hosts of Campus") {
		t.Error(err)
	}
	in.Hosts, in.All, in.DryRun = nil, true, true
	if _, err := a.Launch(t.Context(), in, new(log).watch()); err == nil || !strings.Contains(err.Error(), "dry run") {
		t.Error(err)
	}
	if f.called("POST") != 0 {
		t.Fatalf("%q", f.calls)
	}
	// It says that it takes the choice, but does not.
	routes := awxRoutes(true)
	routes["POST /api/v2/job_templates/7/launch/"] = text(`{"job": 4821, "type": "job", "job_type": "run", "limit": "core-sw-01", "ignored_fields": {"job_type": "check"}}`)
	f = serve(t, "", routes)
	in.Hosts, in.All = []string{"core-sw-01"}, false
	if _, err := NewAWX(client(t, f), "", "tok").Launch(t.Context(), in, new(log).watch()); err == nil || f.called("POST /api/v2/jobs/4821/cancel/") != 1 {
		t.Errorf("%v %q", err, f.calls)
	}
}

func TestAWXCancel(t *testing.T) {
	routes := awxRoutes(true)
	routes["GET /api/v2/jobs/4821/"] = text(`{"status": "running"}`)
	f := serve(t, "", routes)
	a := NewAWX(client(t, f), "", "tok")
	a.every = time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := new(log).watch()
	// Cancellation must happen after the controller has assigned a job.
	w.ID = func(string) { cancel() }
	r, err := a.Launch(ctx, Launch{Template: "7", Hosts: []string{"core-sw-01"}, Answers: map[string]string{"servers": "x", "ssh_password": "pw"}}, w)
	if !errors.Is(err, context.Canceled) || r.State != "failed" || !strings.Contains(r.Text, "unconfirmed") || f.called("POST /api/v2/jobs/4821/cancel/") != 1 {
		t.Errorf("%v %v %q", r, err, f.calls)
	}
}

func TestTFE(t *testing.T) {
	status, polls := "planned", 0
	run := func(s string) string {
		return fmt.Sprintf(`{"id": "run-1", "type": "runs", "attributes": {"status": %q, "has-changes": true, "created-at": "2026-12-20T08:00:00Z", "actions": {"is-confirmable": %v, "is-discardable": %v}, "permissions": {"can-apply": true, "can-discard": true}},
			"relationships": {"plan": {"data": {"id": "plan-1", "type": "plans"}}, "apply": {"data": {"id": "apply-1", "type": "applies"}}}}`, s, s == "planned", s == "planned")
	}
	var f *fake
	// The values are on another server, which must not see the token.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the token went to another server")
		}
		io.WriteString(w, `{"resource_changes": [{"address": "aws_instance.web", "change": {"actions": ["create"], "before": null, "after": {"type": "t3.small", "key": "hush-hush"}, "after_unknown": {"id": true}, "after_sensitive": {"key": true}}}]}`)
	}))
	defer other.Close()
	values := other.URL
	plan := "\x02Terraform will perform the following actions:\n" + strings.Repeat("  # x\n", 20000) + "Plan: 1 to add, 0 to change, 2 to destroy.\n\x03"
	piece := func(s string) route {
		return func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			var limit, offset int
			fmt.Sscan(r.URL.Query().Get("limit"), &limit)
			fmt.Sscan(r.URL.Query().Get("offset"), &offset)
			offset = min(offset, len(s))
			if r.URL.Query().Get("sig") != "1" || r.Header.Get("Authorization") != "" {
				t.Error("the log was asked for in the wrong way")
			}
			io.WriteString(w, s[offset:min(offset+limit, len(s))])
		}
	}
	f = serve(t, "Bearer tok", map[string]route{
		"GET /api/v2/organizations": text(`{"data": [{"id": "example-net", "type": "organizations"}]}`),
		"GET /api/v2/organizations/example-net/workspaces": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			if r.URL.Query().Get("page[number]") == "2" {
				io.WriteString(w, `{"data": [{"id": "ws-3", "type": "workspaces", "attributes": {"name": "lab"}, "relationships": {"current-run": {"data": null}}}], "meta": {"pagination": {"next-page": null, "total-count": 3}}}`)
				return
			}
			io.WriteString(w, `{"data": [{"id": "ws-1", "type": "workspaces", "attributes": {"name": "network-prod"}, "relationships": {"current-run": {"data": {"id": "run-1", "type": "runs"}}}},
				{"id": "ws-2", "type": "workspaces", "attributes": {"name": "dns", "assessments-enabled": true}, "relationships": {"current-run": {"data": {"id": "run-0", "type": "runs"}}}}],
				"included": [`+run(status)+`, {"id": "run-0", "type": "runs", "attributes": {"status": "applied"}}], "meta": {"pagination": {"next-page": 2, "total-count": 3}}}`)
		},
		"GET /api/v2/workspaces/ws-2/current-assessment-result":     text(`{"data": {"attributes": {"drifted": true, "succeeded": true}}}`),
		"GET /api/v2/workspaces/ws-1":                               text(`{"data": {"id": "ws-1", "attributes": {"name": "network-prod"}, "relationships": {"current-run": {"data": {"id": "run-1", "type": "runs"}}}}}`),
		"GET /api/v2/workspaces/ws-1/current-state-version-outputs": text(`{"data": [{"attributes": {"name": "bastion_ip", "value": "10.30.0.4"}}, {"attributes": {"name": "web_ips", "value": ["10.30.1.1", "10.30.1.2"]}}, {"attributes": {"name": "db_password", "sensitive": true, "value": "10.1.1.1"}}, {"attributes": {"name": "note", "value": "hello world"}}]}`),
		"GET /api/v2/workspaces/ws-2/current-state-version-outputs": text(`{"data": []}`),
		"GET /api/v2/workspaces/ws-3/current-state-version-outputs": text(`{"data": []}`),
		"GET /api/v2/plans/plan-1": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			fmt.Fprintf(w, `{"data": {"attributes": {"status": "finished", "resource-additions": 1, "resource-changes": 0, "resource-destructions": 2, "log-read-url": "%s/open/plan?sig=1"}}}`, f.URL)
		},
		"GET /api/v2/applies/apply-1": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			fmt.Fprintf(w, `{"data": {"attributes": {"status": "finished", "log-read-url": "%s/open/apply?sig=1"}}}`, f.URL)
		},
		"GET /api/v2/workspaces/ws-1/runs": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			io.WriteString(w, `{"data": [`+strings.Replace(run("applied"), `"relationships": {`, `"relationships": {"created-by": {"data": {"id": "user-1", "type": "users"}}, `, 1)+`], "included": [{"id": "user-1", "type": "users", "attributes": {"username": "ops"}}]}`)
		},
		"GET /api/v2/plans/plan-1/json-output": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			http.Redirect(w, r, values, http.StatusTemporaryRedirect)
		},
		"GET /open/plan": piece(plan),
		"GET /open/apply": piece("\x02" + `{"@level":"info","@message":"Terraform 1.9.0","type":"version"}` + "\n" + `{"@level":"info","@message":"x: Plan to create","type":"planned_change","change":{"resource":{"addr":"aws_instance.web"},"action":"create"}}` + "\n" +
			`{"@level":"error","@message":"Error: No access","type":"diagnostic","diagnostic":{"severity":"error","summary":"No access","detail":"one\ntwo"}}` + "\n\x03"),
		"GET /api/v2/runs/run-1": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			if polls++; status == "confirmed" && polls > 2 {
				status = "applied"
			}
			io.WriteString(w, `{"data": `+run(status)+`}`)
		},
		"POST /api/v2/runs": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			w.WriteHeader(201)
			io.WriteString(w, `{"data": `+run("pending")+`}`)
		},
		"POST /api/v2/runs/run-1/actions/apply": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			status, polls = "confirmed", 0
			w.WriteHeader(202)
		},
		"POST /api/v2/runs/run-1/actions/discard": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) {
			http.Error(w, `{"errors": [{"title": "transition not allowed"}]}`, 409)
		},
	})
	x := NewTFE(client(t, f), "", "tok")
	x.every = time.Millisecond
	if s, err := x.Check(t.Context()); err != nil || s != "example-net, 3 workspaces" {
		t.Error(s, err)
	}
	list, err := x.Workspaces(t.Context())
	if err != nil || len(list) != 3 || list[0].Text != "Plan waiting" || list[1].Text != "Drifted" || list[2].Text != "No runs yet" {
		t.Fatalf("%v %+v", err, list)
	}
	p, err := x.Plan(t.Context(), "ws-1")
	if err != nil || p.Add != 1 || p.Destroy != 2 || !p.Apply || !p.Discard || len(p.Output) != len(plan)-2 {
		t.Fatalf("%v %d", err, len(p.Output))
	}
	if h := p.Outputs[1].Hosts; len(h) != 2 || h[1] != (Known{"web-2", "10.30.1.2"}) || len(p.Outputs[2].Hosts)+len(p.Outputs[3].Hosts) != 0 {
		t.Errorf("%+v", p.Outputs)
	}
	if o := p.Outputs; o[0].Value != "10.30.0.4" || o[1].Value != "10.30.1.1, 10.30.1.2" || !o[2].Secret || o[2].Value != "" {
		t.Errorf("%+v", o)
	}
	hosts, err := x.Hosts(t.Context(), func(h *Host) bool { return h.Attrs["output"][0] != "note" })
	if err != nil || len(hosts) != 3 || hosts[0].Name != "bastion" || hosts[0].Attrs["workspace"][0] != "network-prod" {
		t.Errorf("%v %+v", err, hosts)
	}
	var l log
	r, err := x.Start(t.Context(), "ws-1", l.watch())
	if err != nil || r.State != "waiting" || len(l.text) != len(plan)-2 || f.called(`POST /api/v2/runs {"data":{"attributes":{"auto-apply":false,`) != 1 {
		t.Error(r, err, len(l.text), f.calls[len(f.calls)-1])
	}
	l = log{}
	r, err = x.Apply(t.Context(), "ws-1", "run-1", l.watch())
	if err != nil || r != (Result{"ok", "Applied"}) || l.text != "Terraform 1.9.0\n  # aws_instance.web will be created\nError: No access\n  one\n  two\n" {
		t.Errorf("%v %v %q", r, err, l.text)
	}
	past, err := x.Runs(t.Context(), "ws-1")
	if err != nil || len(past) != 1 || past[0].By != "ops" || past[0].Text != "Applied" || past[0].At.IsZero() {
		t.Errorf("%v %+v", err, past)
	}
	detail, err := x.Detail(t.Context(), "ws-1", "run-1")
	if err != nil || detail.Report == nil || len(detail.Report.Changes) != 1 || len(detail.Report.Notes) != 0 {
		t.Fatalf("%v %+v", err, detail)
	}
	if c := detail.Report.Changes[0]; c.State != "not made" || len(c.Attributes) != 3 || !c.Attributes[0].Unknown || !c.Attributes[1].Secret || *c.Attributes[2].After != "t3.small" || !strings.HasSuffix(detail.Output, "Error: No access\n  one\n  two\n") {
		t.Errorf("%+v", c)
	}
	values = "http://192.0.2.1/plan" // not encrypted
	if detail, err = x.Detail(t.Context(), "ws-1", "run-1"); err != nil || len(detail.Report.Notes) != 1 || !strings.Contains(detail.Report.Notes[0], "not encrypted") {
		t.Errorf("%v %+v", err, detail)
	}
	if err := x.Discard(t.Context(), "ws-1", "run-1"); err == nil || !strings.Contains(err.Error(), "not waiting") {
		t.Error(err)
	}
}

func TestNetBox(t *testing.T) {
	f := serve(t, "Bearer nbt_k.t", map[string]route{
		"GET /netbox/api/status/": text(`{"netbox-version": "4.5.0"}`),
		"GET /netbox/api/dcim/devices/": func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
			if r.URL.Query().Get("offset") != "" {
				io.WriteString(w, `{"count": 2, "next": null, "results": [{"id": 2, "name": "old", "device_role": {"slug": "core-switch", "name": "Core switch"}, "status": {"value": "offline"}, "primary_ip": null, "tags": []}, {"id": 3, "name": null}]}`)
				return
			}
			// Behind a proxy the server names itself wrongly.
			fmt.Fprintf(w, `{"count": 2, "next": "http://%s/netbox/api/dcim/devices/?limit=1000&offset=1000", "results": [{"id": 1, "name": "core-sw-01", "device_type": {"model": "C9500", "slug": "c9500", "manufacturer": {"slug": "cisco", "name": "Cisco"}},
				"role": {"slug": "core-switch", "name": "Core switch"}, "platform": {"slug": "ios-xe", "name": "IOS XE"}, "site": {"slug": "hq", "name": "HQ"}, "status": {"value": "active", "label": "Active"},
				"primary_ip": {"address": "172.16.0.5/24"}, "oob_ip": {"address": "192.168.1.5/24"}, "tags": [{"slug": "l3", "name": "L3"}], "custom_fields": {"Owner": "net", "n": 3, "x": null}, "description": "Rack 4"}]}`, r.Host)
		},
		"GET /netbox/api/virtualization/virtual-machines/": func(w http.ResponseWriter, _ *http.Request, _ map[string]any) { http.Error(w, "{}", 403) },
	})
	c, err := NewClient("NetBox", f.URL+"/netbox/", f.Client())
	if err != nil {
		t.Fatal(err)
	}
	n := NewNetBox(c, "nbt_k.t")
	if s, err := n.Check(t.Context()); err != nil || s != "NetBox 4.5.0" {
		t.Error(s, err)
	}
	filter, _ := ParseFilter("role=core-switch, status=active, manufacturer=cisco, tag=l3, cf_owner=net")
	list, err := n.Hosts(t.Context(), filter.Match)
	if err != nil || len(list) != 1 || list[0].Addr[""] != "172.16.0.5" || list[0].Addr["console"] != "192.168.1.5" || list[0].ID != "device-1" || list[0].Notes != "Rack 4" {
		t.Errorf("%v %+v", err, list)
	}
	if list, _ = n.Hosts(t.Context(), all); len(list) != 2 {
		t.Errorf("%+v", list)
	}
}

func TestProxmox(t *testing.T) {
	f := serve(t, "PVEAPIToken=root@pam!reader=uuid", map[string]route{
		"GET /api2/json/version":                                            text(`{"data": {"version": "8.3.0"}}`),
		"GET /api2/json/cluster/resources":                                  text(`{"data": [{"vmid": 101, "name": "web", "node": "pve-01", "type": "qemu", "status": "running", "tags": "prod;web"}, {"vmid": 102, "name": "dns", "node": "pve-01", "type": "lxc", "status": "running"}, {"vmid": 103, "name": "noagent", "node": "pve-01", "type": "qemu", "status": "running"}, {"vmid": 104, "name": "off", "node": "pve-01", "type": "qemu", "status": "stopped"}, {"vmid": 900, "name": "tpl", "type": "qemu", "template": 1}]}`),
		"GET /api2/json/nodes/pve-01/qemu/101/agent/network-get-interfaces": text(`{"data": {"result": [{"name": "lo", "ip-addresses": [{"ip-address": "127.0.0.1"}]}, {"name": "docker0", "ip-addresses": [{"ip-address": "172.17.0.1"}]}, {"name": "eth0", "ip-addresses": [{"ip-address": "fe80::1"}, {"ip-address": "2001:db8::5"}, {"ip-address": "10.0.0.7"}]}]}}`),
		"GET /api2/json/nodes/pve-01/lxc/102/interfaces":                    text(`{"data": [{"name": "eth0", "inet": "10.0.0.8/24", "inet6": "fe80::2/64"}]}`),
	})
	p := NewProxmox(client(t, f), "root@pam!reader", "uuid")
	if s, err := p.Check(t.Context()); err != nil || s != "Proxmox VE 8.3.0" {
		t.Error(s, err)
	}
	list, err := p.Hosts(t.Context(), all)
	got := ""
	for _, h := range list {
		got += h.Name + "=" + h.Addr[""] + " "
	}
	if err != nil || got != "web=10.0.0.7 dns=10.0.0.8 noagent=noagent off=off " {
		t.Error(got, err)
	}
	// The whole token in one piece.
	if _, err := NewProxmox(client(t, f), "", "root@pam!reader=uuid").Check(t.Context()); err != nil {
		t.Error(err)
	}
}

func TestAWS(t *testing.T) {
	// From the documentation of the signature: a request of the service
	// "service" in us-east-1, "post-x-www-form-urlencoded".
	r, _ := http.NewRequest("POST", "https://example.amazonaws.com/", nil)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	sign(r, []byte("Param1=value1"), "AKIDEXAMPLE", "wJalrXUtnFEMI/K7MDENG+bPxRfiCYEXAMPLEKEY", "us-east-1", "service", time.Date(2015, 8, 30, 12, 36, 0, 0, time.UTC))
	if a := r.Header.Get("Authorization"); !strings.HasSuffix(a, "SignedHeaders=content-type;host;x-amz-date, Signature=ff11897932ad3f4e8b18135d722051e5ac45fc38421b1da7b9d196a0fe09473a") {
		t.Error(a)
	}
	item := `<reservationSet><item><instancesSet><item><instanceId>i-0abc</instanceId><instanceType>t3.small</instanceType><privateIpAddress>10.30.1.1</privateIpAddress><ipAddress>198.51.100.4</ipAddress><instanceState><code>16</code><name>running</name></instanceState><placement><availabilityZone>eu-central-1a</availabilityZone></placement><tagSet><item><key>Name</key><value>web-1</value></item><item><key>Env</key><value>prod</value></item></tagSet></item></instancesSet></item></reservationSet>`
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKID/") {
			http.Error(w, `<Response><Errors><Error><Code>AuthFailure</Code><Message>AWS was not able to validate the provided access credentials</Message></Error></Errors></Response>`, 401)
		} else if r.Form.Get("NextToken") == "" {
			io.WriteString(w, `<DescribeInstancesResponse>`+item+`<nextToken>more</nextToken></DescribeInstancesResponse>`)
		} else {
			io.WriteString(w, `<DescribeInstancesResponse><reservationSet><item><instancesSet><item><instanceId>i-0def</instanceId><instanceState><name>terminated</name></instanceState></item></instancesSet></item></reservationSet></DescribeInstancesResponse>`)
		}
	}))
	defer f.Close()
	a := &AWS{HTTP: f.Client(), KeyID: "AKID", Secret: "x", Regions: []string{"eu-central-1"}, Endpoint: f.URL}
	filter, _ := ParseFilter("tag:env=prod, state=running, system=linux")
	list, err := a.Hosts(t.Context(), filter.Match)
	if err != nil || len(list) != 1 || list[0].Name != "web-1" || list[0].Addr["private"] != "10.30.1.1" || list[0].Addr[""] != "198.51.100.4" || !slices.Equal(list[0].Tags, []string{"Env=prod"}) {
		t.Errorf("%v %+v", err, list)
	}
	a.KeyID = "other"
	if _, err := a.Hosts(t.Context(), all); err == nil || !strings.Contains(err.Error(), "not able to validate") {
		t.Error(err)
	}
	a.Regions = []string{"evil.example.net/"}
	if _, err := a.Hosts(t.Context(), all); err == nil {
		t.Error("anything is a region")
	}
}

func TestSecretStore(t *testing.T) {
	_, ca, _ := ed25519.GenerateKey(nil)
	signer, _ := ssh.NewSignerFromKey(ca)
	logins := 0
	token := func(h route) route {
		return func(w http.ResponseWriter, r *http.Request, b map[string]any) {
			if r.Header.Get("X-Vault-Token") != fmt.Sprintf("tok%d", logins) || r.Header.Get("X-Vault-Namespace") != "net" {
				http.Error(w, `{"errors": ["permission denied"]}`, 403)
				return
			}
			h(w, r, b)
		}
	}
	f := serve(t, "", map[string]route{
		"POST /v1/auth/ldap/login/ops": func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
			if b["password"] != "pw" {
				http.Error(w, `{"errors": ["ldap operation failed"]}`, 400)
				return
			}
			logins++
			fmt.Fprintf(w, `{"auth": {"client_token": "tok%d", "lease_duration": 3600}}`, logins)
		},
		"GET /v1/auth/token/lookup-self":                     token(text(`{"data": {"display_name": "ldap-ops", "ttl": 3600}}`)),
		"GET /v1/sys/internal/ui/mounts/kv/network/tacacs":   token(text(`{"data": {"path": "kv/", "options": {"version": "2"}}}`)),
		"GET /v1/kv/data/network/tacacs":                     token(text(`{"data": {"data": {"username": "netops", "password": "s3cret\n"}, "metadata": {"version": 2}}}`)),
		"GET /v1/sys/internal/ui/mounts/team/one/lab/shared": token(text(`{"data": {"path": "team/one/", "options": null}}`)),
		"GET /v1/team/one/lab/shared":                        token(text(`{"data": {"enable": "e", "other": 12345678, "none": null}}`)),
		"POST /v1/ssh/sign/ops": token(func(w http.ResponseWriter, _ *http.Request, b map[string]any) {
			key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(b["public_key"].(string)))
			if err != nil {
				t.Error(err)
				return
			}
			c := &ssh.Certificate{Key: key, CertType: ssh.UserCert, ValidPrincipals: []string{b["valid_principals"].(string)}, ValidBefore: uint64(time.Now().Add(8 * time.Hour).Unix())}
			if x, ok := b["extensions"].(map[string]any); ok {
				c.Extensions = map[string]string{}
				for k := range x {
					c.Extensions[k] = ""
				}
			}
			c.SignCert(rand.Reader, signer)
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"signed_key": string(ssh.MarshalAuthorizedKey(c))}})
		}),
	})
	s := NewSecretStore(client(t, f), "net", "ldap", "ops", "pw")
	if x, err := s.Check(t.Context()); err != nil || x != "Signed in as ldap-ops" {
		t.Error(x, err)
	}
	m, err := s.Read(t.Context(), "kv/network/tacacs")
	if err != nil {
		t.Fatal(err)
	}
	if u, p, err := Pick(m, ""); u != "netops" || p != "s3cret" || err != nil {
		t.Error(u, p, err)
	}
	logins++ // the token was revoked
	if m, err = s.Read(t.Context(), "team/one/lab/shared"); err != nil || m["other"] != "12345678" || len(m) != 2 {
		t.Error(m, err)
	}
	if _, _, err := Pick(m, ""); err == nil || !strings.Contains(err.Error(), "only enable, other") {
		t.Error(err)
	}
	if _, p, _ := Pick(m, "enable"); p != "e" {
		t.Error(p)
	}
	if _, err := s.Read(t.Context(), "kv/network/nothing"); err == nil || !strings.Contains(err.Error(), "nothing at kv/network/nothing") {
		t.Error(err)
	}
	pub, _, _ := ed25519.GenerateKey(nil)
	key, _ := ssh.NewPublicKey(pub)
	c, err := s.Sign(t.Context(), "ssh/sign/ops", "netops", key, "8h")
	if err != nil || !slices.Equal(c.ValidPrincipals, []string{"netops"}) {
		t.Fatal(c, err)
	}
	if _, ok := c.Extensions["permit-pty"]; !ok {
		t.Error("no terminal with this certificate")
	}
	if _, err := NewSecretStore(client(t, f), "", "ldap", "ops", "wrong").Check(t.Context()); err == nil || !strings.Contains(err.Error(), "ldap operation failed") {
		t.Error(err)
	}
}

func TestSend(t *testing.T) {
	f := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bin" {
			w.Write([]byte{0, 0xff, 1})
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(201)
		io.WriteString(w, `{"id":9124,"state":"active"}`)
	}))
	defer f.Close()
	r, _ := http.NewRequest("POST", f.URL, strings.NewReader("{}"))
	a, err := Send(t.Context(), f.Client(), r)
	if err != nil || a.Status != 201 || a.Text != "201 Created" || a.Body != "{\n  \"id\": 9124,\n  \"state\": \"active\"\n}" || a.Type != "application/json" {
		t.Errorf("%v %+v", err, a)
	}
	r, _ = http.NewRequest("GET", f.URL+"/bin", nil)
	if a, err = Send(t.Context(), f.Client(), r); err != nil || a.Body != "3 bytes that are no text" {
		t.Errorf("%v %+v", err, a)
	}
}

// here runs command lines on this computer like a session would do elsewhere.
func here(t *testing.T, tools map[string]string) *Shell {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no shell")
	}
	bin := t.TempDir()
	for name, script := range tools {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return &Shell{Name: "ops-server", Start: func(ctx context.Context, command string, in io.Reader, out, errs io.Writer) error {
		c := exec.CommandContext(ctx, "sh", "-c", "echo Welcome; "+command)
		c.Env = append(os.Environ(), "HOME="+bin, "PATH="+bin+":"+os.Getenv("PATH"))
		os.MkdirAll(filepath.Join(bin, ".local"), 0o755)
		os.Symlink(bin, filepath.Join(bin, ".local", "bin"))
		c.Stdout, c.Stderr = out, errs
		c.WaitDelay = time.Second
		err := c.Run()
		var e *exec.ExitError
		if errors.As(err, &e) {
			return &ExitError{Program: "sh", Code: e.ExitCode()}
		}
		return err
	}}
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		p := filepath.Join(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPlaybooks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my play's")
	write(t, dir, map[string]string{
		"core.yml": "---\n- name: \"Set NTP servers\"\n  hosts: core\n  tasks: []\n", "site.yaml": "- import_playbook: core.yml\n", "group_vars/all.yml": "hosts: 3\n",
		"roles/x.yml": "- hosts: all\n", "vars.yml": "a: b\n", "playbooks/back up.yml": "- hosts: all\n",
	})
	sh := here(t, map[string]string{
		"ansible-inventory": `echo "[WARNING]: something" >&2
echo '{"_meta": {"hostvars": {"core-sw-01": {"ansible_host": "172.16.0.5", "ansible_port": 2222, "ansible_user": "{{ vault_user }}"}}}, "all": {"children": ["core"]}, "core": {"hosts": ["core-sw-01", "core-sw-02"]}}'`,
		"ansible-playbook": `if [ "$1" = --version ]; then echo "ansible-playbook [core 2.17.1]"; exit; fi
case "$*" in *--list-hosts*) printf '    hosts (2):\n      core-sw-01\n      core-sw-02\n'; exit;; esac
echo "args: $*" >&2
case "$*" in *slow*) trap 'echo interrupted; exit 130' INT; echo ready; while :; do sleep 0.05; done;; esac
echo "PLAY RECAP ***"
echo "core-sw-01 : ok=1 changed=0 unreachable=1 failed=0"
exit 4`,
	})
	p := &Playbooks{Run: sh, Dir: dir, Inventory: "hosts.ini"}
	if s, err := p.Check(t.Context()); err != nil || s != "ansible-playbook [core 2.17.1] on ops-server" {
		t.Error(s, err)
	}
	list, err := p.Templates(t.Context())
	got := ""
	for _, x := range list {
		got += x.ID + "=" + x.Name + ";"
	}
	if err != nil || got != "core.yml=Set NTP servers;playbooks/back up.yml=playbooks/back up.yml;site.yaml=site.yaml;" {
		t.Fatal(got, err)
	}
	d, err := p.Template(t.Context(), "core.yml")
	if err != nil || !slices.Equal(d.Hosts, []Known{{"core-sw-01", "172.16.0.5"}, {"core-sw-02", "core-sw-02"}}) {
		t.Fatal(d, err)
	}
	filter, _ := ParseFilter("group=core, name=core-sw-01")
	if h, err := p.Hosts(t.Context(), filter.Match); err != nil || len(h) != 1 || h[0].Addr["port"] != "2222" || h[0].Addr["user"] != "" {
		t.Errorf("%v %+v", err, h)
	}
	var l log
	r, err := p.Launch(t.Context(), Launch{Template: "playbooks/back up.yml", Hosts: []string{"core-sw-01", "core-sw-02"}, DryRun: true, Diff: true}, l.watch())
	if err != nil || r != (Result{"failed", "1 host not reached"}) || !strings.HasPrefix(l.text, "args: -v -i hosts.ini --limit core-sw-01,core-sw-02 --check --diff -- playbooks/back up.yml\n") {
		t.Errorf("%v %v %q", r, err, l.text)
	}
	ctx, cancel := context.WithCancel(t.Context())
	l = log{}
	var begin time.Time
	w := l.watch()
	show := w.Text
	w.Text = func(s string) {
		show(s)
		if begin.IsZero() && strings.Contains(s, "ready") { // starting it can take a while
			begin = time.Now()
			time.AfterFunc(100*time.Millisecond, cancel)
		}
	}
	if r, err := p.Launch(ctx, Launch{Template: "slow.yml", All: true}, w); r.State != "stopped" || !errors.Is(err, context.Canceled) || !strings.Contains(l.text, "interrupted") || time.Since(begin) > 4*time.Second {
		t.Errorf("%v %v %q %v", r, err, l.text, time.Since(begin))
	}
	p.Tool = "nowhere/ansible-playbook"
	if _, err := p.Check(t.Context()); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Error(err)
	}
	p.Dir = "/does/not/exist"
	if _, err := p.Templates(t.Context()); err == nil {
		t.Error("no error for a folder that does not exist")
	}
}

func TestConfigurations(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"prod/main.tf": "", "prod/more.tf": "", "lab/main.tf": "", "new/main.tf": "", "README.md": ""})
	sh := here(t, map[string]string{"terraform": `d=${1#-chdir=}
[ "$1" = version ] && { echo "Terraform v1.9.5"; exit; }
case "$2" in
plan) case $d in lab) echo "No changes."; exit 0;; new) echo 'Error: Inconsistent dependency lock file. Please run "terraform init"'; exit 1;; esac
  for arg in "$@"; do case "$arg" in -out=*) echo plan > "$d/${arg#-out=}";; esac; done; echo "Plan: 1 to add, 0 to change, 2 to destroy."; exit 2;;
show) echo '{"resource_changes": [{"change": {"actions": ["create"]}}, {"change": {"actions": ["delete"]}}, {"change": {"actions": ["delete"]}}, {"change": {"actions": ["no-op"]}}]}';;
output) [ -f $d/done ] && echo '{"web_ips": {"sensitive": false, "value": {"web1": "10.0.0.1", "n": 3}}}' || echo '{}';;
apply) cat $d/$5 && touch $d/done && echo "Apply complete!";;
esac`})
	c := &Configurations{Run: sh, Dir: dir}
	if s, err := c.Check(t.Context()); err != nil || s != "Terraform v1.9.5 on ops-server" {
		t.Error(s, err)
	}
	list, err := c.Workspaces(t.Context())
	if err != nil || len(list) != 3 || list[2].ID != "prod" {
		t.Fatalf("%v %+v", err, list)
	}
	start := func(ws string) (Result, string) {
		t.Helper()
		var l log
		r, err := c.Start(t.Context(), ws, l.watch())
		if err != nil {
			t.Fatal(err)
		}
		return r, l.text
	}
	if r, _ := start("lab"); r.Text != "No changes" {
		t.Error(r)
	}
	if r, s := start("new"); r.State != "failed" || !strings.Contains(s, "not prepared yet") {
		t.Error(r, s)
	}
	if r, _ := start("prod"); r.State != "waiting" {
		t.Error(r)
	}
	p, err := c.Plan(t.Context(), "prod")
	if err != nil || p.Add != 1 || p.Destroy != 2 || !p.Apply {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := c.Apply(t.Context(), "prod", "older", new(log).watch()); err == nil {
		t.Error("another plan was applied")
	}
	var l log
	if r, err := c.Apply(t.Context(), "prod", p.Run, l.watch()); err != nil || r.Text != "Applied" || l.text != "plan\nApply complete!\n" {
		t.Error(r, err, l.text)
	}
	if _, err := os.Stat(filepath.Join(dir, "prod", planFile+p.Run)); err == nil {
		t.Error("the plan is still there")
	}
	if _, err := c.Apply(t.Context(), "prod", p.Run, new(log).watch()); err == nil {
		t.Error("a plan was applied twice")
	}
	if h, err := c.Hosts(t.Context(), all); err != nil || len(h) != 1 || h[0].Name != "web1" {
		t.Errorf("%v %+v", err, h)
	}
}

// Tokens are only sent where nobody on the way can read them.
func TestTokensNeedEncryption(t *testing.T) {
	for address, ok := range map[string]bool{
		"awx.example": true, "https://awx.example/": true, "http://127.0.0.1:8080": true, "http://localhost:8080": true, "http://[::1]:8080": true,
		"http://awx.example": false, "http://10.0.0.5": false, "http://localhost.example": false, "http://127.0.0.1.example": false, "HTTP://awx.example": false,
	} {
		_, err := NewClient("AWX", address, http.DefaultClient)
		if (err == nil) != ok {
			t.Errorf("%s: %v", address, err)
		}
		if !ok && err != nil && !strings.Contains(err.Error(), "https://") {
			t.Errorf("%s: the message does not say what to do: %v", address, err)
		}
	}
}

func TestPlanCancellationAndReplacement(t *testing.T) {
	dir := t.TempDir()
	sh := here(t, map[string]string{"terraform": `case "$2" in
 plan) for arg in "$@"; do case "$arg" in -out=*) echo plan > "${arg#-out=}";; esac; done; exit 2;;
 show) if test -f broken; then echo bad; else echo '{"resource_changes":[]}'; fi;;
 output) echo '{}';;
 esac`})
	c := &Configurations{Run: sh, Dir: dir}
	start := func() (Result, error) { return c.Start(t.Context(), ".", new(log).watch()) }
	if _, err := start(); err != nil {
		t.Fatal(err)
	}
	old, _ := c.Plan(t.Context(), ".")
	if _, err := start(); err != nil {
		t.Fatal(err)
	}
	next, _ := c.Plan(t.Context(), ".")
	if old.Run == next.Run || c.Discard(t.Context(), ".", old.Run) == nil {
		t.Fatal("old plan was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, planFile+old.Run)); !os.IsNotExist(err) {
		t.Fatal("superseded file remained")
	}
	if err := os.WriteFile(filepath.Join(dir, "broken"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := start(); err == nil {
		t.Fatal("unreadable plan accepted")
	}
	if files, err := os.ReadDir(filepath.Join(dir, planFolder)); err != nil || len(files) != 0 {
		t.Fatal("failed plan was not removed", err)
	}
	c.operation.Lock()
	if _, err := start(); err == nil {
		t.Fatal("overlapping writer")
	}
	c.operation.Unlock()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Start(ctx, ".", new(log).watch()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := c.Start(t.Context(), "../outside", new(log).watch()); err == nil {
		t.Fatal("accepted parent directory")
	}
}
