package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/pointed"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// RemoteFile is a file on a server that a text has named.
type RemoteFile struct {
	Path string `json:"path"` // from the root
	Size int64  `json:"size"`
	Dir  bool   `json:"dir"`
}

// FindRemote looks for a file whose path can begin with the home folder. With
// read it must also be one that can be read.
func (a *App) FindRemote(tab, p string, read bool) (r RemoteFile, err error) {
	f, err := a.remote(tab)
	if err != nil {
		return r, err
	}
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || rest[0] == '/') {
		home, err := f.home()
		if err != nil {
			return r, err
		}
		p = path.Join(home, rest)
	}
	if !path.IsAbs(p) {
		return r, errors.New("the folder of this file is not known")
	}
	r.Path = path.Clean(p)
	i, err := f.stat(r.Path)
	if err != nil {
		return r, err
	}
	if r.Size, r.Dir = i.Size(), i.IsDir(); read && !r.Dir && !i.Mode().IsRegular() {
		return r, errors.New("there is nothing to copy in a device, pipe or socket: " + r.Path)
	} else if l, err := f.lstat(r.Path); read && r.Dir && err == nil && l.Mode()&os.ModeSymlink != 0 {
		return r, errors.New("this link leads to another folder. Show it in Files and copy from there: " + r.Path)
	} else if read && !r.Dir {
		b, err := f.open(r.Path, 0)
		if err != nil {
			return r, err
		}
		b.Close()
	}
	return r, nil
}

var leading sync.Mutex // one after the other, or two would take the same port

// LeadTo makes a port that the server of a tab can reach usable on this
// computer, and tells at which address. A tunnel that leads there already is
// used again. It ends with the connection.
func (a *App) LeadTo(tab, host string, port int) (string, error) {
	leading.Lock()
	defer leading.Unlock()
	t, err := a.tab(tab)
	if err != nil {
		return "", err
	}
	open, err := a.Tunnels(tab)
	if err != nil {
		return "", err
	}
	if host == "" || port < 1 || port > 65535 {
		return "", errors.New("no destination")
	}
	s := t.info().Session
	at := ownAddress(strings.ToLower(s.Host), itoa(s.Port), s.Proxy.Host, strings.Join(s.SSH.Jump, " "))
	for _, f := range open {
		if f.Kind == "local" && f.DestPort == port && (strings.EqualFold(f.DestHost, host) || host == "localhost" && f.DestHost == usualAddress) && f.BindHost == at {
			return net.JoinHostPort(at, itoa(f.BindPort)), nil
		}
	}
	if a.security.Strict() {
		return "", errors.New("SSH tunneling is disabled by STIG hardening")
	}
	c, err := a.ssh(tab)
	if err != nil {
		return "", err
	}
	// Ask first, or the browser would only tell that the page does not load.
	if err := c.Forwards.Reach(host, port); err != nil {
		// PermitOpen of a server compares what is written, and small systems
		// do not know the name.
		if host != "localhost" || c.Forwards.Reach(usualAddress, port) != nil {
			return "", err
		}
		host = usualAddress
	}
	n := LocalPort(port, func(n int) bool {
		return at != usualAddress && freeAt(at, n) == nil || at == usualAddress && PortIsFree(n)
	})
	return net.JoinHostPort(at, itoa(n)), a.StartTunnel(tab, model.PortForward{Kind: "local", BindHost: at, BindPort: n, DestHost: host, DestPort: port, Manual: true}, false)
}

const usualAddress = "127.0.0.1"

// ownAddress is an address of this computer that one server has for itself. A
// browser sends the cookies of a host to all its ports, so that behind
// localhost a server would get those of everything that runs on this computer.
// All of 127.0.0.0/8 leads here, but macOS has only one address of it.
func ownAddress(server ...string) string {
	h := sha256.Sum256([]byte(strings.Join(server, "\n")))
	at := net.IPv4(127, 1+h[0]%254, h[1], 1+h[2]%254).String()
	if freeAt(at, 0) != nil {
		return usualAddress
	}
	return at
}

