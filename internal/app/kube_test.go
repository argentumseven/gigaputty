package app

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestCheckKube(t *testing.T) {
	for _, tc := range []struct {
		c  model.Connection
		ok bool
	}{
		{model.Connection{On: "a-server"}, true},
		{model.Connection{}, false}, // the current cluster of this computer changes
		{model.Connection{On: onWSL}, false},
		{model.Connection{Context: "prod"}, true},
	} {
		if err := checkKube(&tc.c); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.c, err)
		}
	}
}

func TestKubeCommandsTakeNoOptions(t *testing.T) {
	good := model.KubeOptions{Namespace: "shop", Workload: "deployment/web"}
	if got, err := kubeExec(&good, "-it"); err != nil || strings.Join(got, " ") != "exec -it -n shop deployment/web -- sh -c" {
		t.Errorf("%q, %v", got, err)
	}
	for _, change := range []func(*model.KubeOptions){
		func(k *model.KubeOptions) { k.Namespace = "--kubeconfig=x" },
		func(k *model.KubeOptions) { k.Workload = "deployment/-x" },
		func(k *model.KubeOptions) { k.Workload = "web" },
	} {
		k := good
		change(&k)
		if got, err := kubeExec(&k); err == nil {
			t.Errorf("%q", got)
		}
	}
}

func TestAPod(t *testing.T) {
	list := []automation.Pod{{Name: "a", Ready: "0/1", Status: "CrashLoopBackOff"}, {Name: "b", Ready: "1/2", Status: "Running"}, {Name: "c", Ready: "2/2", Status: "Running"}}
	for n, want := range []string{"", "a", "b", "c"} {
		if got := aPod(list[:n]); got != want {
			t.Errorf("of %d pods %q", n, got)
		}
	}
}

