package desktop

import (
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// localPort proposes a port of this computer that leads to one elsewhere: a
// free one that is easy to recognize.
func localPort(dest int, free func(int) bool) int {
	at := map[int]int{22: 2222, 80: 8080, 443: 8443, 3389: 13389, 5900: 15900}[dest]
	if at == 0 {
		at = firstInt(dest < 1024, dest+10000, dest)
	}
	for n := at; n < at+50 && n < 65536; n++ {
		if free(n) {
			return n
		}
	}
	return at
}

func portIsFree(n int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(n)))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func hostPort(host string, port int) string {
	return net.JoinHostPort(first(host, "localhost"), strconv.Itoa(port))
}

// leads says what a tunnel is for, in the words of its user.
func leads(f model.PortForward, server string) (title, how string) {
	here := hostPort(f.BindHost, f.BindPort)
	switch f.Kind {
	case "dynamic":
		return first(f.Name, "SOCKS proxy via "+server), "SOCKS proxy at " + here + " on this computer"
	case "remote":
		return first(f.Name, "This computer, seen from "+server), hostPort(f.BindHost, f.BindPort) + " on " + server + " leads to " + hostPort(f.DestHost, f.DestPort)
	}
	return first(f.Name, hostPort(f.DestHost, f.DestPort)), here + " on this computer leads to " + hostPort(f.DestHost, f.DestPort)
}

