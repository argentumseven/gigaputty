package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func ptr[T any](v T) *T { return &v }

// says makes the window answer a kind of question.
func (w *window) says(kind string, v any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.reply[kind] = v
}

func (w *window) questions() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

func server(t *testing.T, tls bool, h http.HandlerFunc) string {
	s := httptest.NewUnstartedServer(h)
	if tls {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s.URL
}

func TestFoldersFromAnInventory(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("vault-new", protection)
	down := false
	url := server(t, true, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Token k1":
			http.Error(w, `{"detail": "Invalid token"}`, 403)
		case down:
			http.Error(w, "{}", 502)
		case r.URL.Path == "/api/status/":
			io.WriteString(w, `{"netbox-version": "4.5.0"}`)
		case r.URL.Path == "/api/dcim/devices/":
			io.WriteString(w, `{"next": null, "results": [
				{"id": 1, "name": "core-sw-01", "role": {"slug": "core-switch"}, "status": {"value": "active"}, "primary_ip": {"address": "172.16.0.5/24"}, "oob_ip": {"address": "192.168.1.5/24"}},
				{"id": 2, "name": "edge-fw-01", "role": {"slug": "firewall"}, "status": {"value": "active"}, "primary_ip": {"address": "172.16.0.9/24"}},
				{"id": 3, "name": "old", "role": {"slug": "core-switch"}, "status": {"value": "offline"}}]}`)
		default:
			io.WriteString(w, `{"next": null, "results": []}`)
		}
	})
	c, err := a.SaveConnection(model.Connection{Kind: model.ConnNetBox, URL: url, Fills: []model.Fill{
		{Folder: "/NetBox/Core/", Filter: "role=core-switch, status=active", Address: "console", Username: "ops", RuleSet: "network-common", Production: true},
		{Folder: "NetBox/Rest", Filter: "status=active", Protocol: "telnet", Port: 2023},
	}}, ptr("k1"))
	if err != nil {
		t.Fatal(err)
	}
	// Work in the background must not ask about the certificate.
	if _, err := a.CheckConnection(c.ID, true); err == nil || !strings.Contains(err.Error(), "not trusted yet") {
		t.Errorf("quiet check: %v", err)
	}
	if s, err := a.CheckConnection(c.ID, false); s != "NetBox 4.5.0" || err != nil {
		t.Fatalf("%q %v", s, err)
	}
	e, err := a.Explore(c.ID, c.Fills, false)
	if err != nil || e.Total != 3 || fmt.Sprint(e.Counts, e.Samples) != "[1 1] [[core-sw-01] [edge-fw-01]]" {
		t.Errorf("%v %+v", err, e)
	}
	if n, err := a.Refresh(c.ID); n != 2 || err != nil {
		t.Fatal(n, err)
	}
	list := a.State().Sessions
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	core := list[0]
	if core.Name != "core-sw-01" {
		core = list[1]
	}
	if core.Host != "192.168.1.5" || core.Username != "ops" || !core.Production || core.Folder != "NetBox/Core" || core.Highlight.Sets[0].ID != "network-common" || core.Source != c.ID {
		t.Errorf("%+v", core)
	}
	if v := a.Automation().Connections[0]; !v.Secret || v.Health.State != "ok" || v.Found != 2 || fmt.Sprint(v.Counts) != "[1 1]" {
		t.Errorf("%+v", v)
	}
	// A server that is down does not empty the folders.
	down = true
	if _, err := a.Refresh(c.ID); err == nil || len(a.State().Sessions) != 2 {
		t.Errorf("%v, %d left", err, len(a.State().Sessions))
	}
	if v := a.Automation().Connections[0]; v.Health.State != "failed" {
		t.Errorf("%+v", v.Health)
	}
	if hostkeys := strings.Count(strings.Join(w.questions(), "\n"), "hostkey"); hostkeys != 1 {
		t.Errorf("asked %d times about the certificate", hostkeys)
	}
	for _, bad := range []model.Connection{{Kind: "x"}, {Kind: model.ConnNetBox, URL: "ftp://x"}, {Kind: model.ConnNetBox, Fills: []model.Fill{{Folder: "", Filter: ""}}}, {Kind: model.ConnNetBox, Fills: []model.Fill{{Folder: "x", Filter: "role"}}}} {
		if _, err := a.SaveConnection(bad, nil); err == nil {
			t.Errorf("%+v is accepted", bad)
		}
	}
	if err := a.DeleteConnection(c.ID); err != nil || len(a.State().Sessions) != 0 || a.vault.Has(secretKey(c.ID)) {
		t.Errorf("%v: something is left", err)
	}
	log, err := a.ActivityLog(3)
	if err != nil || len(log) != 3 || log[0].What != "Connection deleted" || !log[1].Failed || log[2].Result != "2 found" {
		t.Errorf("%v %+v", err, log)
	}
}

