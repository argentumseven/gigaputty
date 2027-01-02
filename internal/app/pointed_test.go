package app

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// A second tab on a server signs in with what the first one has, and passwords
// of jump hosts go only where they belong by then.
func TestContainerSignsInAlike(t *testing.T) {
	a, w := open(t)
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	pw := "secret"
	server := newSlowServer(t, a, pw)
	close(server.answer)
	server.LoginSteps = []model.LoginStep{{Send: "enable"}}
	server.SSH.Forwards = []model.PortForward{{Kind: "local", BindPort: 1, DestHost: "x", DestPort: 1, Manual: true}}
	server.Production, server.Logging.Auto = true, "on"
	s := saved(t, a, server.Session, Passwords{Login: &pw})
	first, err := a.NewTab(s.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	next, err := Container(a, first.ID, "docker", nil, "web", true)
	if err != nil {
		t.Fatal(err)
	}
	if x := next.Session; x.ID != "" || x.Name != "web logs · sw1" || x.SSH.Command != "docker logs -f --tail 1000 web" || x.Logging.Auto != "on" || len(x.LoginSteps) != 0 || len(x.SSH.Forwards) != 0 || !x.Production {
		t.Errorf("the second tab has %+v", x)
	}
	if err := a.Start(next.ID, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("the second tab", func() bool { return w.tabs[next.ID].State == "open" || w.tabs[next.ID].State == "closed" })
	w.mu.Lock()
	state, asked := w.tabs[next.ID].State, strings.Join(w.asked, "\n")
	w.mu.Unlock()
	if got := server.passwords(); state != "open" || !slices.Equal(got, []string{pw}) || strings.Contains(asked, "secret") || strings.Contains(asked, "login") {
		t.Errorf("it is %s, sent %q and asked %q", state, got, asked)
	}

	hop := saved(t, a, model.Session{Name: "hop", Protocol: model.ProtoSSH, Host: "hop.test", Username: "ops"}, Passwords{Login: &pw})
	far := saved(t, a, model.Session{Name: "far", Protocol: model.ProtoSSH, Host: "far.test", Username: "ops", SSH: model.SSHOptions{Jump: []string{hop.ID}}}, Passwords{Login: &pw})
	if first, err = a.NewTab(far.ID, nil); err != nil {
		t.Fatal(err)
	}
	if next, err = Container(a, first.ID, "docker", nil, "web", true); err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(next.ID)
	o := tab.options(a.ctx)
	h := o.Lookup(hop.ID)
	for _, x := range []*model.Session{h, o.Session} {
		if v, _ := o.Secrets.Get(transport.PasswordKey(x)); v != pw {
			t.Errorf("there is no password for %s", x.Host)
		}
	}
	hop.Host = "other.test"
	saved(t, a, hop, Passwords{})
	if _, ok := o.Secrets.Get(transport.PasswordKey(h)); ok {
		t.Error("the former jump host still gets the password")
	}

	for _, name := range []string{"", "-v", "a b", "a;reboot", "a'b", "$(reboot)", "a\nb"} {
		if _, err := Container(a, first.ID, "docker", nil, name, false); err == nil {
			t.Errorf("%q counts as a container", name)
		}
	}
	if _, err := Container(a, first.ID, "sudo reboot", nil, "web", false); err == nil {
		t.Error("any program can be run")
	}

	// The first one leads elsewhere by now.
	far.Host = "moved.test"
	other := "another"
	saved(t, a, far, Passwords{Login: &other})
	if next, err = Container(a, first.ID, "docker", nil, "web", true); err != nil {
		t.Fatal(err)
	}
	tab, _ = a.tab(next.ID)
	o = tab.options(a.ctx)
	if v, _ := o.Secrets.Get(transport.PasswordKey(o.Session)); v == other && o.Session.Host != "moved.test" || v == pw && o.Session.Host == "moved.test" {
		t.Errorf("%s would get %q", o.Session.Host, v)
	}

	a2, _ := open(t)
	local, err := a2.NewTab("", &model.Session{Name: "here", Protocol: model.ProtoLocal})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Container(a2, local.ID, "docker", nil, "web", true); err == nil {
		t.Error("a local shell has no server")
	}
}

// Every server has an address of its own on this computer, always the same one.
func TestOwnAddress(t *testing.T) {
	one, two := ownAddress("a.test", "22"), ownAddress("b.test", "22")
	if runtime.GOOS == "darwin" {
		if one != usualAddress {
			t.Error(one)
		}
		return
	}
	if one == two || one != ownAddress("a.test", "22") || !netip.MustParseAddr(one).IsLoopback() || strings.HasPrefix(one, "127.0.") {
		t.Errorf("the servers have %s and %s", one, two)
	}
}

// A tool that goes on when its terminal is gone, as podman exec does, keeps no
// shell in the container. The login shell of the account does not matter.
func TestContainerShellEnds(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log")
	bin := tools(t, map[string]string{"podman": `case "$*" in
*-it*) trap '' HUP; echo "inside $7"; read x; echo "got $x"; while [ ! -e ` + log + ` ]; do sleep 0.1; done; exit 5 ;;
*) echo "$*" >> ` + log + ` ;;
esac`})
	a, w := open(t)
	s, err := a.SaveSession(sshd(t, "SetEnv PATH="+bin+":/usr/bin:/bin"), Passwords{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.NewTab(s.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	i, err := Container(a, first.ID, "podman", nil, "web-1", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Start(i.ID, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("the shell", func() bool { return strings.Contains(w.text(i.ID), "inside web-1") })
	a.Input(i.ID, "keys\r")
	w.wait("what was typed", func() bool { return strings.Contains(w.text(i.ID), "got keys") })
	if _, err := os.Stat(log); err == nil {
		t.Error("it ends before the tab closes")
	}
	a.CloseTab(i.ID)
	w.wait("the end of the shell", func() bool {
		b, _ := os.ReadFile(log)
		return strings.HasPrefix(string(b), "exec web-1 sh -c ") && strings.Contains(string(b), "kill -HUP")
	})
	if strings.Contains(i.Session.SSH.Command, "\n") {
		t.Error("csh takes no command of several lines")
	}
}

// Each step to another user is the one that was typed. These stand-ins tell who
// they were asked for, and run the command through a shell as the real ones do.
func TestBecome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs the shell of a Unix system")
	}
	as := func(name string) string {
		return `user=root; login=; case "$1" in -n) shift;; -H) shift; login=' login';; esac; [ "$1" = - ] && { shift; login=' login'; }; [ "$1" = -u ] && { user=$2; shift 2; }; ` +
			map[string]string{"su": `user=$1; shift; [ "$1" = -- ] && shift; shift; set -- sh -c "$1"; `}[name] + `echo "` + name + ` $user$login"; AS="$AS>$user"; export AS; exec "$@"`
	}
	stand := map[string]string{"sudo": as("sudo"), "doas": as("doas"), "su": as("su"), "docker": `echo "$AS: docker $*"`, "id": `echo ${UID_NOW:-1000}`, "uname": "echo Linux"}
	all := tools(t, stand)
	delete(stand, "sudo")
	without := tools(t, stand)
	for _, bin := range []string{all, without} { // and nothing else, such as the sudo of this computer
		if err := os.Symlink("/bin/sh", filepath.Join(bin, "sh")); err != nil {
			t.Fatal(err)
		}
	}
	const asks = "su asks for the password of root on this server.\n"
	root := func(by string, login bool) pointed.Turn { return pointed.Turn{By: by, User: "root", Login: login} }
	for _, tc := range []struct {
		name, bin, uid string
		as             []pointed.Turn
		want           string
	}{
		{"nobody else", all, "", nil, ": docker it's\n"},
		{"su", without, "", []pointed.Turn{root("su", true)}, asks + "su root login\n>root: docker it's\n"},
		{"su in the same folder", without, "", []pointed.Turn{root("su", false)}, asks + "su root\n>root: docker it's\n"},
		{"sudo", all, "", []pointed.Turn{root("sudo", false)}, "sudo root\n>root: docker it's\n"},
		{"sudo -i", all, "", []pointed.Turn{root("sudo", true)}, "sudo root login\n>root: docker it's\n"},
		{"sudo su", all, "", []pointed.Turn{root("sudo su", true)}, "sudo root\nsu root login\n>root>root: docker it's\n"},
		{"doas", all, "", []pointed.Turn{root("doas", false)}, "doas root\n>root: docker it's\n"},
		{"two steps", without, "", []pointed.Turn{root("su", true), {By: "su", User: "deploy", Login: true}}, asks + "su root login\nsu asks for the password of deploy on this server.\nsu deploy login\n>root>deploy: docker it's\n"},
		{"root needs no password", without, "0", []pointed.Turn{{By: "su", User: "deploy"}}, "su deploy\n>deploy: docker it's\n"},
		{"sudo to another", all, "", []pointed.Turn{{By: "sudo", User: "deploy"}}, "sudo deploy\n>deploy: docker it's\n"},
		{"unknown with sudo", all, "", []pointed.Turn{root("", false)}, "sudo root\n>root: docker it's\n"},
		{"unknown without sudo", without, "", []pointed.Turn{root("", false)}, asks + "su root login\n>root: docker it's\n"},
		{"unknown, but root already", all, "0", []pointed.Turn{root("", false)}, ": docker it's\n"},
	} {
		command, err := become(`docker "it's"`, tc.as)
		if err != nil {
			t.Fatal(tc.name, err)
		}
		if strings.Contains(command, "\n") {
			t.Errorf("%s: csh takes no command of several lines", tc.name)
		}
		for _, sh := range []string{"sh", "bash", "zsh", "fish", "tcsh"} {
			file, err := exec.LookPath(sh)
			if err != nil {
				continue
			}
			c := exec.Command(file, "-c", command)
			c.Env = append(os.Environ(), "PATH="+tc.bin, "UID_NOW="+tc.uid, "HOME="+t.TempDir())
			if out, err := c.CombinedOutput(); string(out) != tc.want || err != nil {
				t.Errorf("%s in %s: %v\n%s\n is %q\nnot %q", tc.name, sh, err, command, out, tc.want)
			}
		}
	}
	// The su of BSD and macOS takes no -- of its own.
	os.WriteFile(filepath.Join(without, "uname"), []byte("#!/bin/sh\necho FreeBSD"), 0o755)
	os.WriteFile(filepath.Join(without, "su"), []byte("#!/bin/sh\necho \"$*\""), 0o755)
	command, _ := become("docker ps", []pointed.Turn{root("su", true)})
	c := exec.Command("/bin/sh", "-c", command)
	c.Env = []string{"PATH=" + without}
	if out, err := c.Output(); string(out) != asks+"- root -c docker ps\n" || err != nil {
		t.Errorf("on BSD it runs su %q %v", out, err)
	}
	for _, bad := range []pointed.Turn{{By: "su", User: "root; reboot"}, {By: "sudo", User: "-s"}, {By: "sudo", User: ""}, {By: "reboot", User: "deploy"}, {User: "deploy"}} {
		if c, err := become("docker ps", []pointed.Turn{bad}); err == nil {
			t.Errorf("%+v becomes %s", bad, c)
		}
	}
}

// A port of the server is used on this computer until the tab closes.
func TestLeadTo(t *testing.T) {
	a, w := open(t)
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "there") }))
	defer web.Close()
	port := web.Listener.Addr().(*net.TCPAddr).Port
	if err := a.vault.Protect("", protection); err != nil {
		t.Fatal(err)
	}
	pw := "secret"
	server := newSlowServer(t, a, pw)
	close(server.answer)
	s := saved(t, a, server.Session, Passwords{Login: &pw})
	id := connect(t, a, w, s)
	at, err := a.LeadTo(id, "127.0.0.1", port)
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := net.SplitHostPort(at)
	if ip, err := netip.ParseAddr(host); err != nil || !ip.IsLoopback() || host == usualAddress && runtime.GOOS != "darwin" {
		t.Errorf("it is at %s", at)
	}
	get := func() (string, error) {
		r, err := (&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Get("http://" + at)
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		return string(b), err
	}
	if s, err := get(); s != "there" {
		t.Errorf("%q, %v", s, err)
	}
	if again, err := a.LeadTo(id, "127.0.0.1", port); err != nil || again != at {
		t.Errorf("a second time it is at %s, %v", again, err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	nobody := l.Addr().(*net.TCPAddr).Port
	l.Close()
	if at, err := a.LeadTo(id, "127.0.0.1", nobody); err == nil {
		t.Errorf("a port where nobody listens is at %s", at)
	}
	a.CloseTab(id)
	w.wait("the end of the tunnel", func() bool { _, err := get(); return err != nil })
}