// tunnels leads ports of this computer to what only a server can reach.
func (u *UI) tunnels(t *tab) {
	d := u.show("SSH tunneling · " + t.title())
	d.width, d.no = 692, "Done"
	server := t.title()
	x := model.PortForward{Kind: "local"}
	previousKind := x.Kind
	var (
		open    []transport.ForwardStatus
		readAt  time.Time
		reading bool
		adding  = len(t.info.Session.SSH.Forwards) == 0
		looked  bool
		save    bool
		failed  string
		free    = map[int]int{}
	)
	read := func() {
		if reading {
			return
		}
		reading = true
		go func() {
			l, err := u.a.Tunnels(t.info.ID)
			u.post(func() {
				reading, readAt = false, time.Now()
				if err == nil {
					open = l
				}
				if !looked {
					looked, adding = true, adding && len(open) == 0
				}
			})
		}()
	}
	read()
	do := func(work func() error, then func()) {
		failed = ""
		go func() {
			err := work()
			u.post(func() {
				if err != nil {
					failed = sentence(err.Error()) + "."
				} else if then != nil {
					then()
				}
				read()
			})
		}()
	}
	suggest := func(dest int) int {
		if dest <= 0 {
			return 0
		}
		if free[dest] == 0 {
			free[dest] = localPort(dest, portIsFree)
		}
		return free[dest]
	}
	d.body = func(f *form) {
		live := t.info.State == "open"
		if at := readAt.Add(1500 * time.Millisecond); live && !reading && !readAt.IsZero() {
			if f.gtx.Now.After(at) {
				read()
			}
			f.wakeAt(at)
		}
		f.note("A tunnel carries TCP connections through this SSH session. The server must allow tunneling. Disconnecting stops the tunnel.")
		if !live {
			f.warns("The session is not connected.")
			return
		}
		saved := u.sessionByID(t.info.Session.ID)
		row := func(p model.PortForward, s *transport.ForwardStatus) {
			f.box(func(f *form) {
				title, how := leads(p, server)
				y := f.next(38)
				if s == nil {
					f.ringDot(f.x+5, y+10)
				} else {
					f.glow(f.x+5, y+10, firstInk(s.LastError != "", f.warn, f.up))
				}
				var list []btn
				if s == nil {
					list = append(list, btn{name: "Start", fn: func() { do(func() error { return u.a.StartTunnel(t.info.ID, p, false) }, nil) }})
				} else {
					if p.Kind != "remote" {
						local := hostPort(firstIf(p.BindHost == "0.0.0.0", "", p.BindHost), p.BindPort)
						list = append(list, btn{name: "Copy address", tip: local, fn: func() { u.copy(local) }})
					}
					list = append(list, btn{name: "Stop", fn: func() { do(func() error { return u.a.StopTunnel(t.info.ID, p.ID) }, nil) }})
				}
				if saved != nil && slices.ContainsFunc(saved.SSH.Forwards, func(v model.PortForward) bool { return v.ID == p.ID }) {
					list = append(list, btn{icon: "trash", tip: "Forget it. It is saved with the session", fn: func() {
						u.confirm("Forget "+title+"?", "It is no longer kept with the session.", "Forget it", func() {
							v := clone(*saved)
							v.SSH.Forwards = slices.DeleteFunc(v.SSH.Forwards, func(v model.PortForward) bool { return v.ID == p.ID })
							do(func() error {
								if s != nil {
									_ = u.a.StopTunnel(t.info.ID, p.ID)
								}
								_, err := u.a.SaveSession(v, app.Passwords{})
								return err
							}, nil)
						})
					}})
				}
				right := f.x + f.w
				for _, b := range slices.Backward(list) {
					w := f.widthOf(b)
					f.press(b, right-w, y+4, w, 29)
					right -= w + 6
				}
				f.label(f.x+18, y, right-f.x-24, 20, 13, f.fg, title, font.Medium)
				f.small(f.x+18, y+19, right-f.x-24, 19, f.sub, how)
				if s != nil && s.Connections > 0 {
					f.small(f.x+18, f.next(17), f.w-18, 17, f.sub, capital(many(int(s.Connections), "connection", "connections"))+" so far, "+digits(int(s.Open))+" open now, "+size(s.BytesOut)+" sent, "+size(s.BytesIn)+" received")
				}
				if s != nil && s.LastError != "" {
					f.gap = 4
					f.warns(sentence(s.LastError) + ".")
				}
			})
		}
		if saved != nil {
			for _, p := range saved.SSH.Forwards {
				if !slices.ContainsFunc(open, func(s transport.ForwardStatus) bool { return s.ID == p.ID }) {
					row(p, nil)
				}
			}
		}
		for i := range open {
			row(open[i].PortForward, &open[i])
		}
		if !adding {
			if failed != "" {
				f.fails(failed)
			}
			f.button(btn{name: "Add tunnel…", icon: "plus", fn: func() { adding, failed, x = true, "", model.PortForward{Kind: "local"} }})
			return
		}
		f.seg("Tunnel type", &x.Kind, options("local", "Local tunnel", "dynamic", "SOCKS proxy", "remote", "Remote tunnel"))
		if previousKind != x.Kind {
			// A public listener must never carry over to a different endpoint.
			previousKind = x.Kind
			x, save, failed = model.PortForward{Kind: x.Kind}, false, ""
			d.k.clear()
			d.k = newKeep()
			d.next()
			u.wake()
			return
		}
		ready := false
		var then string
		sug := 0
		start := func() {
			if !ready {
				return
			}
			p := x
			p.DestHost = strings.TrimSpace(p.DestHost)
			if p.BindPort == 0 {
				p.BindPort = first1(sug, 8080)
			}
			if p.Kind == "remote" && p.DestHost == "" {
				p.DestHost = "localhost"
			}
			if p.Kind == "dynamic" {
				p.DestHost, p.DestPort = "", 0
			}
			keep := save && saved != nil
			do(func() error { return u.a.StartTunnel(t.info.ID, p, keep) }, func() {
				adding, x, save = false, model.PortForward{Kind: "local"}, false
				clear(free)
			})
		}
		port := func(f *form, label string, p *int, hint int) {
			f.port(label, p, opt{hint: firstIf(hint > 0, digits(hint), ""), submit: start})
		}
		switch x.Kind {
		case "local":
			sug = suggest(x.DestPort)
			f.row(flex(1, 220, func(f *form) {
				f.text("Destination seen from the SSH server", &x.DestHost, opt{mono: true, hint: "10.0.0.5, or localhost for " + server + " itself", focus: true, submit: start})
			}), fix(104, func(f *form) { port(f, "Service port", &x.DestPort, 443) }), fix(150, func(f *form) { port(f, "Local port", &x.BindPort, first1(sug, 8443)) }))
			ready = strings.TrimSpace(x.DestHost) != "" && x.DestPort > 0
			at := hostPort("", first1(x.BindPort, sug))
			if ready {
				then = "Connect your client to " + at + ". Traffic goes through " + server + " to " + hostPort(x.DestHost, x.DestPort) + ". Use the destination service’s normal security checks."
			} else {
				then = "Example — browser on this computer → localhost:8443 → SSH server → device web interface at 10.0.0.5:443. SSH encrypts the hop to the server."
			}
		case "dynamic":
			sug = suggest(1080)
			f.row(fix(150, func(f *form) { port(f, "Local port", &x.BindPort, sug) }), flex(1, 10, func(*form) {}))
			ready = true
			then = "Set the SOCKS5 proxy in your client to " + hostPort("", first1(x.BindPort, sug)) + ". Only clients configured to use the proxy send their TCP connections through " + server + "."
		default:
			sug = first1(x.DestPort, 0)
			f.row(flex(1, 200, func(f *form) {
				f.text("Destination seen from this computer", &x.DestHost, opt{mono: true, hint: "localhost for this computer itself", submit: start})
			}), fix(104, func(f *form) { port(f, "Service port", &x.DestPort, 8080) }), fix(150, func(f *form) { port(f, "SSH server port", &x.BindPort, first1(sug, 8080)) }))
			ready = x.DestPort > 0
			then = "A client on " + server + " connects to " + hostPort("", first1(x.BindPort, first1(sug, 8080))) + ". Your computer connects to " + hostPort(x.DestHost, first1(x.DestPort, 8080)) + " on its behalf."
		}
		if err := f.k.problem(); err != nil {
			ready, then = false, err.Error()+"."
		}
		f.note(then)
		who := options("", firstIf(x.Kind == "remote", "Only "+server+" itself", "Only this computer"), "0.0.0.0", firstIf(x.Kind == "remote", "Everyone who reaches "+server, "Everyone who reaches this computer"))
		f.row(flex(1, 200, func(f *form) { f.pick("Who can use it", &x.BindHost, who) }), flex(1, 180, func(f *form) { f.text("Name", &x.Name, opt{hint: "Optional", submit: start}) }))
		if x.BindHost != "" {
			f.warns("Anyone who can reach this port can use the tunnel without signing in to SSH. The destination may still require a login.")
		}
		if saved != nil {
			f.toggle("Keep it with the session, and open it whenever I connect", &save)
			if save {
				f.profileWarning("Saved tunnel addresses are")
			}
		}
		if failed != "" {
			f.fails(failed)
		}
		list := []btn{{name: "Start tunnel", pri: true, off: !ready, fn: start}}
		if len(open) > 0 || saved != nil && len(saved.SSH.Forwards) > 0 {
			list = append(list, btn{name: "Not now", fn: func() { adding, failed = false, "" }})
		}
		f.buttons(list...)
	}
}

func first1(a, b int) int { return firstInt(a > 0, a, b) }