func TestLoginsFromAVault(t *testing.T) {
	t.Parallel()
	_, ca, _ := ed25519.GenerateKey(rand.Reader)
	signer, _ := ssh.NewSignerFromKey(ca)
	file := filepath.Join(t.TempDir(), "ca.pub")
	os.WriteFile(file, ssh.MarshalAuthorizedKey(signer.PublicKey()), 0o600)
	signed, reads := 0, 0
	url := server(t, false, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-Vault-Token") != "tok":
			http.Error(w, `{"errors": ["permission denied"]}`, 403)
		case r.URL.Path == "/v1/sys/internal/ui/mounts/kv/tacacs":
			io.WriteString(w, `{"data": {"path": "kv/", "options": {"version": "2"}}}`)
		case r.URL.Path == "/v1/kv/data/tacacs":
			reads++
			io.WriteString(w, `{"data": {"data": {"username": "netops", "password": "s3cret"}}}`)
		case r.URL.Path == "/v1/ssh/sign/ops":
			signed++
			var in map[string]any
			json.NewDecoder(r.Body).Decode(&in)
			key, _, _, _, _ := ssh.ParseAuthorizedKey([]byte(in["public_key"].(string)))
			c := &ssh.Certificate{Key: key, CertType: ssh.UserCert, ValidPrincipals: []string{in["valid_principals"].(string)}, ValidBefore: uint64(time.Now().Add(time.Hour).Unix())}
			c.Extensions = map[string]string{"permit-pty": "", "permit-port-forwarding": ""}
			c.SignCert(rand.Reader, signer)
			json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"signed_key": string(ssh.MarshalAuthorizedKey(c))}})
		default:
			http.Error(w, `{"errors": []}`, 404)
		}
	})
	a, w := open(t)
	w.says("vault-new", protection)
	c, err := a.SaveConnection(model.Connection{Kind: model.ConnVault, URL: url, Logins: []model.Login{
		{Folder: "Servers", Kind: "certificate", Path: "ssh/sign/ops"},
		{Folder: "Servers/Old", Kind: "password", Path: "kv/missing"},
		{Folder: "Network", Kind: "password", Path: "kv/tacacs"},
	}}, ptr("tok"))
	if err != nil {
		t.Fatal(err)
	}

	s := sshd(t, "TrustedUserCAKeys "+file, "AuthorizedKeysFile none")
	s.Folder, s.SSH.IdentityFiles = "Servers/Linux", nil
	id := connect(t, a, w, s)
	jump := s
	jump.Name = "jump"
	if jump, err = a.SaveSession(jump, Passwords{}); err != nil {
		t.Fatal(err)
	}
	s.SSH.Jump = []string{jump.ID}
	connect(t, a, w, s)
	if signed != 1 {
		t.Errorf("signed %d certificates", signed)
	}
	if c, err := a.ssh(id); err != nil || c == nil {
		t.Error(err)
	}

	// A device that shows what it gets.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go io.Copy(c, c)
		}
	}()
	raw := model.Session{Name: "sw", Folder: "Network/Core", Protocol: model.ProtoRaw, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
	id = connect(t, a, w, raw)
	if err := a.RunMacro([]string{id}, "", "<{{username}}/{{session}}>", "login"); err != nil {
		t.Fatal(err)
	}
	w.wait("the login", func() bool { return strings.Contains(w.text(id), "<netops/sw>") })
	if err := a.RunMacro([]string{id}, "", `{{password}}\r`, ""); err == nil {
		t.Error("a button sends the password")
	}
	if reads != 1 {
		t.Errorf("read %d times", reads)
	}
	// Nothing of it is on the disk.
	filepath.WalkDir(a.store.Dir, func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("s3cret")) || bytes.Contains(b, []byte(`"tok"`)) {
			t.Errorf("%s contains a secret", p)
		}
		return nil
	})
	if x, err := a.TryLogin(c.ID, c.Logins[0]); err != nil || !strings.HasPrefix(x, "Certificate for test, valid until ") {
		t.Error(x, err)
	}
	if x, err := a.TryLogin(c.ID, c.Logins[2]); err != nil || x != "Found a password for netops" {
		t.Error(x, err)
	}
	if _, err := a.TryLogin(c.ID, c.Logins[1]); err == nil {
		t.Error("a missing secret is found")
	}
	if con, rule, ok := a.loginRule(&model.Session{ID: "x", Folder: "Servers/Old/a"}); !ok || con != c.ID || rule.Path != "kv/missing" {
		t.Error(rule)
	}
	for _, s := range []model.Session{{Folder: "Servers2"}, {ID: "x"}, {Folder: "Servers", CredentialID: "x"}} {
		if _, rule, ok := a.loginRule(&s); ok {
			t.Errorf("%+v uses %+v", s, rule)
		}
	}
}