func freeAt(host string, port int) error {
	l, err := net.Listen("tcp", net.JoinHostPort(host, itoa(port)))
	if err == nil {
		l.Close()
	}
	return err
}

// LocalPort proposes a port of this computer that leads to one elsewhere: a
// free one that is easy to recognize.
func LocalPort(dest int, free func(int) bool) int {
	at := map[int]int{22: 2222, 80: 8080, 443: 8443, 3389: 13389, 5900: 15900}[dest]
	if at == 0 {
		if at = dest; dest < 1024 {
			at += 10000
		}
	}
	for n := at; n < at+50 && n < 65536; n++ {
		if free(n) {
			return n
		}
	}
	return at
}

// PortIsFree tells whether nobody listens at a port of this computer. Programs
// that listen only with IPv6 count as well, as localhost can lead to them.
func PortIsFree(n int) bool {
	for _, host := range []string{"127.0.0.1", "::1"} {
		l, err := net.ListenTCP("tcp", &net.TCPAddr{IP: net.ParseIP(host), Port: n})
		if err == nil {
			l.Close()
		} else if host == "127.0.0.1" || strings.Contains(err.Error(), "in use") || strings.Contains(err.Error(), "Only one usage") {
			return false
		}
	}
	return true
}

var (
	containerName = regexp.MustCompile(`^[A-Za-z0-9][\w.\-]*$`)
	containerTool = regexp.MustCompile(`^(?:(sudo|doas)((?: -u [A-Za-z_][\w.\-]*)?) )?(docker|podman|nerdctl)$`)
	userName      = regexp.MustCompile(`^[A-Za-z_][\w.\-]*$`)
)

// The first command of containerShell ends what the second one has started.
// docker exec returns when its terminal is gone, but podman exec and kubectl
// exec go on. So the shell waits beside it, where the hangup reaches it at once.
// Not everything between passes that on, so it also looks by itself whether the
// terminal is still there. It is one line because csh takes no more.
const containerShell = `e() { %s </dev/null >/dev/null 2>&1; }; trap 'e; sleep 2; e; kill $p $w; exit' HUP; ` +
	`exec 3<&0; %s <&3 3<&- & p=$!; while sleep 5; do [ -t 3 ] || { kill -HUP $$; exit; }; done & w=$!; wait $p; s=$?; kill $w; e; exit $s`

// Container is a tab of its own on the server of another one, with a shell in
// a container or with its logs. as are the steps in which the one in the other
// terminal became the user who runs the tool, maybe only for a container that the
// account itself does not see. It is an action of the window only.
func Container(a *App, tab, tool string, as []pointed.Turn, maybe bool, name string, logs bool) (TabInfo, error) {
	m := containerTool.FindStringSubmatch(tool)
	if m == nil || !containerName.MatchString(name) {
		return TabInfo{}, errors.New(name + " is no container")
	}
	x := inside{by: m[1], to: m[2], tool: m[3], logs: "logs -f --tail 1000 " + name}
	if m[2] != "" { // the folder of one user can be closed to another
		x.first = "cd /; "
	}
	title := name + " logs"
	if !logs {
		id := store.NewID()
		title = name
		x.shell = "exec -it -e TERM=xterm-256color -e GIGAPUTTY_TAB=" + id + " " + name + " sh -c " + quoted("command -v bash >/dev/null 2>&1 && exec bash; exec sh")
		x.end = "exec " + name + " sh -c " + quoted(fmt.Sprintf(insideEnd, id))
	}
	direct, command, err := x.command(as)
	if err != nil {
		return TabInfo{}, err
	}
	return a.beside(tab, title, orElse(maybe, tool, name, direct, command))
}

