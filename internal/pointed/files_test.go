package pointed

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// What real servers print, with names that have blanks, quotes and worse. Each
// line is given with the names in it, one for each place that leads to a file.
func TestListings(t *testing.T) {
	const long = "-rw-rw-rw- 1 root   root       2 Jan  2 02:10 "
	for _, tc := range []struct {
		command, line, want string
		above               []string
	}{
		{"ls", `'a  b.txt'    dead  'My Files'   run.sh   "it's here.txt"   日本語.txt`, "a  b.txt|dead|My Files|run.sh|it's here.txt|日本語.txt", nil},
		{"ls", `'new'$'\n''line.txt'   run.sh`, "run.sh", nil},
		{"ls", `'back\slash.txt'  'semi;colon.txt'`, `back\slash.txt|semi;colon.txt`, nil},
		{"ls", "ls: cannot access 'x y': No such file or directory", "", nil},
		{"ls -N", "-dash.txt  My Files  it's here.txt  dead", "-dash.txt|dead", nil}, // one name or two?
		{"ls -1", "'My Files'", "My Files", nil},
		{"ls | grep My", "My Files", "My Files", nil},
		{"ls -la 2>&1 | head", long + "'My Files'", "My Files", nil},
		{"ls -m", "'My Files', big.txt, conf.d", "", nil},
		{"ls -s", "4 conf.d  4 run.sh", "", nil},
		{"ls -g", "-rw-rw-rw- 1 root 2 Jan  2 02:10 run.sh", "", nil},
		{"ls -l", long + "a  b.txt", "a  b.txt", nil},
		{"ls -l", long + `'new'$'\n''line.txt'`, "", nil},
		{"ls -laF", "drwxrwxrwx 2 root root 4096 Jan  2 02:10 'My Files'/", "My Files", nil},
		{"ll", "-rwxrwxrwx 1 root root 4096 Jan  2 02:10 run.sh*", "run.sh", nil},
		{"ls -l", "lrwxrwxrwx 1 root root 8 Jan  2 02:10 'my link' -> 'My Files'", "my link", nil},
		{"ls -l", "prw-rw-rw- 1 root root 0 Jan  2 02:10 pipe", "", nil},
		{"ls -li", "1234567 " + long + "run.sh", "run.sh", nil},
		{"ls -lZ", "-rw-r--r--. 1 root root system_u:object_r:httpd_sys_content_t:s0 2 Jan  2 02:10 index.html", "index.html", nil},
		{"ls -lZ", "-rw-r--r-- 1 root root ? 2 Jan  2 02:10 index.html", "index.html", nil},
		{"ls -l 'My Files'", long + "'report 2026.txt'", "My Files/report 2026.txt", nil},
		{`ls -l My\ Files`, long + "'report 2026.txt'", "My Files/report 2026.txt", nil},
		{"ls conf*", "one.conf  two.conf", "", nil}, // those of conf.d, or not
		{"ls *.conf", "one.conf  two.conf", "one.conf|two.conf", nil},
		{"ls plain.conf conf.d", "plain.conf", "plain.conf", nil},
		{"ls plain.conf conf.d", "one.conf  two.conf", "conf.d/one.conf|conf.d/two.conf", []string{"conf.d:", "", "plain.conf"}},
		{"ls -R conf.d 'My Files'", "'report 2026.txt'", "My Files/report 2026.txt", []string{"'My Files':", "", "one.conf"}},
		{"ls -d */", "conf.d/  hosts-dir/  'My Files'/", "conf.d|hosts-dir|My Files", nil},
		{"ls /etc/*.conf", "/etc/host.conf  /etc/fuse.conf", "/etc/host.conf|/etc/fuse.conf", nil},
		{"ls ~/docs", "a.txt", "~/docs/a.txt", nil},
		{"ls '~/docs'", "a.txt", "", nil},
		{"cd /tmp; ls >x; ls", "a.txt", "a.txt", nil},
		{"sudo -u deploy ls -l /srv", long + "run.sh", "/srv/run.sh", nil},
		{"LANG=C ls", "a.txt", "a.txt", nil},
		{"find . -type f", "./My Files/report 2026.txt", "My Files/report 2026.txt", nil},
		{"find . -name x 2>/dev/null", "./a  b.txt", "a  b.txt", nil},
		{"find /srv -name '*.txt' | head", "/srv/My Files/a b.txt", "/srv/My Files/a b.txt", nil},
		{"find $HOME -name a", "/home/ops/My Files/a", "/home/ops/My Files/a", nil},
		{"find /srv", "find: '/srv/x': Permission denied", "", nil},
		{"find . -name x -printf '%s %p\n'", "12 ./conf.d/one.conf", "conf.d/one.conf", nil},
		{"find . -name '*.conf' -exec grep -l x {} +", "./conf.d/one.conf", "conf.d/one.conf", nil},
		{"grep -rn alpha .", "./My Files/x.txt:12:alpha /etc/hosts ./y", "My Files/x.txt|/etc/hosts|y", nil},
		{"grep -rl alpha", "My Files/x.txt", "My Files/x.txt", nil},
		{"grep alpha a.conf", "include: conf/one.conf", "conf/one.conf", nil},
		{"grep -m 5 alpha a.conf", "see: nothing", "", nil},
		{"grep -e alpha *.conf", "a.conf:alpha", "a.conf", nil},
		{"grep -rn 'a|b' conf.d", "conf.d/one.conf:1:a", "conf.d/one.conf", nil},
		{"grep -rC1 alpha .", "./conf.d/one.conf-2-beta", "conf.d/one.conf-2-beta", nil}, // not better than before
		{"du -ah .", "4.0K    ./My Files/report 2026.txt", "My Files/report 2026.txt", nil},
		{"du -sh /srv/*", "1.3M    /srv/My Files", "/srv/My Files", nil},
		{"du -shc *", "1.3M    total", "", nil},
		{"ssh web cat /etc/a/b.conf", "include /etc/a/c.conf;", "", nil},
		{"docker exec web cat /etc/a/b.conf", "include /etc/a/c.conf;", "", nil},
		{"kubectl logs web", "open /etc/a/c.conf: failed", "", nil},
		{"docker compose ls", "shop   running(4)   /srv/shop/compose.yml", "/srv/shop/compose.yml", nil},
		{"tar tf a.tar", "./conf.d/one.conf", "", nil},
		{"systemctl status nginx", "Loaded: loaded (/lib/systemd/system/nginx.service; enabled)", "/lib/systemd/system/nginx.service", nil},
	} {
		var got []string
		for at := range tc.line {
			x, ok := (&Place{Line: tc.line, At: at, Command: tc.command, Shell: true, Above: slices.Values(tc.above)}).File()
			if ok && (len(got) == 0 || got[len(got)-1] != x.Text) {
				got = append(got, x.Text)
			}
		}
		if s := strings.Join(got, "|"); s != tc.want {
			t.Errorf("%s\n%s\n is %q, not %q", tc.command, tc.line, s, tc.want)
		}
	}
	// What was typed is not what came out.
	const line = "ops@web:/srv$ ls -la 'My Files' ./conf.d/one.conf"
	got := map[string]bool{}
	for at := range line {
		if x, ok := (&Place{Line: line, At: at, Command: "ls -la 'My Files' ./conf.d/one.conf", Shell: true, Given: true}).File(); ok {
			got[x.Text] = true
		}
	}
	if fmt.Sprint(got) != "map[conf.d/one.conf:true]" {
		t.Errorf("the command itself leads to %v", got)
	}
}