// tools makes programs that stand in for the real ones.
func tools(t *testing.T, scripts map[string]string) string {
	dir := t.TempDir()
	for name, s := range scripts {
		os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+s), 0o755)
	}
	return dir
}

func TestPlaybookHereAndThere(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are shell scripts")
	}
	t.Parallel()
	a, w := open(t)
	bin := tools(t, map[string]string{
		"ansible-playbook": `case "$*" in *--version*) echo "ansible-playbook [core 2.21.0]"; exit;; esac
case "$*" in *--list-hosts*) printf '    hosts (1):\n      sw1\n'; exit;; esac
case "$*" in *slow*) sh -c 'echo "PLAY [Backup] ***"; exec sleep 30'; exit;; esac
echo "PLAY [Backup] ***"
echo "args: $*"
echo "PLAY RECAP ***"
echo "sw1 : ok=2    changed=1    unreachable=0    failed=0    skipped=0    rescued=0    ignored=0"`,
		"ansible-inventory": `echo '{"_meta": {"hostvars": {"sw1": {"ansible_host": "172.16.0.5"}}}, "all": {"children": ["ungrouped"]}, "ungrouped": {"hosts": ["sw1"]}}'`,
	})
	dir := t.TempDir()
	for _, n := range []string{"backup.yml", "slow.yml"} {
		os.WriteFile(filepath.Join(dir, n), []byte("- name: "+n+"\n  hosts: all\n  tasks: []\n"), 0o600)
	}
	s := sshd(t)
	far, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []string{"", far.ID} {
		c, err := a.SaveConnection(model.Connection{Kind: model.ConnAnsible, Name: "Lab" + on, Dir: dir, Inventory: "hosts", Tool: bin + "/ansible-playbook", On: on}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if x, err := a.CheckConnection(c.ID, false); err != nil || !strings.Contains(x, "2.21.0") {
			t.Fatal(x, err)
		}
		list, err := a.Templates(c.ID)
		if err != nil || len(list) != 2 || list[0].State != "" {
			t.Fatalf("%v %+v", err, list)
		}
		id, err := a.RunTemplate(c.ID, "backup", automation.Launch{Template: "backup.yml", Hosts: []string{"sw1"}, DryRun: true, Diff: true})
		if err != nil {
			t.Fatal(err)
		}
		w.wait("the run", func() bool { return w.runs[id].State != "running" && w.runs[id].State != "" })
		w.mu.Lock()
		r := w.runs[id]
		w.mu.Unlock()
		if r.State != "changed" || r.Key != "backup.yml" || r.Name != "backup, dry run" || !strings.Contains(r.Add, "--check") || !strings.Contains(r.Add, "PLAY RECAP") {
			t.Errorf("%+v", r)
		}
		// What it did can be read until the program ends.
		past, err := a.PastRuns(c.ID, "backup.yml")
		if err != nil || len(past) != 1 || past[0].ID != id || past[0].Kind != "dry run" || past[0].State != "changed" {
			t.Fatalf("%v %+v", err, past)
		}
		if d, err := a.RunDetail(c.ID, "backup.yml", id); err != nil || d.Output != r.Add || d.Report == nil || len(d.Report.Hosts) == 0 {
			t.Errorf("%v %+v", err, d)
		}
		if _, err := a.RunDetail(c.ID, "slow.yml", id); err == nil {
			t.Error("the run of another playbook")
		}
		if list, _ = a.Templates(c.ID); list[0].State != "changed" || !strings.HasSuffix(r.Note, list[0].Text) {
			t.Errorf("%+v, run says %q", list[0], r.Note)
		}
		// Stopping kills it, also on the other side.
		begin := time.Now()
		w.says("confirm", true)
		if id, err = a.RunTemplate(c.ID, "slow", automation.Launch{Template: "slow.yml", All: true}); err != nil {
			t.Fatal(err)
		}
		w.wait("output", func() bool { return strings.Contains(w.runs[id].Add, "PLAY [Backup]") })
		// That line comes from the program which the script has started. dash
		// loses an interrupt while it is still starting one.
		a.StopJob(id)
		w.wait("the end", func() bool { return w.runs[id].State == "stopped" })
		if d := time.Since(begin); d > 9*time.Second {
			t.Errorf("stopping took %s", d)
		}
		if err := a.DeleteConnection(c.ID); err != nil || slices.ContainsFunc(a.links.runs, func(r *keptRun) bool { return r.link == c.ID }) {
			t.Error("the runs of a deleted connection are kept", err)
		}
	}
	c, _ := a.SaveConnection(model.Connection{Kind: model.ConnAnsible, Dir: dir, Tool: "/no/such"}, nil)
	if _, err := a.CheckConnection(c.ID, false); err == nil || !strings.Contains(err.Error(), "/no/such/ansible-playbook is not installed") {
		t.Error(err)
	}
}

