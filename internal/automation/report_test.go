package automation

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func record(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func shape(r *Report) string {
	var b strings.Builder
	var steps func(in string, l []Step)
	steps = func(in string, l []Step) {
		for _, s := range l {
			fmt.Fprintf(&b, "%s%s %s\n", in, s.State, s.Name)
			steps(in+"  ", s.Items)
		}
	}
	for _, h := range r.Hosts {
		fmt.Fprintf(&b, "%s: %s, %d changed\n", h.Name, h.State, h.Changed)
		steps("  ", h.Steps)
	}
	return b.String()
}

// What ansible-playbook 2.22 has printed.
func TestPlaybookOutput(t *testing.T) {
	p := &playbookOutput{now: time.Now}
	var log strings.Builder
	for l := range strings.Lines(record(t, "playbook.txt")) {
		log.WriteString(p.line(strings.TrimSuffix(l, "\n")))
	}
	r := p.report(p.ends)
	want := `gone: unreachable, 0 changed
  unreachable Read the state
core-01: failed, 4 changed
  ok Read the state
  changed Write the config
  changed Store the key
  changed Many things
    changed a
    changed b
    changed c
  ok Only somewhere
  ignored A failure that is ignored
  ok ansible.builtin.debug
  skipped ansible.builtin.fail
  changed Reload it
  ok Gathering Facts
  failed ansible.builtin.fail
core-02: failed, 2 changed
  ok Read the state
  changed Write the config
  changed Store the key
  failed Many things
    changed a
    failed b
    changed c
dist 03: changed, 4 changed
  ok Read the state
  changed Write the config
  changed Store the key
  changed Many things
    changed a
    changed b
    changed c
  skipped Only somewhere
  ignored A failure that is ignored
  ok ansible.builtin.debug
  failed ansible.builtin.fail
  ok ansible.builtin.debug
  changed Reload it
`
	if got := shape(r); got != want {
		t.Errorf("got\n%s", got)
	}
	s := r.Hosts[1].Steps
	if x := s[0]; x.Output != "out one\nout two" || x.Errors != "err" || x.Code == nil || *x.Code != 0 || len(x.Sent) != 1 || x.Sent[0] != `sh -c 'echo out one; echo out two; echo err >&2'` || x.Rest != "" || x.Play != "Campus core" || x.Seconds == nil {
		t.Errorf("%+v", x)
	}
	if x := s[1]; x.Diff != "--- before: /srv/play/out-core-01\n+++ after: /srv/play/out-core-01\n@@ -1 +1 @@\n-ntp server 192.0.2.10\n+ntp server 10.0.0.6 prefer" || !strings.Contains(x.Rest, `"dest": "/srv/play/out-core-01"`) {
		t.Errorf("%+v", x)
	}
	if x := s[2]; !x.Hidden || x.Output+x.Message+x.Rest != "" {
		t.Errorf("%+v", x)
	}
	if x := s[4]; x.Message != "hello\nworld" {
		t.Errorf("%+v", x)
	}
	if x := s[6]; x.Rest != "{\n  \"inventory_hostname\": \"core-01\"\n}" {
		t.Errorf("%+v", x)
	}
	if x := r.Hosts[2].Steps[3].Items[1]; x.Message != "The command exited with a non-zero return code." || *x.Code != 1 {
		t.Errorf("%+v", x)
	}
	// The log looks as it does without -v.
	for _, x := range []string{"\nok: [core-01]\nok: [dist 03]\n", "\nchanged: [dist 03] => (item=a)\n", "ok: [core-01] => {\n    \"msg\": \"hello\\nworld\"\n}\n", "\nskipping: [core-01]\n", "fatal: [core-01]: FAILED! => {\"changed\": false, \"msg\": \"end\"}\n", "+ntp server 10.0.0.6 prefer\n", "...ignoring\n"} {
		if !strings.Contains(log.String(), x) {
			t.Errorf("%q is not in the log", x)
		}
	}
	if strings.Contains(log.String(), "checksum") || strings.Contains(log.String(), "censored") {
		t.Error("the log has more than without -v")
	}
}

// Nothing that a device sends passes for a result of another one.
func TestPlaybookForged(t *testing.T) {
	p := &playbookOutput{now: time.Now}
	for l := range strings.Lines("PLAY [x] ***\n\nTASK [one] ***\nok: [a] => (item=x) => {\"changed\": false, \"item\": \"x\"}\nok: [b] => (item=x) => {\"changed\": false, \"item\": \"x\"}\n--- before\n+++ after\n@@ -1 +1 @@\n-old\n+ok: [a] => {}\n\nok: [b -> c] => (item=y) => {z}) => {\"changed\": true, \"msg\": \"fatal: [a]: FAILED! => {}\"}\n") {
		p.line(strings.TrimSuffix(l, "\n"))
	}
	if got := shape(p.report(nil)); got != "b: changed, 1 changed\n  changed one\n    ok x\n    changed y) => {z}\na: ok, 0 changed\n  ok one\n    ok x\n" {
		// The word in front counts, not what the result claims.
		if got != "a: ok, 0 changed\n  ok one\n    ok x\nb: ok, 0 changed\n  ok one\n    ok x\n    ok y) => {z}\n" {
			t.Errorf("got\n%s", got)
		}
	}
	for _, h := range p.report(nil).Hosts {
		if h.Steps[0].Diff != "" {
			t.Errorf("a difference of nobody knows whom is said to be of %s", h.Name)
		}
	}
}

func TestDifferences(t *testing.T) {
	a := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"
	b := "1\n2\n3\n4\nfive\n6\n7\n8\n9\n10\n11\n"
	for _, x := range []struct {
		in   any
		want string
	}{
		{map[string]any{"before": a, "after": b, "before_header": "/etc/x"}, "--- /etc/x\n+++ after\n@@\n 2\n 3\n 4\n-5\n+five\n 6\n 7\n 8\n 9\n 10\n+11"},
		{map[string]any{"before": "", "after": "x"}, "+x"}, {map[string]any{"before": "x", "after": "x"}, ""},
		{map[string]any{"before": map[string]any{"path": "/a", "state": "absent"}, "after": map[string]any{"path": "/a", "state": "file"}}, " {\n   \"path\": \"/a\",\n-  \"state\": \"absent\"\n+  \"state\": \"file\"\n }"},
		{[]any{map[string]any{"prepared": "+ ntp server 10.0.0.6\n"}, map[string]any{}}, "+ ntp server 10.0.0.6"}, {nil, ""},
	} {
		if got := differences(x.in); got != x.want {
			t.Errorf("got\n%s\nwant\n%s", got, x.want)
		}
	}
}

// What terraform 1.14 has printed about an apply of which one part failed.
func TestTerraformReport(t *testing.T) {
	var p planned
	if err := json.Unmarshal([]byte(record(t, "plan.json")), &p); err != nil {
		t.Fatal(err)
	}
	r := tfReport{Report: Report{Changes: p.changes()}}
	r.read(record(t, "apply.txt"))
	out := r.finish(true)
	var b strings.Builder
	text := func(s *string) string {
		if s == nil {
			return "-"
		}
		return *s
	}
	for _, c := range out.Changes {
		fmt.Fprintf(&b, "%s %s: %s\n", c.Action, c.Address, c.State)
		for _, a := range c.Attributes {
			switch {
			case a.Secret:
				fmt.Fprintf(&b, "  %s: secret\n", a.Name)
			case a.Unknown:
				fmt.Fprintf(&b, "  %s: %s -> later\n", a.Name, text(a.Before))
			default:
				fmt.Fprintf(&b, "  %s: %s -> %s\n", a.Name, text(a.Before), text(a.After))
			}
		}
	}
	want := `create terraform_data.bad: failed
  id: - -> later
  input: - -> z
  output: - -> later
create terraform_data.after: not made
  id: - -> later
  input: - -> later
  output: - -> later
update terraform_data.old: done
  input: old rules -> web tier
  output: old rules -> later
update terraform_data.web[0]: done
  input.size: small -> large
  output: secret
delete terraform_data.web[1]: done
  id: b2f45987-ebd1-cb29-71ef-ca0f1a8c7afa -> -
  input.key: secret
  input.nested.deep: x1 -> -
  input.size: small -> -
  input.tags: ["a","b"] -> -
  output.key: secret
  output.nested.deep: x1 -> -
  output.size: small -> -
  output.tags: ["a","b"] -> -
`
	if b.String() != want {
		t.Errorf("got\n%s", b.String())
	}
	if j, _ := json.Marshal(out); strings.Contains(string(j), "topsecret") {
		t.Error("a secret value is in the report")
	}
	if c := out.Changes[0]; len(c.Problems) != 1 || c.Problems[0].Summary != "local-exec provisioner error" || c.Problems[0].Where != `main.tf, line 23, in resource "terraform_data" "bad"` || c.Seconds == nil {
		t.Errorf("%+v", c)
	}
	if c := out.Changes[2]; c.ID != "546e9396-8de5-10ba-1d16-52329dce0b1c" {
		t.Errorf("%+v", c)
	}
}

func TestReplaceAndMissing(t *testing.T) {
	line := func(kind, action string) string {
		return `{"@message":"x","type":"` + kind + `","hook":{"resource":{"addr":"a.b"},"action":"` + action + `","elapsed_seconds":2}}` + "\n"
	}
	for log, want := range map[string]string{
		line("apply_start", "delete"):                                       "unfinished",
		line("apply_complete", "delete"):                                    "unfinished",
		line("apply_complete", "delete") + line("apply_complete", "create"): "done",
		line("apply_complete", "delete") + line("apply_errored", "create"):  "failed",
		`{"@message":"Error: no","type":"diagnostic","diagnostic":{"severity":"error","summary":"no","address":"c.d","range":{"filename":"x.tf","start":{"line":3}}}}`: "not made",
	} {
		r := tfReport{Report: Report{Changes: []Change{{Address: "a.b", Action: "replace", State: "planned"}}}}
		r.read(log)
		if out := r.finish(true); out.Changes[0].State != want || strings.Contains(log, "diagnostic") && (len(out.Problems) != 1 || out.Problems[0].Where != "x.tf, line 3, with c.d") {
			t.Errorf("%s: %+v", want, out)
		}
	}
	// An older version prints text for people.
	r := tfReport{Report: Report{Changes: []Change{{Address: "a.b", Action: "create", State: "planned"}}}}
	r.read("a.b: Creating...\n")
	if out := r.finish(true); out.Changes[0].State != "planned" || len(out.Notes) != 1 {
		t.Errorf("%+v", out)
	}
}
