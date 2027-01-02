package desktop

import (
	"image"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
)

// shows puts text in a terminal, and a prompt behind it.
func (p *person) shows(t *tab, text string) {
	t.vt.Write([]byte("\x1b[?1049l\x1b[2J\x1b[H" + strings.ReplaceAll(text, "\n", "\r\n")))
	t.selected, t.marks, t.as, t.away, t.settled = false, nil, nil, 0, true
	p.look()
	// A command that someone gives leaves a mark at its line.
	for y := range t.rows {
		if line := strings.TrimRight(t.rowsText(y, y+1), " \n"); y < t.vt.CursorPosition().Y {
			if _, command, ok := history.Given(line); ok && command != "" {
				t.submitted++
				prompt := strings.TrimSuffix(line, command)
				t.prompt = prompt
				at := t.arrive(t.placeNow(line), y)
				t.marks = append(t.marks, commandMark{t.lineOf(y), t.submitted, at, t.as, prompt, did(line, prompt)})
				t.prompt = ""
			}
		}
	}
}

func (p *person) terminal() *tab {
	s := p.launch(model.Session{Name: "here", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "sh"}}, false)
	p.wait("the shell", func() bool { return s.info.State == "open" && s.rows > 8 && strings.TrimSpace(s.all()) != "" })
	return s
}

// The menu knows what it is opened on, on any system.
func TestMenuFitsWhatIsPointedAt(t *testing.T) {
	p := sit(t)
	for _, x := range []model.Session{{Name: "core-sw1", Protocol: model.ProtoSSH, Host: "10.20.0.2"}, {Name: "db1", Protocol: model.ProtoSSH, Host: "db1.example.com"}} {
		if _, err := p.a.SaveSession(x, app.Passwords{}); err != nil {
			t.Fatal(err)
		}
	}
	p.look()
	s := p.terminal()
	const list = "CONTAINER ID   IMAGE     COMMAND   CREATED       STATUS       PORTS     NAMES\n"
	for _, tc := range []struct{ detected, screen, at, want string }{
		{"", "10.20.0.7 is up\nops@web:~$ ", "10.20.0.7", "Connect to 10.20.0.7"},
		{"", "10.20.0.2 is up\nops@web:~$ ", "10.20.0.2", "Open core-sw1 (10.20.0.2)"},
		{"", "10.20.0.7 is up\nPassword: ", "10.20.0.7", "Connect to 10.20.0.7"},
		{"", "see https://example.com/a(b)c, now\nops@web:~$ ", "example", "Open the link, Copy the link"},
		{"", "core-sw1.example.com  Gig 1/0/1  157  R S I\nops@web:~$ ", "core-sw1", "Open core-sw1 (core-sw1.example.com)"},
		{"", "db1.example.com ok\nops@web:~$ ", "db1", "Open db1 (db1.example.com)"},
		{"cisco-ios", "20  001a.2b3c.4d5e  DYNAMIC  Gi1/0/12\nsw1>", "001a", "Ayecom Technology Co., Ltd."},
		{"", "link/ether da:a1:19:3e:55:01\nops@web:~$ ", "da:a1", "Random or virtual address, no vendor"},
		// What has nothing to open gets no entries.
		{"", "some words that mean nothing 42 1.2.3\nops@web:~$ ", "words", ""},
		{"", "some words that mean nothing 42 1.2.3\nops@web:~$ ", "1.2.3", ""},
		{"", "nginx.service loaded failed\nops@web:~$ ", "nginx", ""},
		{"", "10.20.0.0/22 dev eth0\nops@web:~$ ", "10.20", ""},
		{"", "ops@web:~$ ps aux\nops   812  0.0  0.1  55180  5120 ?  S  10:00   0:00 vim\nops@web:~$ ", "vim", ""},
		{"", "ops@web:~$ git status -s\n M a.go\nops@web:~$ ", "a.go", ""},
		{"cisco-ios", "Gi1/0/12  desk  connected 20\nsw1#", "Gi1", ""},
	} {
		s.info.Detected = tc.detected
		p.shows(s, tc.screen)
		if got := p.offers(s, p.where(s, tc.at)); got != tc.want {
			t.Errorf("%s in %q\n offers %q\n not    %q", tc.at, tc.screen, got, tc.want)
		}
	}
	// What is selected counts as a whole, with a port as well.
	p.shows(s, "try host.example.com:2222 then\nops@web:~$ ")
	at := p.where(s, "host")
	s.from, s.to, s.selected = at, at.Add(image.Pt(len("host.example.com:2222")-1, 0)), true
	if got := p.offers(s, at); got != "Connect to host.example.com:2222" {
		t.Errorf("a selection offers %q", got)
	}
}