func TestPlanThatDestroys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	t.Parallel()
	a, w := open(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.tf"), nil, 0o600)
	bin := tools(t, map[string]string{"terraform": `[ "$1" = version ] || shift
case "$1" in
version) echo '{"terraform_version": "1.14.0"}';;
plan) mkdir -p .terraform; for x in "$@"; do case $x in -out=*) echo plan > "${x#-out=}";; esac; done; echo "# aws_instance.web will be destroyed"; echo "Plan: 0 to add, 0 to change, 1 to destroy."; exit 2;;
show) case "$*" in *-json*) echo '{"resource_changes": [{"change": {"actions": ["delete"]}}]}';; esac;;
apply) echo "Destroy complete";;
output) echo '{"bastion_ip": {"sensitive": false, "type": "string", "value": "203.0.113.5"}}';;
workspace) echo "* default";;
esac`})
	c, err := a.SaveConnection(model.Connection{Kind: model.ConnTerraform, Dir: dir, Tool: bin + "/terraform"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := a.Workspaces(c.ID)
	if err != nil || len(ws) != 1 {
		t.Fatalf("%v %+v", err, ws)
	}
	run := func(id string, err error) Run {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		w.wait("the run", func() bool { return w.runs[id].State != "running" && w.runs[id].State != "" })
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.runs[id]
	}
	if r := run(a.StartPlan(c.ID, ws[0].ID, ws[0].Name)); r.State != "waiting" {
		t.Fatalf("%+v", r)
	}
	p, err := a.Plan(c.ID, ws[0].ID)
	if err != nil || p.Destroy != 1 || !p.Apply || !strings.Contains(p.Output, "will be destroyed") {
		t.Fatalf("%v %+v", err, p)
	}
	if _, err := a.ApplyPlan(c.ID, ws[0].ID, ws[0].Name, p.Run, "yes"); err == nil || !strings.Contains(err.Error(), "type "+ws[0].Name) {
		t.Errorf("not refused: %v", err)
	}
	if _, err := a.ApplyPlan(c.ID, ws[0].ID, ws[0].Name, "another", ws[0].Name); err == nil {
		t.Error("another plan is applied")
	}
	if r := run(a.ApplyPlan(c.ID, ws[0].ID, ws[0].Name, p.Run, ws[0].Name)); r.State != "ok" && r.State != "changed" || !strings.Contains(r.Add, "Destroy complete") {
		t.Errorf("%+v", r)
	}
	run(a.StartPlan(c.ID, ws[0].ID, ws[0].Name))
	if p, err = a.Plan(c.ID, ws[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := a.DiscardPlan(c.ID, ws[0].ID, ws[0].Name, p.Run); err != nil {
		t.Error(err)
	}
	if p, err = a.Plan(c.ID, ws[0].ID); err != nil || p.Apply {
		t.Errorf("%v %+v", err, p)
	}
	past, err := a.PastRuns(c.ID, ws[0].ID)
	if err != nil || len(past) != 3 || past[0].Kind != "plan" || past[1].Kind != "apply" {
		t.Errorf("%v %+v", err, past)
	}
	// A plan that waits has no use after the end of the program.
	run(a.StartPlan(c.ID, ws[0].ID, ws[0].Name))
	folder := filepath.Join(dir, ".terraform", "gigaputty")
	if i, err := os.Stat(folder); err != nil || i.Mode().Perm() != 0o700 {
		t.Error("others can read the plan", err)
	}
	a.VaultLock()
	a.forgetPlans()
	if l, err := os.ReadDir(folder); err != nil || len(l) != 0 {
		t.Errorf("%v %v is left", err, l)
	}
}

func TestKeptRuns(t *testing.T) {
	a := &App{}
	for i := range 60 {
		a.keepRun(&keptRun{Past: automation.Past{ID: strconv.Itoa(i)}, detail: automation.Detail{Output: strings.Repeat("x", 3<<20)}})
	}
	if n := len(a.links.runs); n != maxRunsSize/(maxRunText+4) || a.links.runs[0].ID != "59" || a.links.runs[0].size > maxRunText+10 {
		t.Errorf("%d runs, %d bytes each", n, a.links.runs[0].size)
	}
	a.keepRun(&keptRun{remote: "4821"})
	if a.links.runs[0].remote != "" {
		t.Error("a run that the server keeps is kept here too")
	}
}

func TestWebRequest(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("vault-new", protection)
	w.says("macro", map[string]string{"Minutes": "30", "Reason": `say "hi"`})
	var got []string
	url := server(t, false, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.RequestURI+" "+r.Header.Get("Authorization")+" "+r.Header.Get("X-Host")+" "+r.Header.Get("Content-Type")+" "+string(b))
		w.WriteHeader(201)
		io.WriteString(w, `{"id": 7}`)
	})
	s := deviceTerminal(t)
	s.Name = "core sw/01"
	id := connect(t, a, w, s)
	r, err := a.SaveRequest(model.Request{Name: "Downtime", Method: "post", URL: url + "/hosts/{{session}}?m={{?Minutes}}", Body: `{"host": "{{session}}", "m": {{?Minutes}}, "why": "{{?Reason}}"}`, Headers: []model.Header{{Name: "X-Host", Value: "{{session}}"}}, Auth: "bearer"}, ptr("t0ken"))
	if err != nil {
		t.Fatal(err)
	}
	x, err := a.SendRequest(r.ID, id)
	if err != nil || x.Status != 201 || x.Text != "201 Created" {
		t.Fatalf("%v %+v", err, x)
	}
	if want := `POST /hosts/core%20sw%2F01?m=30 Bearer t0ken core sw/01 application/json {"host": "core sw/01", "m": 30, "why": "say \"hi\""}`; got[0] != want {
		t.Errorf("\n%s\n%s", got[0], want)
	}
	if strings.Contains(strings.Join(w.questions(), ""), "confirm") {
		t.Error("asked without need")
	}
	if _, err := a.SendRequest(r.ID, ""); err == nil || !strings.Contains(err.Error(), "{{session}} needs an open session") {
		t.Error(err)
	}
	// Production always asks before something is changed.
	s.Production = true
	id = connect(t, a, w, s)
	if _, err := a.SendRequest(r.ID, id); err == nil || len(got) != 1 {
		t.Errorf("sent without a yes: %v", err)
	}
	w.says("confirm", true)
	if _, err := a.SendRequest(r.ID, id); err != nil || len(got) != 2 {
		t.Error(err)
	}
	r.Body = `{"host": {{session}}}`
	if r, err = a.SaveRequest(r, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SendRequest(r.ID, id); err == nil || !strings.Contains(err.Error(), "no valid JSON") {
		t.Error(err)
	}
	r.Body = "{{wait:x}}"
	if _, err := a.SaveRequest(r, nil); err == nil {
		t.Error("waiting is accepted")
	}
	log, _ := a.ActivityLog(1)
	if len(log) != 1 || log[0].Result != "201 Created" || strings.Contains(fmt.Sprint(log), "t0ken") {
		t.Errorf("%+v", log)
	}
}

func TestLocalAPI(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	if err := a.SetLocalAPI(APIChange{On: ptr(true)}); err == nil {
		t.Error("it is on without a token")
	}
	token, err := a.NewAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(a.store.Dir, "automation.json")); bytes.Contains(b, []byte(token)) {
		t.Error("the token is stored")
	}
	port := freePort(t)
	// Changes that come at the same time do not undo each other.
	var wg sync.WaitGroup
	for _, c := range []APIChange{{Port: &port}, {On: ptr(true)}, {Open: ptr(true)}, {Read: ptr(true)}} {
		wg.Go(func() {
			if err := a.SetLocalAPI(c); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	v := a.Automation().API
	if v.Address != fmt.Sprintf("http://127.0.0.1:%d/v1", port) || v.Hash != "" || !v.Token {
		t.Fatalf("%+v", v)
	}
	call := func(method, path string, body any, change ...func(*http.Request)) (int, map[string]any) {
		t.Helper()
		b, _ := json.Marshal(body)
		r, _ := http.NewRequest(method, v.Address+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+token)
		for _, f := range change {
			f(r)
		}
		r.Close = true
		x, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer x.Body.Close()
		raw, _ := io.ReadAll(x.Body)
		var out map[string]any
		if json.Unmarshal(raw, &out) != nil {
			out = map[string]any{"list": string(raw)}
		}
		return x.StatusCode, out
	}
	for name, change := range map[string]func(*http.Request){
		"no token":        func(r *http.Request) { r.Header.Del("Authorization") },
		"wrong token":     func(r *http.Request) { r.Header.Set("Authorization", "Bearer gp_x") },
		"a web page":      func(r *http.Request) { r.Header.Set("Origin", "https://example.com") },
		"another name":    func(r *http.Request) { r.Host = "evil.example:" + fmt.Sprint(port) },
		"a browser":       func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "none") },
		"an address only": func(r *http.Request) { r.Host = "127.0.0.1" },
	} {
		if n, out := call("GET", "/sessions", nil, change); n != 401 && n != 403 {
			t.Errorf("%s: %d %v", name, n, out)
		}
	}
	sh := shell(t)
	sh.Name = "router"
	if _, err := a.SaveSession(sh, Passwords{}); err != nil {
		t.Fatal(err)
	}
	prod := deviceTerminal(t)
	prod.Name, prod.Production = "live", true
	a.SaveSession(prod, Passwords{})
	if n, out := call("GET", "/sessions", nil); n != 200 || !strings.Contains(out["list"].(string), "router") {
		t.Error(n, out)
	}
	n, out := call("POST", "/tabs", map[string]any{"session": "Router"})
	if n != 200 || out["state"] != "open" {
		t.Fatal(n, out)
	}
	tab := "/tabs/" + out["id"].(string)
	if n, out := call("POST", tab+"/send", map[string]any{"text": "echo hi"}); n != 403 || !strings.Contains(out["error"].(string), "switched off") {
		t.Error(n, out)
	}
	if err := a.SetLocalAPI(APIChange{Send: ptr(true), Files: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if n, out := call("POST", tab+"/run", map[string]any{"command": "echo $((40+2))"}); n != 200 || out["output"] != "42" {
		t.Error(n, out)
	}
	n, out = call("GET", tab+"/output?lines=5", nil)
	if n != 200 || !strings.Contains(out["text"].(string), "42") {
		t.Error(n, out)
	}
	// Without a prompt on screen it waits for one, like after connecting to a slow device.
	x, err := a.tab(strings.TrimPrefix(tab, "/tabs/"))
	if err != nil {
		t.Fatal(err)
	}
	if n, out := call("POST", tab+"/send", map[string]any{"text": "sleep 2\r"}); n != 200 && n != 204 {
		t.Fatal(n, out)
	}
	for end := time.Now().Add(5 * time.Second); x.stream.Current() != "" && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if n, out := call("POST", tab+"/run", map[string]any{"command": "echo $((50+3))"}); n != 200 || out["output"] != "53" {
		t.Error(n, out)
	}
	next := out["next"].(string)
	if n, out := call("POST", tab+"/send", map[string]any{"text": "echo $((3*5))"}); n != 200 {
		t.Error(n, out)
	}
	w.wait("the output", func() bool {
		_, out := call("GET", tab+"/output?since="+next, nil)
		s, _ := out["text"].(string)
		return strings.Contains(s, "\n15") && !strings.Contains(s, "42")
	})
	// Answers to a question for a password stay out of the log.
	call("POST", tab+"/send", map[string]any{"text": "read -s -p 'Password: ' x"})
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(tab[6:]), "Password: ") })
	call("POST", tab+"/send", map[string]any{"text": "hunter2"})
	if log, _ := a.ActivityLog(2); len(log) != 2 || log[0].Result != "" || log[1].Result != "" || strings.Contains(fmt.Sprint(log), "hunter2") {
		t.Errorf("%+v", log)
	}
	if n, out := call("POST", "/tabs", map[string]any{"address": "local://x"}); n != 400 {
		t.Error(n, out)
	}
	if n, out := call("POST", tab+"/send", map[string]any{"txt": "x"}); n != 400 {
		t.Error("an unknown field is accepted", n, out)
	}
	if n, _ := call("DELETE", tab, nil); n != 200 {
		t.Error(n)
	}
	if n, _ := call("GET", tab+"/output", nil); n != 404 {
		t.Error(n)
	}
	// Production asks each time, whatever the token allows.
	if n, out := call("POST", "/tabs", map[string]any{"session": "live"}); n != 403 {
		t.Error(n, out)
	}
	w.says("confirm", true)
	n, out = call("POST", "/tabs", map[string]any{"session": "live"})
	if n != 200 {
		t.Fatal(n, out)
	}
	tab = "/tabs/" + out["id"].(string)
	before := len(w.questions())
	for range 2 {
		call("GET", tab+"/output", nil)
		call("POST", tab+"/send", map[string]any{"text": "true"})
	}
	if n := len(w.questions()) - before; n != 3 { // reading once, sending twice
		t.Errorf("asked %d times: %v", n, w.questions()[before:])
	}
	if !a.production(&model.Session{Host: "x", Production: true}) || a.production(&model.Session{Host: "10.0.0.1"}) {
		t.Error("production")
	}

	// Files, over a real server.
	far := sshd(t)
	far.Name = "files"
	a.SaveSession(far, Passwords{})
	if n, out = call("POST", "/tabs", map[string]any{"session": "files"}); n != 200 {
		t.Fatal(n, out)
	}
	from, to := filepath.Join(t.TempDir(), "a.txt"), t.TempDir()
	os.WriteFile(from, []byte("x"), 0o600)
	if n, out := call("POST", "/tabs/"+out["id"].(string)+"/upload", map[string]any{"files": []string{from}, "folder": to}); n != 200 {
		t.Error(n, out)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "a.txt")); string(b) != "x" {
		t.Error("the file did not arrive")
	}
	old := token
	if token, err = a.NewAPIToken(); err != nil {
		t.Fatal(err)
	}
	if n, _ := call("GET", "/", nil, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+old) }); n != 401 {
		t.Error("the old token still works", n)
	}
	// Switching quickly does not trip over the port that was just in use.
	// Programs that are started meanwhile hold it for a moment.
	busy, stop := context.WithCancel(t.Context())
	defer stop()
	for range 2 {
		go func() {
			for busy.Err() == nil {
				exec.Command("true").Run()
			}
		}()
	}
	for i := range 200 {
		if a.SetLocalAPI(APIChange{Files: ptr(i%2 == 0)}); a.links.api.problem != "" {
			t.Fatal(i, a.links.api.problem)
		}
	}
	stop()
	a.SetLocalAPI(APIChange{On: ptr(false)})
	for i := 0; ; i++ {
		c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			break
		}
		c.Close()
		if i == 40 {
			t.Fatal("it still listens")
		}
		time.Sleep(25 * time.Millisecond) // one of those programs may hold it still
	}
}

