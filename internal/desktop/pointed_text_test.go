package desktop

import (
	"fmt"
	"image"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/sshdtest"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func (p *person) selects(t *tab, from, to string) image.Point {
	p.t.Helper()
	a, b := p.where(t, from), p.where(t, to)
	t.from, t.to, t.selected = a, b.Add(image.Pt(len(to)-1, 0)), true
	return a
}

func TestMenuReadsText(t *testing.T) {
	p := sit(t)
	s := p.terminal()
	const end = "\nops@web:~$ "
	// Files and ports need a connection that has them, and the account that signed in.
	s.info.Files = true
	for _, tc := range []struct{ protocol, user, host, screen, at, want string }{
		{model.ProtoKube, "", "", "/etc # ls\na.conf  b.conf\n/etc # ", "b.conf", "Download b.conf, Show b.conf in Files"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ ls\na.conf  b.conf" + end, "b.conf", "Download b.conf, Show b.conf in Files"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ ls\na.conf  b.conf\nops@web:~$ cd /tmp\nops@web:/tmp$ ", "b.conf", "Download b.conf, Show b.conf in Files"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ cd /etc && ls\na.conf  b.conf\nops@web:/etc$ ", "b.conf", "Download b.conf, Show b.conf in Files"},
		{model.ProtoSSH, "ops", "web", "root@web:/etc# ls\na.conf  b.conf\nroot@web:/etc# ", "b.conf", "Download b.conf, Show b.conf in Files"},
		{model.ProtoSSH, "ops", "web", "root@web:~# ls\na.conf  b.conf\nroot@web:~# ", "b.conf", ""},       // the home of root is another one
		{model.ProtoSSH, "ops", "web", "[ops@web etc]$ ls\na.conf  b.conf\n[ops@web etc]$ ", "b.conf", ""}, // which etc?
		{model.ProtoSSH, "ops", "web", "ops@web:~$ docker exec -it db sh\n/etc # ls\na.conf  b.conf\n/etc # ", "b.conf", ""},
		{model.ProtoSSH, "ops", "web", "see /var/log/nginx/error.log" + end, "/var", "Download error.log, Show error.log in Files"},
		{model.ProtoSSH, "ops", "web", "sw1#show run\nboot system /sup/cat9k/x.bin\nsw1#", "/sup", ""},

		{model.ProtoSSH, "ops", "web", "ops@web:~$ ss -tln\nLISTEN 0 4096 127.0.0.1:5432 0.0.0.0:*" + end, "5432", "Tunnel to port 5432"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ ss -tln\nLISTEN 0 4096 *:8080 *:*" + end, "8080", "Open port 8080 in the browser"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ ss -tln\nLISTEN 0 4096 192.0.2.4:8443 *:*" + end, "LISTEN", "Open 192.0.2.4:8443 in the browser"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ docker ps\n" + running + end, "nginx", "Shell in web-1, Follow the logs of web-1, Open port 8080 in the browser"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ docker ps -a\n" + ended + end, "busybox", "Follow the logs of job"},
		{model.ProtoSSH, "ops", "web", "ops@web:~$ ssh db1\nops@db1:~$ docker ps\n" + running + "\nops@db1:~$ ", "nginx", ""}, // another machine has it
		{model.ProtoSSH, "ops", "web", "amy@web:~$ docker ps\n" + running + "\namy@web:~$ ", "nginx", "Open port 8080 in the browser"},
		{model.ProtoTelnet, "ops", "web", "ops@web:~$ docker ps\n" + running + end, "nginx", ""},
	} {
		s.info.Session.Protocol, s.home = tc.protocol, shellPlace{user: tc.user, host: tc.host}
		p.shows(s, tc.screen)
		if got := p.offers(s, p.where(s, tc.at)); got != tc.want {
			t.Errorf("%s in %q\n offers %q\n not    %q", tc.at, tc.screen, got, tc.want)
		}
	}
	// A tile that runs a command in a container is not on the server.
	s.info.Session.Protocol, s.info.Session.SSH.Command = model.ProtoSSH, "docker exec -it web-1 sh"
	p.shows(s, "ops@web:/$ ls /etc\nhosts\nsee http://localhost:8080/ and /etc/hosts\nops@web:/$ ")
	for at, want := range map[string]string{"hosts\n": "", "/etc/hosts": "", "http": "Open the link, Copy the link"} {
		if got := p.offers(s, p.where(s, at)); got != want {
			t.Errorf("in a container, %q offers %q", at, got)
		}
	}
	s.info.Session.SSH.Command = ""

	// In tmux every prompt and its output are on the other screen.
	s.home = shellPlace{user: "ops", host: "web"}
	s.vt.Write([]byte("\x1b[?1049h\x1b[2J\x1b[H" + "ops@web:/srv$ ls\r\na.conf  b.conf\r\nops@web:~$ " + fmt.Sprintf("\x1b7\x1b[%d;1H[main] 0:bash*\x1b8", s.rows)))
	p.look()
	if got := p.offers(s, p.where(s, "b.conf")); got != "Download b.conf, Show b.conf in Files" {
		t.Errorf("in tmux a file offers %q", got)
	}
	// Another pane can be another user's or lead to another server.
	tmux := func(rows ...string) {
		s.vt.Write([]byte("\x1b[2J\x1b[H" + strings.Join(rows, "\r\n") + fmt.Sprintf("\x1b7\x1b[%d;1H[main] 0:bash*\x1b8", s.rows)))
		p.look()
	}
	tmux("ops@web:~$ docker ps  │root@web:~# docker ps", "NAMES  STATUS         │NAMES  STATUS", "web-1  Up 2 hours     │web-2  Up 2 hours", "ops@web:~$            │root@web:~# ")
	for _, at := range []string{"web-1", "web-2"} {
		if got := p.offers(s, p.where(s, at)); got != "" {
			t.Errorf("side by side in tmux, %s offers %q", at, got)
		}
	}
	tmux("root@web:~# docker ps", "NAMES  STATUS", "web-1  Up 2 hours", "root@web:~# ", strings.Repeat("─", s.cols), "web-2  Up 2 hours", "ops@web:~$ docker ps", "NAMES  STATUS", "web-3  Up 2 hours", "ops@web:~$ ")
	for at, want := range map[string]string{"web-1": "web-1", "web-2": "", "web-3": "web-3"} {
		if want != "" {
			want = "Shell in " + want + ", Follow the logs of " + want
		}
		if got := p.offers(s, p.where(s, at)); got != want {
			t.Errorf("one below the other in tmux, %s offers %q", at, got)
		}
	}
	tmux("ops@web:/srv$ ls", "a.conf  b.conf", "ops@web:~$ ")
	s.vt.Write([]byte(fmt.Sprintf("\x1b7\x1b[%d;1H\x1b[2K\x1b8", s.rows)))
	p.look()
	if got := p.offers(s, p.where(s, "b.conf")); got != "" { // an editor or a pager shows such a text
		t.Errorf("in a pager a file offers %q", got)
	}

	// What is selected can be more than one thing.
	p.shows(s, "10.0.0.7 b8:27:eb:00:00:01\n10.0.0.8 0000.0c12.3456\n10.0.0.7 B8-27-EB-00-00-01"+end)
	at := p.selects(s, "10.0.0.7 b8", "B8-27-EB-00-00-01")
	if got := p.offers(s, at); got != "Vendors of 2 MAC addresses…, Connect to these 2 addresses" {
		t.Errorf("a selection offers %q", got)
	}
	p.chooses(s, "10.0.0.8", "Vendors")
	p.look()
	if d := p.top(); d == nil || d.title != "Vendors" {
		t.Fatal("no list of vendors")
	}
	if !p.reads("b8:27:eb:00:00:01  Raspberry Pi Foundation") && !p.reads("Raspberry Pi Foundation") {
		t.Error("the list does not tell whose they are")
	}
	p.click("Close")

	p.shows(s, "ProCurve# show mac-address\n  001a4b-334455 14    50\n  b827eb-123456 15    50\nProCurve# ")
	if got := p.offers(s, p.selects(s, "001a4b", "b827eb-123456")); got != "Vendors of 2 MAC addresses…" {
		t.Errorf("the addresses of a ProCurve offer %q", got)
	}
	p.shows(s, "UUID=550e8400-e29b-41d4-a716-446655440000 /\nUUID=650e8400-e29b-41d4-a717-446655440000 /home"+end)
	if got := p.offers(s, p.selects(s, "UUID=5", "/home")); got != "" {
		t.Errorf("the UUIDs of disks offer %q", got)
	}

	// The output at which someone points is the one that is copied.
	p.shows(s, "ops@web:~$ one\nfirst answer\nops@web:~$ two\nsecond answer"+end)
	near, _ := p.quickOutputs(s, "", p.where(s, "first"))
	if len(near) != 1 || near[0].name != "Copy this output" {
		t.Fatalf("an output offers %+v", near)
	}
	near[0].run()
	p.wait("the copy", func() bool { return p.reads("Copied to clipboard") })
}

const (
	running = `8f3b2c1d4e5f   nginx   "x"   2 hours ago   Up 2 hours   0.0.0.0:8080->80/tcp   web-1`
	ended   = `0011223344ff   busybox   "sh"   3 days ago   Exited (1) 3 days ago   job`
)

// A tile of its own gets to the same user in the way that was used here.
func TestMenuKnowsTheWayToRoot(t *testing.T) {
	p := sit(t)
	s := p.terminal()
	s.info.Session.Protocol, s.home = model.ProtoSSH, shellPlace{user: "ops", host: "web"}
	const root, list = "root@web:~# ", "docker ps\n" + running + "\n"
	for _, tc := range []struct{ screen, want string }{
		{"ops@web:~$ " + list + "ops@web:~$ ", "docker []"},
		{"ops@web:~$ sudo " + list + "ops@web:~$ ", "sudo docker []"},
		{"ops@web:~$ sudo docker ps\n[sudo] password for ops: \n" + running + "\nops@web:~$ ", "sudo docker []"},
		{"ops@web:~$ su -\nPassword: \n" + root + list + root, "docker [{su root true}]"},
		{"ops@web:~$ su -\nPassword: \nsu: Authentication failure\nops@web:~$ su\nPassword: \n" + root + list + root, "docker [{su root false}]"},
		{"ops@web:~$ sudo -i\n" + root + list + root, "docker [{sudo root true}]"},
		{"ops@web:~$ sudo su -\n" + root + "cd /etc\n" + root + list + root, "docker [{sudo su root true}]"},
		{"ops@web:~$ doas su -\n" + root + list + root, "docker [{doas root false}]"},
		{"ops@web:~$ ./admin\n" + root + list + root, "docker [{ root false}]"}, // by whatever it runs
		{"ops@web:~$ su -\n" + root + "su - deploy\ndeploy@web:~$ " + list + "deploy@web:~$ ", "docker [{su root true} {su deploy true}]"},
		{"ops@web:~$ sudo -u deploy -i\ndeploy@web:~$ " + list + "deploy@web:~$ ", "docker [{sudo deploy true}]"},
		{"ops@web:~$ su -\n" + root + "su - amy\namy@web:~$ su - deploy\nPassword: \ndeploy@web:~$ " + list + "deploy@web:~$ ", "docker [{su root true} {su deploy true}]"},
		{"ops@web:~$ su -\n" + root + "sudo -u deploy -s\ndeploy@web:~$ " + list + "deploy@web:~$ ", "docker [{su root true} {sudo deploy false}]"},
		{"ops@web:~$ su -\n" + root + "./to deploy\ndeploy@web:~$ " + list + "deploy@web:~$ ", "docker [{su root true} {su deploy true}]"},
		{"ops@web:~$ su -\n" + root + "exit\nops@web:~$ " + list + "ops@web:~$ ", "docker []"},
		{"ops@web:~$ su -\n" + root + "su - deploy\ndeploy@web:~$ exit\n" + root + list + root, "docker [{su root true}]"},
		{"ops@web:~$ su -\n" + root + "docker exec -it db bash\nroot@8f3b2c1d4e5f:/# exit\n" + root + list + root, "docker [{su root true}]"},
		{"ops@web:~$ su -c 'docker ps'\nPassword: \n" + running + "\nops@web:~$ ", "docker [{su root false}]"},
		{"ops@web:~$ ./admin\ndeploy@web:~$ " + list + "deploy@web:~$ ", "unknown"}, // root could not do it in its place
	} {
		p.shows(s, tc.screen)
		x := s.spotAt(p.where(s, "nginx"))
		got := "unknown"
		if c, ok := x.place().Row(); !ok {
			got = "no container"
		} else if as, maybe, ok := x.asThere(c); ok && !maybe {
			got = fmt.Sprint(c.Tool, " ", as)
		}
		if got != tc.want {
			t.Errorf("%q\n is %s\n not %s", tc.screen, got, tc.want)
		}
	}
	// Alpine names only root, and that by the sign.
	s.home = shellPlace{host: "alp"}
	for screen, want := range map[string]string{
		"alp:~$ su -\nPassword: \nalp:~# " + list + "alp:~# ":               "[{su root true}]",
		"alp:~$ su -\nalp:~# exit\nalp:~$ " + list + "alp:~$ ":              "[{ root false}]",
		"alp:~$ su\nPassword: \nalp:/home/ops# " + list + "alp:/home/ops# ": "[{su root false}]",
	} {
		p.shows(s, screen)
		x := s.spotAt(p.where(s, "nginx"))
		c, _ := x.place().Row()
		if as, maybe, ok := x.asThere(c); !ok || fmt.Sprint(as) != want || maybe != strings.Contains(want, "{ root") {
			t.Errorf("%q is %v %v %v, not %s", screen, as, maybe, ok, want)
		}
	}
}

// A real server, real tools and what someone does with what they print.
func TestFilesAndPortsFromOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the OpenSSH server and the shell of a Unix system") // TestLeadTo has the tunnels
	}
	sshd, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("sshd is not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is not installed")
	}
	dir := t.TempDir()
	key, host := filepath.Join(dir, "id"), filepath.Join(dir, "host")
	for _, f := range []string{key, host} {
		if _, err := transport.GenerateKey(f, "ed25519", "test", ""); err != nil {
			t.Fatal(err)
		}
	}
	// It tells what it was asked, as docker would do it.
	const pod = "web-79bdcc98f5-95qjq"
	tools := filepath.Join(dir, "bin")
	os.Mkdir(tools, 0o755)
	os.WriteFile(filepath.Join(tools, "docker"), []byte("#!/bin/sh\ncase \"$1\" in\nps) echo '"+running+"' ;;\nexec) if [ \"$2\" != -it ]; then echo \"$*\" > \"$0.ended\"; exit; fi; echo \"inside $7 with $4\"; shift 7; exec \"$@\" ;;\nlogs) echo \"log: $*\"; sleep 60 ;;\nesac\n"), 0o755)
	os.WriteFile(filepath.Join(tools, "kubectl"), []byte("#!/bin/sh\ncase \"$1\" in\nget) printf 'NAME READY STATUS RESTARTS AGE\\n"+pod+"   1/1   Running   0   5m\\n' ;;\nexec) if [ \"$2\" != -it ]; then echo \"$*\" > \"$0.ended\"; exit; fi; echo \"inside $5 in $4\"; shift 6; exec \"$@\" ;;\nlogs) echo \"log: $*\"; sleep 60 ;;\nesac\n"), 0o755)
	port := sshdtest.Start(t, sshd, fmt.Sprintf("HostKey %s\nAuthorizedKeysFile %s.pub\nStrictModes no\nUsePAM no\nPidFile none\nListenAddress 127.0.0.1\nSubsystem sftp internal-sftp\nSetEnv PATH=%s:%s\n", host, key, tools, os.Getenv("PATH")))
	web := httpServer(t)
	work, home := filepath.Join(dir, "work dir"), t.TempDir()
	os.MkdirAll(filepath.Join(work, "conf"), 0o755)
	os.WriteFile(filepath.Join(work, "app log.txt"), []byte("hello\n"), 0o644)
	os.WriteFile(filepath.Join(work, "conf", "a.conf"), []byte("one\ntwo = 2\n"), 0o644)
	t.Setenv("HOME", home)
	os.Mkdir(filepath.Join(home, "Downloads"), 0o755)
	var mu sync.Mutex
	var opened string
	old := browse
	browse = func(_ string, args ...string) error {
		mu.Lock()
		defer mu.Unlock()
		opened = args[len(args)-1]
		return nil
	}
	defer func() { browse = old }()

	p := sit(t)
	s := p.launch(model.Session{Name: "web1", Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: port, Username: first(os.Getenv("USER"), "root"), SSH: model.SSHOptions{IdentityFiles: []string{key}, NoAgent: true}}, false)
	p.wait("the question about the key", func() bool { return p.top() != nil })
	p.click("Trust and connect")
	p.wait("the shell", func() bool { return s.info.State == "open" && s.rows > 8 && strings.TrimSpace(s.all()) != "" })
	// As on Red Hat, the prompt has the last part of the folder only, and the title all of it.
	p.a.Input(s.info.ID, "exec bash --norc --noprofile\r")
	p.a.Input(s.info.ID, `export LC_ALL=C; PROMPT_COMMAND='printf "\033]0;%s@%s:%s\007" ops web1 "${PWD/#$HOME/~}"'; PS1='[ops@web1 \W]\$ '; cd "`+work+`"; clear`+"\r")
	p.wait("the prompt", func() bool { return strings.HasPrefix(s.all(), "[ops@web1 work dir]") })
	s.marks, s.settled = nil, false
	sign := firstIf(os.Geteuid() == 0, "#", "$")
	give := func(command string) {
		t.Helper()
		p.types(command)
		p.key("⏎", 0)
		p.wait("the answer to "+command, func() bool {
			return atPrompt(s) && strings.Contains(s.all(), "]"+sign+" "+command)
		})
	}
	fresh := func() {
		t.Helper()
		p.a.Input(s.info.ID, "clear\r")
		p.wait("an empty screen", func() bool {
			return atPrompt(s) && !strings.Contains(strings.TrimSpace(s.all()), "\n") && !strings.Contains(s.all(), "clear")
		})
	}
	give("ls -l")
	if got := p.offers(s, p.where(s, "app log.txt")); got != "Download app log.txt, Show app log.txt in Files" {
		t.Errorf("a file offers %q, home is %+v", got, s.home)
	}
	if got := p.offers(s, p.where(s, "conf\n")); got != "Download conf, Show conf in Files" {
		t.Errorf("a folder offers %q", got)
	}
	p.chooses(s, "app log.txt", "Download")
	p.wait("the file", func() bool {
		b, _ := os.ReadFile(filepath.Join(home, "Downloads", "app log.txt"))
		return string(b) == "hello\n"
	})
	fresh()
	give("grep -rn two .")
	if got := p.offers(s, p.where(s, "./conf/a.conf")); got != "Download a.conf, Show a.conf in Files" {
		t.Errorf("a match offers %q", got)
	}
	// Going on to another folder does not change where it was.
	give("cd /")
	p.chooses(s, "./conf/a.conf", "Download")
	p.wait("the other file", func() bool {
		b, _ := os.ReadFile(filepath.Join(home, "Downloads", "a.conf"))
		return string(b) == "one\ntwo = 2\n"
	})

	// localhost is that of the server, so the page comes through the connection.
	fresh()
	give(fmt.Sprintf("echo Running on http://localhost:%d/a?token=1", web))
	at := p.where(s, "http://localhost")
	if got := p.offers(s, at); got != "Open the link through SSH, Copy the link" {
		t.Errorf("a link offers %q", got)
	}
	p.pointedItems(s, at)[0].run()
	p.wait("the browser", func() bool { mu.Lock(); defer mu.Unlock(); return opened != "" })
	if opened == fmt.Sprintf("http://localhost:%d/a?token=1", web) || !strings.HasSuffix(opened, "/a?token=1") {
		t.Errorf("the browser was sent to %s, where the page itself is", opened)
	}
	if strings.Contains(opened, "localhost") && runtime.GOOS != "darwin" {
		t.Errorf("the page opens at %s, where it gets the cookies of this computer", opened)
	}
	r, err := http.Get(opened)
	if err != nil || r.StatusCode != 200 {
		t.Fatal(r, err)
	}
	r.Body.Close()
	before := opened
	opened = ""
	p.pointedItems(s, at)[0].run()
	p.wait("the browser again", func() bool { mu.Lock(); defer mu.Unlock(); return opened != "" })
	if open, _ := p.a.Tunnels(s.info.ID); len(open) != 1 || opened != before {
		t.Errorf("there are %d tunnels to one port, at %s and %s", len(open), before, opened)
	}
	fresh()
	give("echo see http://localhost:1/")
	p.chooses(s, "http://localhost", "Open the link through SSH")
	p.wait("an honest answer", func() bool {
		return p.reads("The server cannot reach localhost:1") || strings.Contains(fmt.Sprint(p.toasts), "cannot reach localhost:1")
	})

	// A container opens in tiles of its own, without another question.
	fresh()
	give("docker ps")
	first := s
	for what, want := range map[string]string{"Shell in web-1": "inside web-1 with TERM=xterm-256color", "Follow the logs of web-1": "log: logs -f --tail 1000 web-1"} {
		n := len(p.tabs)
		p.chooses(first, "nginx", what)
		p.wait("a tile", func() bool { return len(p.tabs) == n+1 })
		p.wait(what, func() bool {
			for _, x := range p.tabs {
				if x != first && strings.Contains(x.all(), want) {
					return x.info.State == "open" && x.title() == firstIf(strings.HasPrefix(what, "Shell"), "web-1", "web-1 logs")+" · web1"
				}
			}
			return false
		})
	}

	// Its shell does not stay in the container when the tile closes.
	for _, x := range p.tabs {
		if x.title() == "web-1 · web1" {
			p.a.CloseTab(x.info.ID)
		}
	}
	p.wait("the end of the shell", func() bool {
		b, _ := os.ReadFile(filepath.Join(tools, "docker.ended"))
		return strings.HasPrefix(string(b), "exec web-1 sh -c ") && strings.Contains(string(b), "GIGAPUTTY_TAB=") && strings.Contains(string(b), "kill -HUP")
	})

	// So does a pod, also over a connection that is not saved.
	p.selectTab(s)
	p.look()
	fresh()
	give("kubectl get pods -n shop")
	if got := p.offers(s, p.where(s, pod)); got != "Shell in "+pod+", Follow the logs of "+pod {
		t.Errorf("a pod offers %q", got)
	}
	for what, want := range map[string]string{"Shell in": "inside pod/" + pod + " in shop", "Follow the logs": "log: logs -f --tail=1000 -n shop pod/" + pod} {
		n := len(p.tabs)
		p.chooses(s, pod, what)
		p.wait("a tile", func() bool { return len(p.tabs) == n+1 })
		p.wait(want, func() bool {
			for id, x := range p.tabs {
				if x != s && strings.Contains(x.all(), want) {
					p.a.CloseTab(id)
					return true
				}
			}
			return false
		})
		p.wait("its end", func() bool { return len(p.tabs) == n })
	}
	p.wait("the end of the shell in the pod", func() bool {
		b, _ := os.ReadFile(filepath.Join(tools, "kubectl.ended"))
		return strings.HasPrefix(string(b), "exec -n shop pod/"+pod+" -- sh -c ") && strings.Contains(string(b), "kill -HUP")
	})

	// Behind this server is another machine, whose files are not here.
	p.shows(s, "[ops@web1 work dir]$ ssh db1\n[ops@db1 etc]$ ls -l /etc/hosts\n-rw-r--r-- 1 root root 12 Jan  1 10:00 /etc/hosts\n[ops@db1 etc]$ ")
	if got := p.offers(s, p.where(s, "-rw-")); strings.Contains(got, "Download") || strings.Contains(got, "Files") {
		t.Errorf("a file of another machine offers %q", got)
	}
}

