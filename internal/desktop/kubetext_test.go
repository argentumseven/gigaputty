package desktop

import (
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/model"
)

const podList = `NAME                     READY   STATUS             RESTARTS      AGE
db-0                     2/2     Running            0             5m
web-79bdcc98f5-5zvng     1/1     Running            0             5m
web-79bdcc98f5-8s6gg     1/1     Running            2 (3m ago)    5m
toobig                   0/1     Pending            0             5m

NAME   TYPE        CLUSTER-IP     EXTERNAL-IP   PORT(S)   AGE
web    ClusterIP   10.43.181.80   <none>        80/TCP    5m
NAME     STATUS   ROLES           AGE   VERSION
node-2   Ready    control-plane   5m    v1.37.4+k3s1

NAME   READY   AGE
db     2/2     5m
`

// where is the place of a text in a terminal, the last one from below.
func (p *person) where(t *tab, text string) image.Point {
	p.t.Helper()
	for y := t.rows - 1; y >= -t.vt.ScrollbackLen(); y-- {
		if x := strings.Index(t.rowsText(y, y+1), text); x >= 0 {
			return image.Pt(x, y)
		}
	}
	p.t.Fatalf("%q is not in\n%s", text, t.all())
	return image.Point{}
}

func (p *person) offers(t *tab, at image.Point) string {
	var out []string
	for _, e := range p.pointedItems(t, at) {
		out = append(out, firstIf(e.kind == 'h', "# ", "")+e.name+firstIf(e.off, " (off)", ""))
	}
	return strings.Join(out, ", ")
}

