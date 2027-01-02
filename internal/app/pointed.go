package app

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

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
	if r.Size, r.Dir = i.Size(), i.IsDir(); read && i.Mode().IsRegular() {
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
		if f.Kind == "local" && f.DestPort == port && strings.EqualFold(f.DestHost, host) && f.BindHost == at {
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
		return "", err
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
// docker exec returns when its terminal is gone, but podman exec goes on. So
// the shell waits beside it, where the hangup reaches it at once. It is one
// line because csh takes no more.
const containerShell = `e() { %s </dev/null >/dev/null 2>&1; }; trap 'e; sleep 2; e; kill $p; exit' HUP; ` +
	`exec 3<&0; %s <&3 3<&- & p=$!; wait $p; s=$?; e; exit $s`

// Container is a tab of its own on the server of another one, with a shell in
// a container or with its logs. as are the steps in which the one in the other
// terminal became the user who runs the tool. It is an action of the window only.
func Container(a *App, tab, tool string, as []pointed.Turn, name string, logs bool) (TabInfo, error) {
	m := containerTool.FindStringSubmatch(tool)
	if m == nil || !containerName.MatchString(name) {
		return TabInfo{}, errors.New(name + " is no container")
	}
	from := ""
	if m[2] != "" { // the folder of one user can be closed to another
		from = "cd /; "
	}
	if logs {
		command, err := become(from+tool+" logs -f --tail 1000 "+name, as)
		if err != nil {
			return TabInfo{}, err
		}
		return a.beside(tab, name+" logs", command)
	}
	// A container keeps a shell whose terminal is gone, with all the rights
	// that it has. So the server ends what the shell has started when the tab
	// closes or the connection breaks.
	id := store.NewID()
	inside := quoted("command -v bash >/dev/null 2>&1 && exec bash; exec sh")
	script := func(tool, ends string) string {
		return fmt.Sprintf(containerShell, ends+" exec "+name+" sh -c "+quoted(fmt.Sprintf(insideEnd, id)),
			tool+" exec -it -e TERM=xterm-256color -e GIGAPUTTY_TAB="+id+" "+name+" sh -c "+inside)
	}
	// Nobody is there at the end to type a password again. So all of it runs as
	// the other user, and not only the tool. Where sudo allows no more than the
	// tool, this works as long as sudo remembers the password.
	command := "sh -c " + quoted(script(m[3], m[3]))
	switch to := strings.TrimPrefix(m[2], " -u "); m[1] {
	case "doas":
		as = append(slices.Clip(as), pointed.Turn{By: "doas", User: or(to, "root")})
	case "sudo":
		all, err := become(command, []pointed.Turn{{By: "sudo", User: or(to, "root")}})
		if err != nil {
			return TabInfo{}, err
		}
		command = "sh -c " + quoted("sudo -l"+m[2]+" sh >/dev/null && exec "+all+"; "+from+script(tool, "sudo -n"+m[2]+" "+m[3]))
	}
	command, err := become(command, as)
	if err != nil {
		return TabInfo{}, err
	}
	return a.beside(tab, name, command)
}

// become runs a command as the user that the steps lead to. Each step is the
// one that was typed, because a server often allows only one of them: many have
// no sudo, and others know no password of root. What asks for a password does
// so in the terminal, and only the server gets it.
func become(command string, as []pointed.Turn) (string, error) {
	for _, t := range slices.Backward(as) {
		if !userName.MatchString(t.User) {
			return "", errors.New(t.User + " is no user")
		}
		// The folder of one user can be closed to another.
		sudo := "sh -c " + quoted("cd /; PATH=$PATH:/usr/local/sbin:/usr/local/bin; "+command)
		su := "su " + t.User + ` "$@" -c ` + quoted("cd /; "+command)
		if t.Login {
			su = "su - " + t.User + ` "$@" -c ` + quoted(command)
		}
		// With -c of its own, su takes the terminal away from many users, and
		// then a shell learns neither the size of the tile nor its end. Behind
		// -- it belongs to the shell. Other systems than Linux have only that.
		const keep = `[ "$(uname)" = Linux ] && set -- --; `
		ask := keep + `[ "$(id -u)" = 0 ] || echo "su asks for the password of ` + t.User + ` on this server."; exec `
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
			command = "sh -c " + quoted(keep+"exec sudo "+su)
		case "su":
			command = "sh -c " + quoted(ask+su)
		default: // not seen
			if t.User != "root" {
				return "", errors.New("it is not known how to become " + t.User + " here")
			}
			command = "sh -c " + quoted(`if [ "$(id -u)" = 0 ]; then exec `+sudo+`; elif command -v sudo >/dev/null 2>&1; then exec sudo `+sudo+`; fi; `+ask+`su - root "$@" -c `+quoted(command))
		}
	}
	return command, nil
}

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
	if err == nil {
		made.mu.Lock()
		made.alike = true
		made.mu.Unlock()
	}
	return out, err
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