func atPrompt(t *tab) bool {
	line, _, _, _ := t.joined(t.vt.CursorPosition().Y, t.wraps)
	_, ok := history.At(strings.TrimRight(line, " "))
	return ok
}

func httpServer(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "ok") })}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func TestLocal(t *testing.T) {
	for link, want := range map[string]string{
		"http://localhost:3000/a":  "localhost 3000 true",
		"https://LOCALHOST/":       "localhost 443 true",
		"http://127.0.0.1:81":      "localhost 81 true",
		"http://127.0.0.53:53/":    "127.0.0.53 53 true",
		"http://[::1]:9090/":       "localhost 9090 true",
		"http://0.0.0.0:8000":      "localhost 8000 true",
		"http://10.1.2.3/x":        "10.1.2.3 80 false",
		"https://localhost.evil.x": "localhost.evil.x 443 false",
	} {
		if host, port, ok := local(link); fmt.Sprint(host, " ", port, " ", ok) != want {
			t.Errorf("%s is %s %d %t, not %s", link, host, port, ok, want)
		}
	}
}

// The message about a slow answer is gone when the answer is there.
func TestWaitingEndsWithTheAnswer(t *testing.T) {
	p := sit(t)
	slow, quick := p.waiting("a slow server"), p.waiting("a quick server")
	quick()
	p.expect("Waiting for a slow server")
	if p.reads("a quick server") {
		t.Error("it says to wait for what is there")
	}
	slow()
	if p.look(); p.reads("Waiting for") {
		t.Error("it stays although the answer is there")
	}
}
