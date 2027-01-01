package pointed

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func at(line, what, command string, shell bool, above ...string) *Place {
	i := strings.Index(line, what)
	if i < 0 {
		panic(what + " is not in " + line)
	}
	return &Place{Line: line, At: i, Command: command, Shell: shell, Above: slices.Values(above)}
}

func TestPlaceRow(t *testing.T) {
	const docker = `8f3b2c1d4e5f   nginx:alpine   "/docker-entrypoint.…"   2 hours ago   Up 2 hours (healthy)       0.0.0.0:8080->80/tcp, :::8080->80/tcp   web-1`
	for _, tc := range []struct{ line, command, want string }{
		{`LISTEN 0      4096       127.0.0.1:5432      0.0.0.0:*    users:(("postgres",pid=812,fd=6))`, "sudo ss -tlnp", "listener localhost [5432]"},
		{`tcp   LISTEN 0      511              *:80               *:*`, "ss -tuln", "listener localhost [80]"},
		{`LISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:*`, "ss -tln", "listener localhost [53]"},
		{`LISTEN 0 128 [::]:22 [::]:*`, "ss -tln", "listener localhost [22]"},
		{`LISTEN 0 128 192.0.2.4:8443 0.0.0.0:*`, "ss -tln", "listener 192.0.2.4 [8443]"},
		{`LISTEN 0 128 *:99999 0.0.0.0:*`, "ss -tln", ""},
		{`ESTAB 0 0 192.0.2.4:22 192.0.2.9:50122 users:(("sshd",pid=1234,fd=4))`, "sudo ss -tnp", ""},
		{`tcp        0      0 0.0.0.0:8080            0.0.0.0:*               LISTEN      4321/java`, "sudo netstat -tlnp", "listener localhost [8080]"},
		{`node    4321 admin   18u  IPv4  12345      0t0  TCP *:3000 (LISTEN)`, "lsof -i :3000", "listener localhost [3000]"},
		{docker, "sudo docker ps -a", "sudo docker web-1 true [8080]"},
		{docker, "cd x; podman ps", "podman web-1 true [8080]"},
		{docker, "d", "docker web-1 true [8080]"}, // an alias
		{`0011223344ff   busybox        "sh -c 'echo Up'"        3 days ago    Exited (1) 3 days ago                                              job_2`, "docker ps -a", "docker job_2 false []"},
		{`0011223344ff   busybox        "sh"        3 days ago    Up 3 days                                              a,b`, "docker ps", "docker a true []"},
		{`web-1   nginx:alpine   "/docker-entrypoint.…"   web   2 hours ago   Up 2 hours   127.0.0.1:8080->80/tcp`, "docker compose ps", "docker web-1 true [8080]"},
		{`web-1   nginx:alpine   "/docker-entrypoint.…"   web   2 hours ago   Up 2 hours   127.0.0.1:8080->80/tcp`, "cat notes", ""},
		{`CONTAINER ID   IMAGE          COMMAND                  CREATED       STATUS        PORTS     NAMES`, "docker ps", ""},
		{`drwxr-xr-x 2 root root 4096 Jan 1 a Up b`, "ls -l", ""},
	} {
		got := ""
		if x, ok := (&Place{Line: tc.line, Command: tc.command, Shell: true}).Row(); ok {
			if got = fmt.Sprint(x.Kind, " ", x.Host, " ", x.Ports); x.Kind == Container {
				got = fmt.Sprint(x.Tool, " ", x.Text, " ", x.On, " ", x.Ports)
			}
		}
		if got != tc.want {
			t.Errorf("%s: %s\n is %q, not %q", tc.command, tc.line, got, tc.want)
		}
		if _, ok := (&Place{Line: tc.line, Command: tc.command}).Row(); ok {
			t.Errorf("%s counts without a shell", tc.line)
		}
	}
}