// Whatever the menu is opened on, it fits into a small window without
// scrolling, and so do the two that it leads to.
func TestMenuIsShort(t *testing.T) {
	p := sit(t)
	s := cluster(t, p)
	const small = 600
	check := func(what string) {
		t.Helper()
		s.menuAt = p.where(s, "web")
		p.terminalMenu(s)
		for _, next := range []string{"", "Save and compare", "More"} {
			if next != "" {
				p.terminalMenu(s)
				i := slices.IndexFunc(p.pop.items, func(e entry) bool { return e.name == next })
				if i < 0 {
					t.Fatalf("%s: there is no %s", what, next)
				}
				p.choose1(p.pop, i)
			}
			p.look()
			if p.pop == nil || p.pop.h > small {
				t.Errorf("%s: %q is %d high", what, next, p.pop.h)
			}
		}
		p.closePopover()
	}
	p.shows(s, "ops@node:~$ echo web\nweb\nops@node:~$ ")
	check("text")
	p.terminalMenu(s)
	if n := len(p.pop.items); n > 13 {
		t.Errorf("text has a menu with %d rows", n)
	}
	p.closePopover()
	p.shows(s, "ops@node:~$ kubectl get deploy -n shop\nNAME   READY   UP-TO-DATE   AVAILABLE   AGE\nweb    1/2     2            1           5m\nops@node:~$ ")
	check("a deployment")
	at := p.where(s, "web ")
	s.from, s.to, s.selected = at, at.Add(image.Pt(20, 0)), true
	check("a selected deployment")
}

// What has no use here is not in the way.
func TestMenuWithoutWhatCannotBeUsed(t *testing.T) {
	p := sit(t)
	s := p.terminal()
	p.shows(s, strings.Repeat(strings.Repeat("2001:0db8:1111:2222:3333:4444:5555:6666 ", s.cols/40)+"\n", s.rows-1)+"ops@web:~$ ")
	c := p.at(s, .1, .5)
	p.press(c.X, c.Y, pointer.ButtonSecondary, 0)
	p.look()
	for _, e := range p.pop.items {
		if e.off && e.note == "" && e.name != "Copy" && e.name != "Paste" && e.name != "Connect" {
			t.Errorf("%s is there and cannot be used", e.name)
		}
	}
	if !p.reads("Connect to 2001:db8:1111:2222:3333:4444:5555:6666") {
		x := s.spotAt(s.menuAt)
		t.Errorf("at %v of %d columns is %q in %q, %+v", s.menuAt, s.cols, x.word, x.line, p.pop.items[:5])
	}
	p.key(key.NameEscape, 0)
}

const clusterOfAll = `#!/bin/sh
echo "$*" >> "$(dirname "$0")/asked"
case "$*" in
*get-contexts*|*current-context*) echo lab ;;
*'{{range .items}}pod|'*) printf 'pod|toobig|Pending|0|""|""\nwaiting||0|0|"Unschedulable"|"0/1 nodes are available: 1 Insufficient memory."\n' ;;
*version*) echo '{"serverVersion": {"gitVersion": "v1.37.4"}}' ;;
*secrets*metadata.name=db-login*) printf 'Secret\tshop\tdb-login\t\t\t\t\t\n' ;;
*'get secret db-login'*) printf 'password|cEBzcw==\nca.pem|bGluZTEKbGluZTIK\nblob|AAEC\n' ;;
*deployments*metadata.name=web*) printf 'Deployment\tshop\tweb\t\tapp=web,\t\t\t\n' ;;
*metadata.name=toobig*) printf 'Pod\tshop\ttoobig\tc,\t\tPending\t\t\n' ;;
*metadata.name=db-0*) printf 'Pod\tshop\tdb-0\tc,\t\tRunning\t\t\n' ;;
*'get events'*) ;;
*'get pod'*default-container*) echo '|app' ;;
*replicasets*) cat "$(dirname "$0")/sets" ;;
*debug*) echo "debugging $*"; exec sh ;;
*exec*-it*) echo 'OCI runtime exec failed: exec: "sh": executable file not found in $PATH: unknown' >&2; exit 127 ;;
*exec*) exec sh -c 'for a; do last=$a; done; eval "$last"' sh "$@" ;;
esac
`

func cluster(t *testing.T, p *person) *tab {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in is a shell script")
	}
	tool := filepath.Join(t.TempDir(), "kubectl")
	os.WriteFile(tool, []byte(clusterOfAll), 0o755)
	if _, err := p.a.SaveConnection(model.Connection{Kind: model.ConnKubernetes, Name: "lab", Context: "lab", Tool: tool}, nil); err != nil {
		t.Fatal(err)
	}
	p.look()
	t.Cleanup(func() {
		if t.Failed() {
			b, _ := os.ReadFile(filepath.Join(filepath.Dir(tool), "asked"))
			t.Logf("kubectl was asked:\n%s", b)
		}
	})
	return p.terminal()
}