// Someone lists pods in a terminal and goes on from there.
func TestKubernetesFromOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	p := sit(t)
	dir := t.TempDir()
	tool, list := filepath.Join(dir, "kubectl"), filepath.Join(dir, "list")
	os.WriteFile(list, []byte(podList), 0o600)
	os.WriteFile(tool, []byte(`#!/bin/sh
case "$*" in
*get-contexts*|*current-context*) echo lab ;;
*version*) echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
*metadata.name=web-79bdcc98f5-8s6gg*) printf 'Pod\tshop\tweb-79bdcc98f5-8s6gg\tc,\t\tRunning\t\t\n' ;;
*metadata.name=web-79bdcc98f5-5zvng*) printf 'Pod\tshop\tweb-79bdcc98f5-5zvng\tc,\t\tRunning\t\t\n' ;;
*--watch*) echo 'ADDED|web-79bdcc98f5-8s6gg|Running||c,|c=0=running,'; exec sleep 60 ;;
*logs*--follow*) echo '2027-01-01T10:00:00Z hello log'; exec sleep 60 ;;
esac
`), 0o755)
	if _, err := p.a.SaveConnection(model.Connection{Kind: model.ConnKubernetes, Name: "lab", Context: "lab", Tool: tool}, nil); err != nil {
		t.Fatal(err)
	}
	p.look()
	s := p.launch(model.Session{Name: "here", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
	p.wait("the shell", func() bool { return s.info.State == "open" })
	p.a.Input(s.info.ID, "cat "+list+"\r")
	p.wait("the list", func() bool { return strings.Contains(s.all(), "db     2/2     5m") })
	// The plain sh of a test has a prompt that is none of a user.
	restart := ""
	check := func() {
		t.Helper()
		for text, want := range map[string]string{
			"db-0":                 "Shell in db-0, Follow the logs of db-0, Files of db-0",
			"web-79bdcc98f5-8s6gg": "Shell in web-79bdcc98f5-8s6gg, Follow the logs of web-79bdcc98f5-8s6gg, Files of web-79bdcc98f5-8s6gg, Logs before the crash of web-79bdcc98f5-8s6gg",
			"toobig":               "Why toobig is not ready…, Follow the logs of toobig",
			"ClusterIP":            "Open port 80 of web",
			"db     2/2":           "Shell in db, Follow the logs of db, Files of db, What changed last in db" + restart,
			"node-2":               "Connect to node-2",
			"NAME   TYPE":          "",
			"cat ":                 "",
		} {
			if got := p.offers(s, p.where(s, text)); got != want {
				t.Errorf("%s offers %q, not %q", text, got, want)
			}
		}
	}
	check()
	s.from, s.to, s.selected = p.where(s, "db-0"), p.where(s, "web-79bdcc98f5-8s6gg").Add(image.Pt(5, 0)), true
	if got := p.offers(s, p.where(s, "web-79bdcc98f5-5zvng")); got != "Shells in 3 pods, Follow the logs of 3 pods" {
		t.Errorf("three lines offer %q", got)
	}
	if got := p.offers(s, p.where(s, "toobig")); got != "Why toobig is not ready…, Follow the logs of toobig" {
		t.Errorf("a line beside the selection offers %q", got)
	}
	s.from, s.to = p.where(s, "web-79bdcc98f5-5zvng"), p.where(s, "web-79bdcc98f5-8s6gg").Add(image.Pt(5, 0))
	at := s.from
	before := len(p.tabs)
	for _, e := range p.pointedItems(s, at) {
		if strings.HasPrefix(e.name, "Follow") {
			e.run()
		}
	}
	p.wait("a tile for each", func() bool { return len(p.tabs) == before+2 })
	s.selected = false
	p.wait("the log", func() bool { v := p.current(); return v != s && strings.Contains(v.all(), "hello log") })
	v := p.current()
	if v.info.Session.Kube.Namespace != "shop" || v.info.Session.Kube.Context != "lab" {
		t.Errorf("%+v", v.info.Session.Kube)
	}
	// It is this log already.
	if got := p.offers(v, p.where(v, "hello log")); got != "Shell in web-79bdcc98f5-8s6gg, Files of web-79bdcc98f5-8s6gg, Logs before the crash of web-79bdcc98f5-8s6gg" {
		t.Errorf("a line of the log offers %q", got)
	}
	// The tiles are narrower now, so that lines go over two rows.
	p.look()
	check()

	// A name that only stands there opens nothing.
	p.a.Input(s.info.ID, "echo web-79bdcc98f5-zzzzz  1/1  Running  0  5m\r")
	p.wait("the line", func() bool { return strings.Contains(s.all(), "\nweb-79bdcc98f5-zzzzz") })
	before = len(p.tabs)
	p.pointedItems(s, p.where(s, "web-79bdcc98f5-zzzzz"))[0].run()
	p.wait("the refusal", func() bool { return p.reads("cluster has no pod web-79bdcc98f5-zzzzz") })
	if len(p.tabs) != before {
		t.Error("it opened something")
	}

	s.info.Session.Protocol, s.info.Session.ID = model.ProtoSSH, ""
	if got := p.offers(s, p.where(s, "toobig")); got != "Open toobig in a new tile (off)" {
		t.Errorf("without a saved session %q", got)
	}
	s.info.Session.Protocol = model.ProtoTelnet
	if got := p.offers(s, p.where(s, "toobig")); got != "" {
		t.Errorf("over telnet %q", got)
	}
}

// With the mouse, on a screen that is full of them or has none.
func TestKubernetesMenuWithTheMouse(t *testing.T) {
	p := sit(t)
	s := p.launch(model.Session{Name: "here", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
	p.wait("the shell", func() bool { return s.info.State == "open" && s.rows > 3 })
	s.vt.Write([]byte("\x1b[2J\x1b[H" + strings.Repeat("total 4 drwxr-xr-x 2 root root\r\n", 99)))
	at := p.at(s, .3, .5)
	p.press(at.X, at.Y, pointer.ButtonSecondary, 0)
	p.look()
	if !p.reads("Save and compare") || p.reads("Shell in") || p.reads("Follow the logs") {
		t.Errorf("the menu on other text has %s", p.all())
	}
	p.key(key.NameEscape, 0)
	s.vt.Write([]byte(strings.Repeat("db-0   2/2   Running   0   5m\r\n", 99)))
	p.look()
	p.press(at.X, at.Y, pointer.ButtonSecondary, 0)
	p.look()
	if !p.reads("Shell in db-0") || !p.reads("Follow the logs of db-0") {
		t.Errorf("the menu on a pod has %s", p.all())
	}
}

func TestKubeCommandOfWatch(t *testing.T) {
	p := sit(t)
	s := p.launch(model.Session{Name: "here", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
	p.wait("the shell", func() bool { return s.info.State == "open" && s.rows > 3 })
	s.vt.Write([]byte("\x1b[?1049h\x1b[H\x1b[2JEvery 2.0s: kubectl get deploy -n shop   node-1: Fri\r\n\r\nweb    2/2     2   2   5m\r\n"))
	x := s.kubeText(image.Pt(1, 2))
	if !strings.HasPrefix(x.Command, "kubectl get deploy -n shop") || len(x.Things) != 1 || x.Things[0].Name != "web" {
		t.Errorf("%+v", x)
	}
}
