package desktop

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

var protocols = []string{"ssh", "telnet", "telnets", "serial", "sftp", "ftp", "ftps", "raw", "rlogin", "ssh1", "local"}

func address(proto, input string) (model.Session, error) {
	s := model.Session{Protocol: proto}
	input = strings.TrimSpace(input)
	if proto == "serial" && !strings.Contains(input, "://") {
		s.Name = input
		s.Serial.Device = input
		s.Serial.Baud = 9600
		if input == "" {
			return s, errors.New("Enter a serial device")
		}
		return s, nil
	}
	if input == "" || strings.ContainsAny(input, " \r\n\t") {
		return s, errors.New("Enter a host, user@host or user@host:port")
	}
	if strings.Contains(input, "://") {
		proto, input, _ = strings.Cut(input, "://")
		s.Protocol = strings.ToLower(proto)
	}
	if !slices.Contains(protocols, s.Protocol) || s.Protocol == "local" || s.Protocol == "serial" {
		return s, errors.New("Choose a network protocol, or open a local shell or serial console separately")
	}
	prefix, host, ok := strings.Cut(input, "@")
	if !ok {
		host = prefix
		prefix = ""
	} else {
		prefix += "@"
	}
	if net.ParseIP(host) != nil && strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	v, err := url.Parse(s.Protocol + "://" + prefix + host)
	if err != nil || v.Hostname() == "" || v.Path != "" || v.RawQuery != "" || v.Fragment != "" || strings.HasSuffix(v.Host, ":") {
		return s, errors.New("Invalid address or port")
	}
	if _, ok := v.User.Password(); ok {
		return s, errors.New("Enter your password in the sign-in prompt")
	}
	if v.User != nil {
		s.Username = v.User.Username()
	}
	if strings.ContainsAny(s.Username, "\r\n\x00") {
		return s, errors.New("Invalid username")
	}
	s.Name = v.Hostname()
	s.Host = v.Hostname()
	s.Port = model.DefaultPort(s.Protocol)
	if v.Port() != "" {
		s.Port, err = strconv.Atoi(v.Port())
		if err != nil || s.Port <= 0 || s.Port > 65535 {
			return s, errors.New("The port must be between 1 and 65535")
		}
	}
	if s.Port == 0 {
		return s, errors.New("Include the destination port after the host")
	}
	return s, nil
}

func (u *UI) connect() {
	s, err := address(u.proto, u.quick.Text())
	if err != nil {
		u.problem(err)
		return
	}
	u.openFromLauncher(s)
	u.quick.SetText("")
}

func (u *UI) quickConnect() {
	u.cast = nil
	if u.current() != nil {
		d := u.show("Quick connect")
		d.quick = true
		u.focus = &u.quick
		u.placement = 0
	} else {
		u.wants(&u.quick)
	}
}

func (u *UI) local(s transport.LocalShell) {
	u.openFromLauncher(model.Session{Name: s.Name, Protocol: "local", Local: model.LocalOptions{Command: s.Command, Args: s.Args}})
}

func (u *UI) defaultShell() {
	if len(u.state.Shells) == 0 {
		u.toast("Local shells unavailable")
		return
	}
	u.local(u.state.Shells[0])
}

func (u *UI) shells() {
	d := u.menu("Local shells")
	for _, s := range u.state.Shells {
		d.item("shell", s.Name, s.Command, func() { u.finish(d); u.local(s) })
	}
	d.item("add", "Custom command", "Choose a program, arguments and working directory", func() { u.finish(d); u.session(model.Session{Protocol: "local"}) })
}

func (u *UI) sessionByID(id string) *model.Session {
	for i := range u.state.Sessions {
		if u.state.Sessions[i].ID == id {
			return &u.state.Sessions[i]
		}
	}
	return nil
}

func summary(s model.Session) string {
	switch s.Protocol {
	case "serial":
		return s.Serial.Device + "  ·  " + digits(s.Serial.Baud) + " baud"
	case "local":
		return first(s.Local.Command, "Local shell")
	}
	target := s.Host
	if s.Username != "" {
		target = s.Username + "@" + target
	}
	if s.Port != 0 && s.Port != model.DefaultPort(s.Protocol) {
		target += ":" + digits(s.Port)
	}
	return strings.ToUpper(s.Protocol) + "  ·  " + target
}

func firstIf(ok bool, a, b string) string {
	if ok {
		return a
	}
	return b
}

func (u *UI) tabMenu() {
	d := u.menu("Open tabs")
	for j, w := range u.spaces {
		for i, t := range w.tabs {
			d.item("sessions", t.title(), w.name+"   ·   "+t.info.State, func() { u.finish(d); u.space = j; u.cast = nil; u.selectTab(i) })
		}
	}
}

func (u *UI) addSpace() {
	u.spaces = append(u.spaces, &space{name: "Workspace " + digits(len(u.spaces)+1)})
	u.space = len(u.spaces) - 1
	u.quickConnect()
	u.scheduleSave()
}

func (u *UI) workspaces() {
	d := u.show("Workspaces")
	for i, w := range u.spaces {
		d.item("grid", w.name, fmt.Sprintf("%d tabs", len(w.tabs)), func() {
			u.finish(d)
			u.space = i
			u.home = false
			u.cast = nil
			u.refocus()
			u.scheduleSave()
		})
	}
	d.item("add", "New workspace", "Ctrl+4", func() { u.finish(d); u.addSpace() })
	w := u.spaces[u.space]
	d.item("edit", "Rename workspace", "", func() {
		q := u.show("Rename workspace")
		f := q.edit("Name", w.name, "")
		q.ok("Save", func() error { w.name = first(f.value(), w.name); u.scheduleSave(); u.finish(d); return nil })
	})
	if len(u.spaces) > 1 {
		d.item("close", "Close workspace", "", func() {
			u.confirm("Close "+w.name+"?", "All sessions in this workspace will disconnect.", "Close workspace", func() {
				u.finish(d)
				for _, t := range w.tabs {
					u.a.CloseTab(t.info.ID)
				}
				u.spaces = slices.Delete(u.spaces, u.space, u.space+1)
				u.space = 0
				u.home = false
				u.cast = nil
				u.refocus()
				u.scheduleSave()
			})
		})
	}
}