func TestRequestsKeepSecrets(t *testing.T) {
	t.Parallel()
	a, _ := open(t)
	for _, x := range []struct {
		r      model.Request
		secret bool
	}{
		{model.Request{Name: "bearer", Auth: "bearer"}, true},
		{model.Request{Name: "header", Headers: []model.Header{{Name: "X-Api-Key", Value: "1"}}}, true},
		{model.Request{Name: "typed hidden", Method: "POST", Body: `pin={{?!Pin}}`}, true},
		{model.Request{Name: "in the body", Method: "POST", Body: `{"token": "abc"}`}, true},
		{model.Request{Name: "in the address", URL: "/?api_key=abc"}, true},
		{model.Request{Name: "nothing", Headers: []model.Header{{Name: "Accept", Value: "text/plain"}}, Body: `{"port": 7}`}, false},
	} {
		if got := hasSecret(&x.r); got != x.secret {
			t.Errorf("%s: %v", x.r.Name, got)
		}
	}
	for _, tag := range []string{"{{password}}", "{{enable}}", "{{clipboard}}"} {
		for _, r := range []model.Request{{Method: "POST", URL: "https://x", Body: tag}, {URL: "https://x/" + tag}, {URL: "https://x", Headers: []model.Header{{Name: "X", Value: tag}}}} {
			if _, err := a.SaveRequest(r, nil); err == nil || !strings.Contains(err.Error(), "is not possible") {
				t.Errorf("%s in a web request: %v", tag, err)
			}
		}
	}
	a.vault.Remember(requestKey("r"), "token")
	_, err := a.send(&model.Request{ID: "r", Name: "r", Method: "GET", URL: "http://192.0.2.7/hook", Auth: "bearer"}, "")
	if err == nil || !strings.Contains(err.Error(), "readable through the network") {
		t.Errorf("a token is sent without encryption: %v", err)
	}
	a.admin = policy.Policy{Off: []string{"insecureProtocols"}}
	if _, err := a.send(&model.Request{Name: "r", Method: "GET", URL: "http://192.0.2.7/hook"}, ""); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Errorf("http is possible although protocols without encryption are off: %v", err)
	}
}