func (p *person) chooses(t *tab, at, name string) {
	p.t.Helper()
	for _, e := range p.pointedItems(t, p.where(t, at)) {
		if strings.HasPrefix(e.name, name) {
			e.run()
			return
		}
	}
	p.t.Fatalf("%s has no %q, only %s", at, name, p.offers(t, p.where(t, at)))
}

func TestKubernetesAnswers(t *testing.T) {
	p := sit(t)
	s := cluster(t, p)
	p.shows(s, "ops@node:~$ kubectl get all -n shop\nNAME     READY   STATUS    RESTARTS   AGE\ntoobig   0/1     Pending   0          5m\ndb-0     1/1     Running   0          5m\n\nNAME   READY   UP-TO-DATE   AVAILABLE   AGE\nweb    1/2     2            1           5m\n\nNAME       TYPE     DATA   AGE\ndb-login   Opaque   3      5m\n\nNAME   CLASS   HOSTS              ADDRESS   PORTS     AGE\nshop   nginx   shop.example.com             80, 443   5m\nops@node:~$ ")
	if got := p.offers(s, p.where(s, "web    1/2")); got != "Why web is not ready…, Shell in web, Follow the logs of web, Files of web, Logs before the crash of web, What changed last in web" {
		t.Errorf("a deployment offers %q", got)
	}
	if got := p.offers(s, p.where(s, "shop.example.com")); got != "Open https://shop.example.com" {
		t.Errorf("an ingress offers %q", got)
	}

	s.info.Session.Protocol, s.info.Session.ID = model.ProtoSSH, "" // as one that is not saved
	p.shows(s, "ops@node:~$ kubectl get cronjob -n data\nNAME     SCHEDULE    TIMEZONE   SUSPEND   ACTIVE   LAST SCHEDULE   AGE\nbackup   0 3 * * *   <none>     False     0        <none>          15s\ndb-login   Opaque   3      5m\nops@node:~$ ")
	if got := p.offers(s, p.where(s, "db-login")); got != "Show the values of db-login (off)" {
		t.Errorf("a secret offers %q", got)
	}
	s.info.Session.Protocol = model.ProtoLocal
	p.shows(s, "NAMESPACE   NAME   READY   UP-TO-DATE   AVAILABLE   AGE\nshop        web    2/2     2            2           5m\ntoobig   0/1     Pending   0          5m\ndb-login   Opaque   3      5m\nops@node:~$ ")

	p.chooses(s, "toobig", "Why toobig")
	p.wait("the reason", func() bool { return p.reads("Insufficient memory") && p.reads("Unschedulable") })
	p.key(key.NameEscape, 0)
	p.wait("the end of it", func() bool { return p.top() == nil })

	// A secret is in its window only, and there only when asked for.
	p.chooses(s, "db-login", "Show the values")
	p.wait("the keys", func() bool { return p.reads("password") && p.reads("ca.pem") })
	if p.reads("p@ss") || p.reads("line1") || !p.reads("No text, 3 B") {
		t.Errorf("it shows %s", p.all())
	}
	p.click("Show")
	p.wait("the value", func() bool { return p.reads("line1") })
	if p.reads("p@ss") {
		t.Error("the other one is shown as well")
	}
	p.click("Hide")
	p.wait("nothing", func() bool { return !p.reads("line1") })
	p.key(key.NameEscape, 0)
	p.wait("the end of it", func() bool { return p.top() == nil })
	if strings.Contains(s.all(), "line1") {
		t.Error("the terminal has it")
	}
}

// An image without a shell says so, and has a way around it in its place.
func TestShellBesideAnImageWithoutOne(t *testing.T) {
	p := sit(t)
	s := cluster(t, p)
	here, _ := os.Hostname()
	p.shows(s, "ops@"+here+":~$ kubectl get pods -n shop\ndb-0     1/1     Running   0          5m\nops@"+here+":~$ ")
	p.chooses(s, "db-0", "Shell in")
	p.wait("the reason", func() bool { return p.reads("This image has no shell") })
	v := p.current()
	p.click("Open one beside it…")
	p.wait("the question", func() bool { return p.reads("temporary container") })
	p.click("Open")
	p.wait("the shell", func() bool {
		w := p.current()
		return w != v && w.info.State == "open" && strings.Contains(w.all(), "debugging")
	})
	w := p.current()
	got := strings.Join(strings.Fields(w.all()), " ")
	for _, want := range []string{"-n shop", "pod/db-0", "--image=busybox:stable", "--target=app", "--profile=general"} {
		if !strings.Contains(got, want) {
			t.Errorf("without %s: %s", want, got)
		}
	}
	if p.tabs[v.info.ID] != nil {
		t.Error("the tile that failed is still there")
	}
	if !w.online() {
		t.Error("nothing can be typed in it")
	}
}