func TestPrograms(t *testing.T) {
	for command, want := range map[string]string{
		"ls -la /srv": "[[ls -la /srv]]",
		"cd 'a b' && ls -l \"c d\" | grep 'x|y;z' > out 2>&1; cat a\\ b &": "[[cd a b] [ls -l c d, grep x|y;z] [cat a b]]",
		"ls -la 2>/dev/null|head -3":                                       "[[ls -la, head -3]]",
		"sudo -u deploy -H ls":                                             "[[ls]]",
		"A=1 sudo -n nice -n 5 /usr/bin/find . # x":                        "[[find .]]",
		"watch -n 5 docker ps":                                             "[[docker ps]]",
		"ls 'open":                                                         "[[ls open]]",
		"a || b |& c && ":                                                  "[[a] [b, c]]",
		"x $'a\\n\\101'":                                                   "[[x a\nA]]",
		"> x ls":                                                           "[[ls]]",
		"":                                                                 "[]",
		"'":                                                                "[[.]]",
	} {
		var out []string
		for _, one := range programs(command) {
			var s []string
			for _, p := range one {
				x := p.name
				for _, a := range p.args {
					x += " " + a.text
				}
				s = append(s, x)
			}
			out = append(out, "["+strings.Join(s, ", ")+"]")
		}
		if got := "[" + strings.Join(out, " ") + "]"; got != strings.ReplaceAll(want, "\\n", "\n") {
			t.Errorf("%q is %q, not %q", command, got, want)
		}
	}
}