type heldInventory struct{ started, finish chan struct{} }

func (h heldInventory) Check(context.Context) (string, error) { return "", nil }
func (h heldInventory) Hosts(ctx context.Context, _ func(*automation.Host) bool) ([]automation.Host, error) {
	close(h.started)
	select {
	case <-h.finish:
		return []automation.Host{{ID: "one", Name: "old"}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestInventoryChangedDuringRefresh(t *testing.T) {
	a, _ := open(t)
	c := model.Connection{ID: "inventory", Kind: model.ConnTerraform, Fills: []model.Fill{{Folder: "Old"}}}
	if err := a.store.SaveConnection(c); err != nil {
		t.Fatal(err)
	}
	h := heldInventory{make(chan struct{}), make(chan struct{})}
	a.links.mu.Lock()
	a.links.open[c.ID] = &link{Connection: c, inventory: h}
	a.links.mu.Unlock()
	done := make(chan error, 1)
	go func() { _, err := a.Refresh(c.ID); done <- err }()
	select {
	case <-h.started:
	case err := <-done:
		t.Fatal("did not fetch", err)
	case <-time.After(5 * time.Second):
		t.Fatal("did not start")
	}
	if _, err := a.Refresh(c.ID); err == nil {
		t.Error("duplicate refresh")
	}
	c.Name = "new"
	if err := a.store.SaveConnection(c); err != nil {
		t.Fatal(err)
	}
	close(h.finish)
	if err := <-done; err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	if len(a.store.FoundAt()) != 0 {
		t.Fatal("published stale results")
	}
}

func TestLocalAddressValidation(t *testing.T) {
	for _, address := range []string{"x:0", "x:65536", "ssh://ops:secret@example.com", "router?token=secret", "ssh://user%3Asecret@host"} {
		if _, err := parseAddress(address); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("unsafe address validation: %v", err)
		}
	}
	if v, err := parseAddress("ops@[::1]:2222"); err != nil || v.Port != 2222 || v.Host != "::1" {
		t.Fatal(v, err)
	}
}

func TestAPIProductionScope(t *testing.T) {
	a, w := open(t)
	s, err := a.SaveSession(deviceTerminal(t), Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, s)
	tab, _ := a.tab(id)
	request := func(query string) *apiCall {
		r := httptest.NewRequest(http.MethodGet, "/output"+query, nil)
		r.SetPathValue("tab", id)
		return &apiCall{a: a, r: r}
	}
	for _, bad := range []string{"-1:0", "0:-1", "0:5garbage", "1", "1:1:2"} {
		if _, err := request("?since=" + bad).output(); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if _, err = request("").output(); err != nil {
		t.Fatal(err)
	}
	label := func(production bool) {
		s.Production = production
		if _, err := a.SaveSession(s, Passwords{}); err != nil {
			t.Fatal(err)
		}
	}
	label(true)
	w.says("confirm", false)
	if _, err = request("").output(); err != errRefused {
		t.Fatal("read after promotion", err)
	}
	if _, err = request("").close(); err != errRefused {
		t.Fatal("unapproved close", err)
	}
	if tab.info().State != "open" {
		t.Fatal("closed despite denial")
	}
	w.says("confirm", true)
	n := len(w.questions())
	for range 2 {
		if _, err = request("").output(); err != nil {
			t.Fatal(err)
		}
	}
	if len(w.questions()) != n+1 {
		t.Fatal("should ask exactly once for the production connection")
	}
	label(false)
	label(true)
	w.says("confirm", false)
	if _, err = request("").output(); err != errRefused {
		t.Fatal("reused stale approval", err)
	}
	c := request("")
	if _, _, err := c.tab(); err != nil {
		t.Fatal(err)
	}
	a.Disconnect(id)
	w.wait("disconnect", func() bool { return w.tabs[id].State == "closed" })
	if err = a.Start(id, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("new connection", func() bool { return w.tabs[id].State == "open" && w.tabs[id].Generation > c.gen })
	if a.closeTab(tab, &c.apiScope) {
		t.Fatal("stale close applied to replacement")
	}
	w.says("confirm", true)
	if _, err = request("").close(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.tab(id); err == nil {
		t.Fatal("approved close did not remove tab")
	}
}

func TestPlaybookProductionApproval(t *testing.T) {
	a, w := open(t)
	s := deviceTerminal(t)
	s.Name, s.Production = "switch", true
	if _, err := a.SaveSession(s, Passwords{}); err != nil {
		t.Fatal(err)
	}
	w.says("confirm", false)
	for _, dry := range []bool{true, false} {
		for _, target := range []automation.Known{{Name: "alias", Addr: s.Host}, {Name: "switch"}} {
			if err := a.authorizePlaybook(t.Context(), "check.yml", []automation.Known{target}, false, dry); err == nil {
				t.Fatal("ran without approval", dry)
			}
		}
		if err := a.authorizePlaybook(t.Context(), "check.yml", nil, true, dry); err == nil {
			t.Fatal("all hosts without approval")
		}
	}
	if prompts := w.questions(); len(prompts) != 6 || !strings.Contains(prompts[0], "override check mode") {
		t.Fatal(prompts)
	}
	if err := a.authorizePlaybook(t.Context(), "check.yml", []automation.Known{{Name: "test"}}, false, true); err != nil {
		t.Fatal(err)
	}
}
