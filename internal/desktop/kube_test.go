package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/model"
)

// From an empty window to the log of a pod, with a stand-in for kubectl.
func TestKubernetesByHand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	p := sit(t)
	tool := filepath.Join(t.TempDir(), "kubectl")
	os.WriteFile(tool, []byte(`#!/bin/sh
case "$*" in
*get-contexts*) printf 'lab\nprod\n' ;;
*version*) echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
*get*deployments,*) printf 'Deployment\tshop\tweb\tnginx,log,\tapp=web,\t\t\t\n' ;;
*get*services*) printf 'web\t10.0.0.1\t80/TCP/http,\tapp=web,\n' ;;
*--watch*) echo 'ADDED|web-1-aa|Running||nginx,log,|nginx=0=running,log=0=running,'; exec sleep 60 ;;
*lastState*) [ -e "$0.calm" ] || echo 'web-1-zz|nginx|3|before|1|2027-01-01T10:00:00Z|Error' ;;
*"get pods"*) printf 'NAME       READY   STATUS             RESTARTS   AGE\nweb-1-aa   2/2     Running            0          1m\nweb-1-zz   0/2     CrashLoopBackOff   3          1m\n' ;;
*logs*--follow*) echo '2027-01-01T10:00:00Z hello log'; exec sleep 60 ;;
*logs*--previous*) echo "last words of web-1-zz" ;;
esac
`), 0o755)
	p.automation("")
	p.wait("the kinds of connections", func() bool { return p.sees("Kubernetes") })
	p.click("Kubernetes")
	p.fill("Program", tool)
	p.click("Choose…")
	p.wait("the clusters", func() bool { return p.sees("prod") })
	p.click("prod")
	connect := func() bool { // the last one on screen, not the one of the window behind
		for i := len(p.words) - 1; i >= 0; i-- {
			if w := p.words[i]; w.s == "Connect" {
				p.press(w.at.Min.X+2, w.at.Min.Y+2, pointer.ButtonPrimary, 0)
				return true
			}
		}
		return false
	}
	if !connect() {
		t.Fatal("there is no way to save it")
	}
	p.wait("the workload", func() bool { return len(p.state.Sessions) == 1 })
	c := p.state.Sessions[0]
	if c.Kube.Context != "prod" || c.Folder != "Kubernetes/shop" {
		t.Errorf("%+v", c)
	}
	p.key("⎋", 0)
	p.look()

	menu := func() { p.sessionMenu([]model.Session{c}); p.look() }
	menu()
	for _, s := range []string{"Follow the logs", "Logs before the crash", "Open a port…"} {
		p.expect(s)
	}
	if p.sees("Login…") {
		t.Error("offers a login that kubectl does not take")
	}
	p.click("Follow the logs")
	p.wait("the log", func() bool { v := p.current(); return v != nil && strings.Contains(v.all(), "aa hello log") })
	v := p.current()
	if v.online() {
		t.Error("a log takes input")
	}
	if len(p.loose()) != 0 {
		t.Error("what the list shows already is there again as not saved")
	}

	menu()
	p.click("Logs before the crash")
	p.wait("how it ended", func() bool {
		v := p.current()
		return v != nil && strings.Contains(v.all(), "last words of web-1-zz") && strings.Contains(v.all(), "ended with 1 (Error)")
	})
	if v := p.current(); v.info.State != "closed" || p.reads("Offline since") {
		t.Error("a log that is complete is shown as a lost connection")
	}
	os.WriteFile(tool+".calm", nil, 0o600)
	tabs := len(p.tabs)
	menu()
	p.click("Logs before the crash")
	p.wait("that there is none", func() bool { return p.reads("None of its pods has crashed") })
	if len(p.tabs) != tabs {
		t.Error("an empty tab for a workload that is well")
	}

	menu()
	p.click("Open a port…")
	p.wait("the services", func() bool { return p.sees("web:80, http") })
	p.key("⎋", 0)
}

func TestKubernetesIsFoundNotTyped(t *testing.T) {
	p := sit(t)
	if slices.ContainsFunc(p.protocolsFor("ssh"), func(o option) bool { return o.value == model.ProtoKube }) {
		t.Error("a new session offers to type in a workload")
	}
	if protocolName(model.ProtoKube) != "Kubernetes" {
		t.Error("it has no name")
	}
}