// KubeBeside is a tab like that of a container for something in a cluster, where
// kubectl needs a password or is only another user's. What the terminal shows
// of the command tells how kubectl was run.
func KubeBeside(a *App, tab, command string, as []pointed.Turn, thing automation.KubeThing, logs bool) (TabInfo, error) {
	asked := automation.ReadKubeCommand(command)
	space := or(thing.Namespace, asked.Namespace)
	if _, _, ok := automation.KubeWorkload(thing.Kind + "/" + thing.Name); !ok || thing.End || space != "" && !automation.KubeSafe(space) {
		return TabInfo{}, errKubeName
	}
	if asked.Other {
		return TabInfo{}, errKubeOther
	}
	if strings.HasPrefix(asked.Context, "-") {
		return TabInfo{}, errKubeName
	}
	where := ""
	if asked.Context != "" {
		where += " --context=" + quoted(asked.Context)
	}
	if space != "" {
		where += " -n " + space
	}
	x := inside{tool: or(asked.Tool, "kubectl")}
	if tool, ok := strings.CutPrefix(x.tool, "sudo "); ok {
		x.by, x.tool = "sudo", tool
	}
	what := where + " " + thing.Kind + "/" + thing.Name
	x.logs = "logs -f --tail=1000" + what
	title := thing.Name + " logs"
	if !logs {
		id := store.NewID()
		title = thing.Name
		x.shell = "exec -it" + what + " -- sh -c " + quoted(fmt.Sprintf(insideShell, id))
		x.end = "exec" + what + " -- sh -c " + quoted(fmt.Sprintf(insideEnd, id))
	}
	// The file of the administrator, which kubeadm and RKE2 have root name in
	// what only a terminal reads.
	x.first = kubePlaces
	_, all, err := x.command(as)
	if err != nil {
		return TabInfo{}, err
	}
	return a.beside(tab, title, all)
}

const kubePlaces = `PATH="$PATH:/usr/local/bin:/snap/bin:/var/lib/rancher/rke2/bin"; ` +
	`for c in /etc/kubernetes/admin.conf /etc/rancher/rke2/rke2.yaml; do [ -n "$KUBECONFIG" ] || [ -e "$HOME/.kube/config" ] || [ ! -r $c ] || export KUBECONFIG=$c; done; `

// inside is something that a program of the server opens in a container.
type inside struct {
	by, to string // sudo or doas, if the program was run with it, and " -u someone"
	tool   string
	first  string // what the shell does before
	// What the program gets for the logs, or for a shell and to end what that
	// has started.
	logs, shell, end string
}

// command is what the account runs itself, and what it runs as the user that
// the steps lead to.
func (x *inside) command(as []pointed.Turn) (direct, all string, err error) {
	before := ""
	if x.by != "" {
		before = x.by + x.to + " "
	}
	if x.shell == "" {
		direct = before + x.tool + " " + x.logs
		if x.first != "" {
			direct = "sh -c " + quoted(x.first+"exec "+direct)
		}
		all, err = become(direct, as)
		return direct, all, err
	}
	// A container keeps a shell whose terminal is gone, with all the rights
	// that it has. So the server ends what the shell has started when the tab
	// closes or the connection breaks.
	script := func(tool, ends string) string {
		return x.first + fmt.Sprintf(containerShell, ends+" "+x.end, tool+" "+x.shell)
	}
	// Nobody is there at the end to type a password again. So all of it runs as
	// the other user, and not only the tool. Where sudo allows no more than the
	// tool, this works as long as sudo remembers the password.
	direct = "sh -c " + quoted(script(x.tool, x.tool))
	switch to := or(strings.TrimPrefix(x.to, " -u "), "root"); x.by {
	case "doas":
		as = append(slices.Clip(as), pointed.Turn{By: "doas", User: to})
	case "sudo":
		shell, err := become(direct, []pointed.Turn{{By: "sudo", User: to}})
		if err != nil {
			return "", "", err
		}
		direct = "sh -c " + quoted(mayBe(x.to, x.tool)+"exec "+shell+"; "+onceMore(x.to, x.tool)+script(before+x.tool, "sudo -n"+x.to+" "+x.tool))
	}
	all, err = become(direct, as)
	return direct, all, err
}