func TestPlaceFile(t *testing.T) {
	for _, tc := range []struct {
		p    *Place
		want string
	}{
		{at("-rw-r--r-- 1 root root 15211 Jan  1 10:00 app log.txt", "15211", "ls -l /var/log", true), "/var/log/app log.txt"},
		{at("-rw-r--r--. 1 root root 1.5K 2026-12-01 10:00 app.conf", "app", "ls -lh", true), "app.conf"},
		{at("drwxr-xr-x 2 root root 4096 Jan  1  2026 conf.d", "conf", "ls -la", true), "conf.d"},
		{at("lrwxrwxrwx 1 root root 7 Jan  1  2026 bin -> usr/bin", "bin", "ls -l /", true), "/bin"},
		{at("-rw-r--r-- 1 root root 12 Jan  1 10:00 'my file'", "my", "ls -l", true), "my file"},
		{at("-rw-r--r-- 1 root root 12 Jan  1 10:00 a.conf", "a.conf", "ls -lR /etc", true, "total 8", "/etc/nginx:", "", "/etc:"), "/etc/nginx/a.conf"},
		{at("crw-rw-rw- 1 root root 1, 3 Jan  1 10:00 null", "null", "ls -l /dev", true), ""},
		{at("total 48", "total", "ls -l", true), ""},
		{at("a.txt  'b c.txt'  d.txt", "c.txt", "ls", true), "b c.txt"},
		{at("a.txt  d.txt", "d.txt", "ls ~/docs", true), "~/docs/d.txt"},
		{at("a.txt  d.txt", "d.txt", "ls $HOME", true), ""},
		{at("a.txt  d.txt", "d.txt", "ssh web ls", true), ""},
		{at("a.txt  d.txt", "d.txt", "docker exec web ls", true), ""},
		{at("src/a.go:12:	x := 1", "a.go", "grep -rn x src", true), "src/a.go"},
		{at("./main.go:7:2: undefined: x", "main", "go build", true), "main.go"},
		{at("./conf/app.yaml", "app", "find . -name '*.yaml'", true), "conf/app.yaml"},
		{at("see ~/notes/todo", "todo", "cat a", true), "~/notes/todo"},
		{at("read and/or write", "or", "cat a", true), ""},
		{at("from example.com/a.txt", "a.txt", "cat a", true), ""},
		{at("1/2.5", "1", "cat a", true), ""},
		{at("a.txt", "a.txt", "ls", false), ""},
	} {
		x, ok := tc.p.File()
		s := ""
		if ok {
			s = x.Text
		}
		if s != tc.want {
			t.Errorf("%s: %s\n is %q, not %q", tc.p.Command, tc.p.Line, s, tc.want)
		}
	}
}

// The name of a container gets into a command, and a port into an address.
func FuzzPointed(f *testing.F) {
	f.Add("see /var/log/$(reboot) nginx.service;x 10.0.0.1", "ls -l", 5)
	f.Add("8f3b2c1d4e5f   nginx   \"x\"   2 hours ago   Up 2 hours   web", "docker ps", 1)
	f.Add("8f3b2c1d4e5f   nginx   \"x\"   2 hours ago   Up 2 hours   web;reboot", "sudo docker ps", 1)
	f.Add("-rw-r--r-- 1 root root 15211 Jan  1 10:00 a'; reboot; '", "ls -l", 50)
	f.Add("LISTEN 0 1 127.0.0.1:80 0.0.0.0:* users:((\"x';reboot\",pid=1", "ss -tlnp", 4)
	name := regexp.MustCompile(`^[A-Za-z0-9][\w.\-]*$`)
	f.Fuzz(func(t *testing.T, line, command string, at int) {
		if strings.ContainsAny(line, "\r\n") { // a line has none
			return
		}
		p := &Place{Line: line, At: at, Command: command, Shell: true, Above: slices.Values([]string{line})}
		Read(Word(line, at), true)
		p.File()
		x, ok := p.Row()
		if !ok {
			return
		}
		if x.Kind == Container && (!name.MatchString(x.Text) || !slices.Contains([]string{"docker", "podman", "nerdctl"}, strings.TrimPrefix(x.Tool, "sudo "))) {
			t.Errorf("%q of %q is %+v", line, command, x)
		}
		for _, n := range x.Ports {
			if n < 1 || n > 65535 {
				t.Errorf("%q has port %d", line, n)
			}
		}
	})
}
