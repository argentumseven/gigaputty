package automation

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These run the real programs, when their paths are given.

func TestRealTerraform(t *testing.T) {
	tool := os.Getenv("GP_TERRAFORM")
	if tool == "" {
		t.Skip("GP_TERRAFORM is not set")
	}
	dir := t.TempDir()
	write(t, dir, map[string]string{"net/main.tf": `variable "n" { default = 1 }
resource "terraform_data" "web" {
  input = { size = "small", key = sensitive("topsecret"), n = var.n }
}
resource "terraform_data" "bad" {
  input = "z"
  provisioner "local-exec" { command = "exit 3" }
}
resource "terraform_data" "after" { input = terraform_data.bad.id }
output "web_ip" { value = "10.0.0.9" }
output "key" {
  value     = "topsecret"
  sensitive = true
}
`})
	if b, err := exec.Command(tool, "-chdir="+filepath.Join(dir, "net"), "init").CombinedOutput(); err != nil {
		t.Fatalf("%s", b)
	}
	c := &Configurations{Run: here(t, nil), Dir: dir, Tool: tool}
	var l log
	var rep *Report
	w := l.watch()
	w.Report = func(r *Report) { rep = r }
	r, err := c.Start(t.Context(), "net", w)
	if err != nil || r.State != "waiting" || rep == nil || len(rep.Changes) != 3 || rep.Changes[0].State != "planned" || !strings.Contains(l.text, "will be created") {
		t.Fatal(r, err, rep, l.text)
	}
	p, err := c.Plan(t.Context(), "net")
	if err != nil || p.Add != 3 {
		t.Fatal(p, err)
	}
	r, err = c.Apply(t.Context(), "net", p.Run, w)
	got := ""
	for _, x := range rep.Changes {
		got += x.Address + " " + x.State + "\n"
	}
	if r.State != "failed" || got != "terraform_data.bad failed\nterraform_data.after not made\nterraform_data.web done\n" {
		t.Error(r, err, got)
	}
	if p, err = c.Plan(t.Context(), "net"); err != nil || len(p.Outputs) != 2 || p.Outputs[0].Name != "key" || p.Outputs[0].Value != "" || p.Outputs[1].Value != "10.0.0.9" {
		t.Errorf("%v %+v", err, p)
	}
	b, _ := json.Marshal([]any{p, rep, l.text})
	if strings.Contains(string(b), "topsecret") {
		t.Errorf("a secret value got out: %s", b)
	}
}

func TestRealAnsible(t *testing.T) {
	tool := os.Getenv("GP_ANSIBLE")
	if tool == "" {
		t.Skip("GP_ANSIBLE is not set")
	}
	dir := t.TempDir()
	write(t, dir, map[string]string{"hosts.ini": "[core]\ncore-01 ansible_connection=local\ncore-02 ansible_connection=local\n", "ansible.cfg": "[defaults]\nstdout_callback=minimal\ndisplay_ok_hosts=no\n",
		"site.yml": `- name: Core
  hosts: core
  gather_facts: false
  tasks:
    - name: Say
      ansible.builtin.command: echo hello
    - name: Store
      ansible.builtin.copy: {content: "ntp 1\n", dest: "` + dir + `/{{ inventory_hostname }}.cfg"}
    - name: Key
      ansible.builtin.command: echo topsecret
      no_log: true
    - name: Nothing
      ansible.builtin.debug: {msg: "x"}
    - name: More
      ansible.builtin.debug: {msg: "y"}
    - name: Stop
      ansible.builtin.fail: {msg: "no such vlan"}
      when: inventory_hostname == 'core-02'
`})
	// A login shell can reset PATH. Use the configured executable like the app.
	p := &Playbooks{Run: here(t, nil), Dir: dir, Inventory: "hosts.ini", Tool: tool}
	var l log
	var rep *Report
	w := l.watch()
	w.Report = func(r *Report) { rep = r }
	r, err := p.Launch(t.Context(), Launch{Template: "site.yml", Hosts: []string{"core-01", "core-02"}, Diff: true}, w)
	if err != nil || r.State != "failed" || rep == nil {
		t.Fatal(r, err, l.text)
	}
	if got := shape(rep); got != "core-02: failed, 3 changed\n  changed Say\n  changed Store\n  changed Key\n  ok Nothing\n  ok More\n  failed Stop\ncore-01: changed, 3 changed\n  changed Say\n  changed Store\n  changed Key\n  ok Nothing\n  ok More\n  skipped Stop\n" {
		t.Errorf("got\n%s\n%s", got, l.text)
	}
	if s := rep.Hosts[0].Steps; s[0].Output != "hello" || !strings.Contains(s[1].Diff, "+ntp 1") || !s[2].Hidden || s[5].Message != "no such vlan" {
		t.Errorf("%+v", s)
	}
	if strings.Contains(l.text, "topsecret") {
		t.Errorf("a hidden result got out:\n%s", l.text)
	}
}