// orElse runs the other command only if the account does not see the container.
func orElse(maybe bool, tool, name, direct, other string) string {
	if !maybe || direct == other {
		return other
	}
	return "sh -c " + quoted("if "+tool+" container inspect "+name+" >/dev/null 2>&1; then exec "+direct+"; fi; exec "+other)
}

// become runs a command, one program with what it gets, as the user that the
// steps lead to. Each step is the one that was typed, because a server often
// allows only one of them: many have no sudo, and others know no password of
// root. What asks for a password does so in the terminal, and only the server
// gets it.
func become(command string, as []pointed.Turn) (string, error) {
	for i, t := range slices.Backward(as) {
		if !userName.MatchString(t.User) {
			return "", errors.New(t.User + " is no user")
		}
		// The folder of one user can be closed to another. Without exec, a shell
		// would stay in between and keep the end of the terminal to itself.
		sudo := "sh -c " + quoted("cd /; PATH=$PATH:/usr/local/sbin:/usr/local/bin; exec "+command)
		su := "su " + t.User + ` "$@" -c ` + quoted("cd /; exec "+command)
		if t.Login {
			su = "su - " + t.User + ` "$@" -c ` + quoted("exec "+command)
		}
		// With -c of its own, su takes the terminal away from many users, and
		// then a shell learns neither the size of the tile nor its end. Behind
		// -- it belongs to the shell. Other systems than Linux have only that.
		const keep = `[ "$(uname)" = Linux ] && set -- --; `
		ask := keep + `[ "$(id -u)" = 0 ] || echo "su asks for the password of ` + t.User + ` on this server."; `
		// The same where sudo allows no shell in front of su.
		watched := "exec sh -c " + quoted(fmt.Sprintf(whileConnected, command)) + " sh "
		only := "su " + t.User + ` "$@" -c ` + quoted("cd /; "+watched) + "$PPID"
		if t.Login {
			only = "su - " + t.User + ` "$@" -c ` + quoted(watched) + "$PPID"
		}
		// su does not care about the end of the terminal. A shell in front of it
		// ends then, and the system tells all that it has left.
		const end = "; exit $?"
		to := ""
		if t.User != "root" {
			to = "-u " + t.User + " "
		}
		switch t.By {
		case "sudo":
			if t.Login {
				to = "-H " + to
			}
			command = "sudo " + to + sudo
		case "doas":
			command = "doas " + to + sudo
		case "sudo su":
			command = "sh -c " + quoted(mayBe("", "su")+"exec sudo sh -c "+quoted(keep+fmt.Sprintf(passHangup, su))+"; "+onceMore("", "su")+keep+"exec sudo "+only)
		case "su":
			if i > 0 && strings.HasPrefix(or(as[i-1].By, "sudo"), "sudo") {
				command = "sh -c " + quoted(keep+fmt.Sprintf(passHangup, su))
			} else {
				command = "sh -c " + quoted(ask+su+end)
			}
		default: // not seen
			if t.User != "root" {
				return "", errors.New("it is not known how to become " + t.User + " here")
			}
			command = "sh -c " + quoted(`if [ "$(id -u)" = 0 ]; then exec `+sudo+`; elif command -v sudo >/dev/null 2>&1; then exec sudo `+sudo+`; fi; `+ask+`su - root "$@" -c `+quoted("exec "+command)+end)
		}
	}
	return command, nil
}

// mayBe begins a command for those who may run everything with sudo, and not only
// one tool. To answer that, sudo asks for the password of the account. SUSE wants
// the one of root for the command itself, so two in a row. It goes without the
// question there, unless sudo answers about the tool without a password. Where
// sudo remembers none, as hardening guides want it, it says why it asks again.
func mayBe(to, tool string) string {
	return "{ grep -qs suse /etc/os-release && ! sudo -n -l" + to + " " + tool + " >/dev/null 2>&1; } || " +
		"{ sudo -l" + to + " sh >/dev/null && { sudo -n -l" + to + " sh >/dev/null 2>&1 || echo \"sudo on this server remembers no password, so it asks once more.\"; }; } && "
}