// A cluster behind a server that runs kubectl and allows few things at once.
func TestKubernetesOverSSH(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	t.Parallel()
	a, w := open(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "inside") }))
	defer web.Close()
	host, port, _ := net.SplitHostPort(web.Listener.Addr().String())
	log := filepath.Join(t.TempDir(), "asked")
	bin := tools(t, map[string]string{"kubectl": `echo "$*" >> ` + log + `
for last; do :; done
case "$*" in
*current-context*) echo lab ;;
*version*) echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
*get*deployments,*) printf 'Deployment\tshop\tweb\tnginx,log,\tapp=web,\t\t\t\nPod\tshop\tlone\tc,\t\tRunning\t\t\n' ;;
*get*services*) printf 'web\t` + host + `\t` + port + `/TCP/http,\tapp=web,\nheadless\tNone\t` + port + `/TCP/,\tapp=web,\n' ;;
*--watch*) echo 'ADDED|web-1-aa|Running||nginx,log,|nginx=0=running,log=0=running,'; exec sleep 60 ;;
*lastState*) [ -e ` + log + `.calm ] || echo 'web-1-zz|log|3|before|137|2027-01-01T10:00:00Z|OOMKilled' ;;
*"get pods"*) printf 'NAME       READY   STATUS    RESTARTS   AGE   IP    NODE\nweb-1-zz   0/2     Error     3          1m    x     n1\nweb-1-aa   2/2     Running   0          1m    x     n1\n' ;;
*logs*--follow*) printf '2027-01-01T10:00:00Z hello \033]0;evil\007\033[6nlog\n'; exec sleep 60 ;;
*port-forward*) echo "Forwarding from 127.0.0.1:` + port + ` -> 80"; exec sleep 60 ;;
*logs*--previous*) printf 'last words of \033]0;evil\007%s\n' "$*" ;;
*exec*) exec sh -c "$last" ;;
*) echo "what is $*" >&2; exit 1 ;;
esac`})
	s := sshd(t, "MaxSessions 3")
	s.Production = true
	far, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := a.SaveConnection(model.Connection{Kind: model.ConnKubernetes, Name: "Lab", On: far.ID, Tool: bin + "/kubectl"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := a.Refresh(c.ID); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	found := map[string]model.Session{}
	for _, s := range a.State().Sessions {
		if s.Source == c.ID {
			found[s.Name] = s
		}
	}
	x := found["web"]
	if x.Folder != "Lab/shop" || x.Protocol != model.ProtoKube || x.Kube.Context != "lab" || x.Kube.Workload != "deployment/web" || x.Kube.Selector != "app=web" {
		t.Errorf("%+v", x)
	}
	if !x.Production || !found["lone"].Production {
		t.Error("a cluster behind a production server is not marked")
	}
	if v := a.Automation().Connections; v[0].Counts[0] != 2 {
		t.Errorf("the folder has %v sessions", v[0].Counts)
	}
	asked := func() string { b, _ := os.ReadFile(log); return string(b) }

	// More terminals than the server allows on one connection.
	var ids []string
	for i := range 5 {
		id := connect(t, a, w, x)
		ids = append(ids, id)
		a.Input(id, fmt.Sprintf("echo shell $((%d+100))\r", i))
		w.wait("a shell", func() bool { return strings.Contains(w.text(id), fmt.Sprintf("shell %d", i+100)) })
	}
	if !strings.Contains(asked(), "--context=lab exec -it -n shop pod/web-1-aa -- sh -c ") {
		t.Errorf("the shell is not in the pod that runs:\n%s", asked())
	}
	a.CloseTab(ids[0])
	w.wait("the end of what it left in the pod", func() bool { return strings.Count(asked(), "kill -HUP") == 1 })
	a.Input(ids[1], "echo still $((1+1))\r")
	w.wait("the others", func() bool { return strings.Contains(w.text(ids[1]), "still 2") })

	view := func(show, workload string) model.Session {
		v := x
		v.ID, v.Source, v.Kube.Show, v.Kube.Workload = "", "", show, workload
		v.Kube.Port = 80
		return v
	}
	logs := connect(t, a, w, view("logs", "deployment/web"))
	w.wait("the log", func() bool { return strings.Contains(w.text(logs), "hello log\r\n") })
	if s := w.text(logs); strings.Contains(s, "evil") || strings.Contains(s, "\x1b[6n") || !strings.Contains(s, "maa\x1b[0m hello") {
		t.Errorf("the log is %q", s)
	}

	for _, name := range []string{"web", "headless"} {
		v := view("port", "service/"+name)
		v.Kube.Port = web.Listener.Addr().(*net.TCPAddr).Port
		id := connect(t, a, w, v)
		w.wait("the address", func() bool { return strings.Contains(w.text(id), "ends with this tab") })
		at, _, _ := strings.Cut(w.text(id), "\r\n")
		r, err := (&http.Client{Timeout: 5 * time.Second}).Get(at)
		if err != nil {
			t.Fatal(name, err)
		}
		b, _ := io.ReadAll(r.Body)
		r.Body.Close()
		if string(b) != "inside" {
			t.Errorf("%s: %q", name, b)
		}
		if helped := strings.Contains(asked(), "port-forward"); helped != (name == "headless") {
			t.Errorf("%s: with the help of kubectl: %v", name, helped)
		}
		a.CloseTab(id)
		if c, err := net.Dial("tcp", strings.TrimPrefix(at, "http://")); err == nil {
			c.Close()
			t.Errorf("%s: the port is open without its tab", name)
		}
	}

	crash := view("crash", "deployment/web")
	if yes, err := a.KubeCrashed(crash.Kube); err != nil || !yes {
		t.Error("it knows of no crash", err)
	}
	shows := func(parts ...string) {
		t.Helper()
		info, err := a.NewTab("", &crash)
		if err != nil {
			t.Fatal(err)
		}
		a.Start(info.ID, 100, 30)
		w.wait("the end of it", func() bool { return w.tabs[info.ID].State == "closed" })
		for _, s := range parts {
			if !strings.Contains(w.text(info.ID), s) {
				t.Errorf("%q does not say %q", w.text(info.ID), s)
			}
		}
	}
	shows("last words of ", " logs --tail=5000 -n shop web-1-zz -c log --previous", "web-1-zz, container log, ended with 137 (OOMKilled)", "started again 3 times")
	os.WriteFile(log+".calm", nil, 0o600)
	if yes, err := a.KubeCrashed(crash.Kube); err != nil || yes {
		t.Error("it knows of a crash", err)
	}
	shows("None of its pods has crashed")
}

// From the output of a terminal to what it names, which has to exist.
func TestKubeTargets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	t.Parallel()
	a, w := open(t)
	log := filepath.Join(t.TempDir(), "asked")
	row := func(kind, space, name string) string {
		return `printf '` + kind + `\t` + space + `\t` + name + `\tc,\tapp=web,\t\t\t\n'`
	}
	bin := tools(t, map[string]string{"kubectl": `echo "$*" >> ` + log + `
case "$*" in
*current-context*) echo lab ;;
*metadata.name=web-79bdcc98f5-8s6gg*) ` + row("Pod", "shop", "web-79bdcc98f5-8s6gg") + ` ;;
*"get nodes"*metadata.name=node-2*) echo 10.0.0.2 ;;
*metadata.name=db-0*) ` + row("Pod", "data", "db-0") + ` ;;
*deployments*metadata.name=web*) ` + row("Deployment", "shop", "web") + ` ;;
*"get pods"*--selector=app=web*) printf 'NAME                   READY   STATUS\nweb-79bdcc98f5-8s6gg   1/1     Running\n' ;;
esac`})
	s := sshd(t)
	s.Production = true
	far, err := a.SaveSession(s, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveConnection(model.Connection{Kind: model.ConnKubernetes, Name: "Lab", On: far.ID, Tool: bin + "/kubectl", Context: "another"}, nil); err != nil {
		t.Fatal(err)
	}
	tab := connect(t, a, w, far)
	here, _ := os.Hostname()
	web, db := automation.KubeThing{Kind: "pod", Name: "web-79bdcc98f5-8s6gg"}, automation.KubeThing{Kind: "pod", Name: "db-0"}
	find := func(tab, command string, things ...automation.KubeThing) (KubeTargets, error) {
		return a.KubeTargets(tab, KubeText{Command: command, Things: things})
	}
	got, err := find(tab, far.Username+"@"+here+":~$ kgp", web, db)
	if err != nil || len(got.Sessions) != 2 || got.Doubt != "" {
		t.Fatalf("%+v, %v", got, err)
	}
	x := got.Sessions[0]
	if x.Name != web.Name || !x.Production || x.ID != "" || x.Kube != (model.KubeOptions{On: far.ID, Tool: bin + "/kubectl", Context: "lab", Namespace: "shop", Workload: "pod/" + web.Name, Selector: "app=web"}) {
		t.Errorf("%+v", x)
	}
	// Typed is a kubectl that is not there for a command without a terminal.
	if got, err := find(tab, "admin@"+here+":~$ microk8s kubectl get pods", web); err != nil || got.Sessions[0].Kube.Tool != bin+"/kubectl" {
		t.Errorf("%+v, %v", got, err)
	}
	// The address of a node comes from the cluster, and it is signed in to as
	// to the server.
	node := automation.KubeThing{Kind: "node", Name: "node-2"}
	if got, err := find(tab, "", node); err != nil || got.Sessions[0].Host != "10.0.0.2" || got.Sessions[0].Username != far.Username || got.Sessions[0].Protocol != model.ProtoSSH || !got.Sessions[0].Production || got.Sessions[0].ID != "" {
		t.Errorf("%+v, %v", got, err)
	}
	known, err := a.SaveSession(model.Session{Name: "second", Protocol: model.ProtoSSH, Host: "10.0.0.2", Username: "me"}, Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := find(tab, "", node); err != nil || got.Sessions[0].ID != known.ID {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := find(tab, "", automation.KubeThing{Kind: "node", Name: "node-3"}); err == nil || !strings.Contains(err.Error(), "no node node-3") {
		t.Error(err)
	}
	// Someone went on to another computer in the terminal. A name that only one
	// pod can have is proof enough, db-0 is none.
	if got, err := find(tab, "root@elsewhere:~# kgp", web); err != nil || got.Doubt != "" {
		t.Errorf("%+v, %v", got, err)
	}
	if got, err := find(tab, "root@elsewhere:~# kgp", db); err != nil || !strings.Contains(got.Doubt, "comes from elsewhere") {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := find(tab, "root@elsewhere:~# kgp", automation.KubeThing{Kind: "pod", Name: "gone"}); err == nil || !strings.Contains(err.Error(), "comes from elsewhere") || !strings.Contains(err.Error(), "no pod gone") {
		t.Error(err)
	}
	// An output can show any command. What would run something else is refused.
	os.Remove(log)
	for _, c := range []string{"$ kubectl --kubeconfig=/tmp/evil get pods", "$ KUBECONFIG=/tmp/evil kubectl get pods", "$ kubectl --server=https://evil get pods"} {
		if _, err := find(tab, c, web); err == nil || !strings.Contains(err.Error(), "access of its own") {
			t.Errorf("%s: %v", c, err)
		}
	}
	if b, _ := os.ReadFile(log); len(b) != 0 {
		t.Errorf("asked %s", b)
	}
	// Root needs a password here, and nobody can type it.
	os.WriteFile(filepath.Join(bin, "sudo"), []byte("#!/bin/sh\necho 'sudo: a password is required' >&2\nexit 1\n"), 0o755)
	alone, err := a.SaveSession(sshd(t, "SetEnv PATH="+bin+":"+os.Getenv("PATH")), Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	second := connect(t, a, w, alone)
	if _, err := find(second, far.Username+"@"+here+":~$ sudo kubectl get pods", web); !automation.KubeClosed(err) {
		t.Errorf("%v", err)
	}
	got, err = a.KubeTargets(second, KubeText{Command: "$ kubectl get pods", Things: []automation.KubeThing{db}, Set: true})
	if err != nil || !strings.Contains(got.Doubt, "set by hand") {
		t.Errorf("%+v, %v", got, err)
	}
	// From a line of a log to the pod that wrote it.
	of, err := find(tab, "", automation.KubeThing{Kind: "deployment", Name: "web"})
	if err != nil {
		t.Fatal(err)
	}
	v := of.Sessions[0]
	v.Kube.Show = "crash" // a view that needs no cluster
	info, err := a.NewTab("", &v)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := find(info.ID, "", automation.KubeThing{Kind: "pod", Name: "8s6gg", End: true}); err != nil || got.Sessions[0].Kube.Workload != "pod/"+web.Name || got.Sessions[0].Kube.Namespace != "shop" || got.Sessions[0].Kube.Show != "" {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := find(info.ID, "", automation.KubeThing{Kind: "pod", Name: "zzzzz", End: true}); err == nil {
		t.Error("a pod that is not there")
	}
}

func TestKubeFromText(t *testing.T) {
	local := func(c string) model.Session {
		return model.Session{Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: c}}
	}
	for _, tc := range []struct {
		s         model.Session
		temporary bool
		ok        bool
	}{
		{s: model.Session{ID: "a", Protocol: model.ProtoSSH}, ok: true}, {s: model.Session{ID: "a"}, ok: true}, {s: model.Session{Protocol: model.ProtoKube}, ok: true},
		{s: model.Session{Protocol: model.ProtoSSH}}, {s: model.Session{ID: "a", Protocol: model.ProtoSSH}, temporary: true}, {s: model.Session{ID: "a", Protocol: model.ProtoTelnet}},
		{s: local(""), ok: true}, {s: local("/bin/bash"), ok: true}, {s: local(`C:\Windows\System32\wsl.exe`), ok: true}, {s: local(`C:\Program Files\PowerShell\7\pwsh.exe`), ok: true},
		{s: local("aws")}, // a shell on another computer
		{s: local("ssh")},
	} {
		if err := KubeFromText(&tc.s, tc.temporary); (err == nil) != tc.ok {
			t.Errorf("%+v: %v", tc.s, err)
		}
	}
}

// The program runs here, so that a policy against local programs counts.
func TestKubePolicy(t *testing.T) {
	a, _ := open(t)
	here, far := model.Session{Protocol: model.ProtoKube}, model.Session{Protocol: model.ProtoKube, Kube: model.KubeOptions{On: "server"}}
	if err := a.mayConnect(&here); err != nil {
		t.Error(err)
	}
	a.admin.Off = []string{"localShells"}
	if a.mayConnect(&here) == nil || a.mayConnect(&far) != nil {
		t.Error("local programs are off")
	}
	a.admin.Off = []string{"automation"}
	if a.mayConnect(&here) == nil || a.mayConnect(&far) == nil {
		t.Error("automation is off")
	}
}
