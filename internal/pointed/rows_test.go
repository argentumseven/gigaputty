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
		{`postgres 812 postgres 6u IPv4 21 0t0 TCP localhost:5432 (LISTEN)`, "lsof -iP", "listener localhost [5432]"},
		{`LISTEN 0 4096 127.0.0.53%lo:53 0.0.0.0:*`, "ss -tln", "listener 127.0.0.53 [53]"},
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

// People choose the columns of a listing, so its heading tells which is which.
func TestContainerColumns(t *testing.T) {
	const id = "8f3b2c1d4e5f"
	long := id + strings.Repeat("0", 52)
	for _, tc := range []struct{ command, head, line, want string }{
		{"docker ps", "CONTAINER ID   IMAGE     COMMAND       CREATED       STATUS                 PORTS                  NAMES", id + "   nginx     \"/docker…\"    2 hours ago   Up 2 hours (Paused)    0.0.0.0:80->80/tcp     web", "web false [80]"},
		{"docker ps | grep web", "", id + "   nginx     \"/docker…\"   2 hours ago   Up 2 hours (Paused)    0.0.0.0:80->80/tcp     web", "web false [80]"},
		{"docker ps --no-trunc", "", long + "   nginx     \"sh\"   2 hours ago   Up 2 hours              web", "web true []"},
		{"docker ps -s", "CONTAINER ID   STATUS       NAMES     SIZE", id + "   Up 2 hours   web       0B (virtual 7.8MB)", "web true []"},
		{"docker ps --format 'table {{.Names}}\t{{.Status}}\t{{.Ports}}'", "NAMES     STATUS                  PORTS", "web       Up 2 hours              0.0.0.0:8080->80/tcp", "web true [8080]"},
		{"dps", "NAMES     STATUS                  PORTS", "web       Exited (1) 2 days ago", "web false []"}, // an alias
		{"docker ps --format 'table {{.Names}}\t{{.Image}}'", "NAMES     IMAGE", "web       nginx", "web true []"},
		{"docker ps --format x", "CONTAINER ID   NAMES   STATUS       IMAGE", id + "   web     Up 2 hours   nginx", "web true []"},
		{"docker ps --format x | grep web", "", id + "   web     Up 2 hours   nginx", ""}, // nothing tells what nginx is
		{"podman ps --pod", "CONTAINER ID  IMAGE  STATUS      PORTS  NAMES  POD ID        PODNAME", id + "  nginx  Up 2 hours         web    0123456789ab  shop", "web true []"},
		{"podman ps -ap | tail -1", "", id + "  nginx  \"sh\"  Up 2 hours         web    0123456789ab  shop", ""},
		{"docker stats --no-stream", "CONTAINER ID   NAME      CPU %     MEM USAGE / LIMIT", id + "   web       0.00%     1MiB / 8GiB", "web true []"},
		{"docker compose ps", "NAME    IMAGE   COMMAND   SERVICE   CREATED       STATUS                PORTS", "web-1   nginx   \"sh\"      web       2 hours ago   Up 2 hours (Paused)", "web-1 false []"},
		{"docker ps", "CONTAINER ID   STATUS       NAMES", "CONTAINER ID   STATUS       NAMES", ""},
		{"docker ps", "CONTAINER ID   STATUS       NAMES", id + "   Up 2 hours   a;reboot", ""},
		{"docker ps", "CONTAINER ID   STATUS       NAMES", "Error response from daemon: something is not right", ""},
		{"docker ps -a", "CONTAINER ID   STATUS       NAMES", id + "   Created      web", ""},
		{"docker ps -a | tail -1", "", id + "   nginx     \"sh\"   2 hours ago   Created              web", ""},
		{"podman ps -a", "CONTAINER ID  IMAGE                          COMMAND     CREATED                 STATUS      PORTS       NAMES", "30e7faeaebd3  docker.io/library/alpine:3.21  sleep 1000  Less than a second ago  Paused                  web", "web false []"},
		// Cut commands and wide letters in a Japanese terminal.
		{"docker ps", "CONTAINER ID   IMAGE         COMMAND                   CREATED       STATUS       PORTS     NAMES", id + `   alpine:3.21   "sh -c 'i=0; while :…"   2 hours ago   Up 2 hours             web`, "web true []"},
		{"docker ps", "CONTAINER ID   COMMAND          STATUS       NAMES", id + `   "echo 日本語"    Up 2 hours   web`, "web true []"},
		{"who", "NAMES     SINCE", "ops       today", ""},
		{"kubectl get pods", "NAME    READY   STATUS    AGE", "web-1   1/1     Running   2d", ""},
	} {
		got := ""
		if x, ok := (&Place{Line: tc.line, Command: tc.command, Shell: true, Above: slices.Values([]string{"", tc.head, "x y"})}).Row(); ok {
			got = fmt.Sprint(x.Text, " ", x.On, " ", x.Ports)
		}
		if got != tc.want {
			t.Errorf("%s\n%s\n%s\n is %q, not %q", tc.command, tc.head, tc.line, got, tc.want)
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