// onceMore is for those who may run only the tool. They have answered sudo
// already, and without a word the same question looks like a wrong password.
func onceMore(to, tool string) string {
	return "sudo -n -l" + to + " " + tool + ` >/dev/null 2>&1 || echo "If sudo asks again, it did not keep the password."; `
}

// The sudo of Ubuntu since 25.10 tells only the program that it has started about
// the end of the terminal. su ignores that, and what runs behind it would stay
// for good. So a shell between them passes the hangup on.
const passHangup = `trap "trap '' HUP; kill -HUP 0; wait" HUP; trap "kill 0" INT; exec 3<&0; %s <&3 3<&- & wait $!`

// whileConnected is for a shell behind su that nothing tells about the end of the
// terminal. It gets the number of the process that it was started from, which is
// the one of the SSH server for this connection, and looks whether that is there.
// Systems without /proc have another sudo, which ends what it has started.
const whileConnected = `trap "trap '' HUP; kill -HUP 0; wait" HUP; trap "kill 0" INT; exec 3<&0; %s <&3 3<&- & p=$!; ` +
	`w=; [ -d /proc/$1 ] && { while sleep 5; do [ -d /proc/$1 ] || { kill -HUP $$; exit; }; done </dev/null >/dev/null 2>&1 3<&- & w=$!; }; wait $p; s=$?; kill $w 2>/dev/null; exit $s`

// quoted is for commands in commands. Every shell reads it the same, also fish,
// for which a backslash means something between single quotes.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'" }

// beside opens a tab that runs one command on the server of another one.
// Whoever has signed in there does not type the same passwords again.
func (a *App) beside(tab, name, command string) (TabInfo, error) {
	t, err := a.tab(tab)
	if err != nil {
		return TabInfo{}, err
	}
	i, known := t.info(), t.tabSecrets()
	s := i.Session
	if s.Protocol != model.ProtoSSH {
		return TabInfo{}, errors.New("this needs an SSH session")
	}
	get := func(k string) *string {
		if v, ok := known.Get(k); ok {
			return &v
		}
		return nil
	}
	t.mu.Lock()
	s.Username = or(s.Username, t.user) // one that the saved session does not have
	t.mu.Unlock()
	p := Passwords{Login: get(transport.PasswordKey(&s)), Proxy: get(transport.ProxyKey(&s)), Code: get(transport.CodeKey(&s))}
	s.Name = name + " · " + s.Name
	// Tunnels and the steps of the sign-in belong to the first terminal.
	s.LoginSteps, s.SSH.Forwards, s.SSH.Env = nil, nil, nil
	s.SSH.ForwardX11, s.SSH.ForwardAgent, s.SSH.NoPTY = false, false, false
	s.AutoReconnect = false
	s.SSH.Command = command
	out, err := a.ConnectOnce(s, p, i.Private)
	if err != nil {
		return out, err
	}
	made, err := a.tab(out.ID)
	if err != nil {
		return out, err
	}
	made.mu.Lock()
	made.alike = true
	made.mu.Unlock()
	// What was typed for a jump host or for a key. Both are known by their
	// address or file, and stay in memory as they do in the first terminal.
	own := made.tabSecrets()
	t.supplied.Range(func(k, v any) bool {
		if x := k.(string); strings.HasPrefix(x, "session:jump:") || strings.HasPrefix(x, "key:") {
			own.Remember(x, v.(string))
		}
		return true
	})
	// The very key that was accepted once for the connection on screen.
	t.accepted.Range(func(k, v any) bool {
		made.vouched.Store(k, v)
		return true
	})
	return out, nil
}

// besideSecrets has the passwords of the jump hosts too. They are read when a
// connection is made, so that one that leads elsewhere by now gets none.
type besideSecrets struct {
	transport.Secrets
	saved transport.Secrets
}

func (s besideSecrets) Get(k string) (string, bool) {
	if v, ok := s.Secrets.Get(k); ok || !strings.HasPrefix(k, "session:") {
		return v, ok
	}
	return s.saved.Get(k)
}
