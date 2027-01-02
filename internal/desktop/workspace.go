package desktop

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

// protocols are those that can be chosen, with their names.
var protocols = []struct{ id, name string }{
	{"ssh", "SSH"}, {"telnet", "Telnet"}, {"telnets", "Telnet over TLS"}, {"serial", "Serial"}, {"local", "Local shell"}, {model.ProtoKube, "Kubernetes"},
	{"sftp", "SFTP, files only"}, {"scp", "SCP, files only"}, {"ftps", "FTP over TLS"}, {"ftp", "FTP"}, {"ssh1", "SSH-1"}, {"rlogin", "RLogin"}, {"raw", "Raw TCP"},
}

func protocolName(id string) string {
	for _, p := range protocols {
		if p.id == id {
			return p.name
		}
	}
	return id
}

// protocolsFor leaves out what the administrator has turned off, unless it is
// chosen already.
func (u *UI) protocolsFor(now string) []option {
	var out []option
	for _, p := range protocols {
		off := p.id == "local" && u.isOff("localShells") || p.id == model.ProtoKube || // an inventory finds these
			slices.Contains([]string{"telnet", "ftp", "ssh1", "rlogin", "raw"}, p.id) && u.isOff("insecureProtocols")
		if u.security.Strict() && !model.UsesSSH(p.id) && p.id != model.ProtoSerial {
			off = true
		}
		if p.id == now || !off {
			out = append(out, option{value: p.id, name: p.name})
		}
	}
	return out
}

func (u *UI) isOff(what string) bool { return slices.Contains(u.state.Policy.Off, what) }

// showTool tells whether a tool is offered: the administrator can turn it off,
// and a layout can leave it out.
func (u *UI) showTool(id string) bool {
	switch {
	case u.isOff(id):
		return false
	case id == "files":
		t := u.current()
		return t == nil || !model.FilesOnly(t.info.Session.Protocol)
	case id == "automation":
		return !u.hideAutomation
	case id == "servers":
		return !u.hideServers
	case id == "history":
		return (!u.security.Strict() || u.historyPositions(u.current())) && u.preset != "admin"
	}
	return true
}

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
	if c, ok := typedCommand(input); ok {
		a, err := address(c.proto, c.to)
		if err == nil {
			a.Username = first(a.Username, c.user)
			if c.port != "" {
				a.Port, err = strconv.Atoi(c.port)
				if err != nil || a.Port <= 0 || a.Port > 65535 {
					return a, errors.New("The port must be between 1 and 65535")
				}
			}
		}
		return a, err
	}
	if input == "" || strings.ContainsAny(input, " \r\n\t") {
		return s, errors.New("Enter a host, user@host or user@host:port")
	}
	if strings.Contains(input, "://") {
		proto, input, _ = strings.Cut(input, "://")
		s.Protocol = strings.ToLower(proto)
	}
	if !known(s.Protocol) || s.Protocol == "local" || s.Protocol == model.ProtoKube || s.Protocol == "serial" {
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

// clientProtocols are the programs that people type before an address.
var clientProtocols = map[string]string{"ssh": "ssh", "telnet": "telnet", "sftp": "sftp", "rlogin": "rlogin", "ftp": "ftp", "putty": "ssh", "plink": "ssh"}

type clientCommand struct{ proto, to, user, port string }

// typedCommand reads what is typed or pasted from habit: ssh -p 2222 ops@sw1,
// telnet sw1 2001, putty -telnet sw1. An option that it does not know could
// matter, and a command to run there does, so it leaves such a line alone.
func typedCommand(input string) (c clientCommand, ok bool) {
	words := strings.Fields(input)
	if len(words) < 2 {
		return c, false
	}
	name := strings.TrimSuffix(strings.ToLower(words[0]), ".exe")
	if c.proto, ok = clientProtocols[name]; !ok {
		return c, false
	}
	putty := name == "putty" || name == "plink"
	for i := 1; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") {
			switch {
			case c.to == "":
				c.to = w
			case c.port == "" && (putty || c.proto == "telnet") && strings.Trim(w, "0123456789") == "":
				c.port = w
			default:
				return c, false
			}
			continue
		}
		if p := strings.ToLower(w[1:]); putty && slices.Contains([]string{"ssh", "telnet", "rlogin", "raw"}, p) {
			c.proto = p
			continue
		}
		var into *string
		switch {
		case strings.HasPrefix(w, "-l"):
			into = &c.user
		case strings.HasPrefix(w, "-p") && !putty && c.proto != "sftp" || strings.HasPrefix(w, "-P") && (putty || c.proto == "sftp"):
			into = &c.port
		default:
			return c, false
		}
		if *into = w[2:]; *into == "" {
			if i++; i == len(words) {
				return c, false
			}
			*into = words[i]
		}
	}
	return c, c.to != ""
}

func known(proto string) bool {
	return slices.ContainsFunc(protocols, func(p struct{ id, name string }) bool { return p.id == proto })
}

func (u *UI) sessionByID(id string) *model.Session {
	for i := range u.state.Sessions {
		if id != "" && u.state.Sessions[i].ID == id {
			return &u.state.Sessions[i]
		}
	}
	return nil
}

// summary says where a session goes.
func summary(s model.Session) string {
	switch s.Protocol {
	case "serial":
		return s.Serial.Device + ", " + digits(s.Serial.Baud) + " baud"
	case "local":
		return first(s.Local.Command, "Local shell")
	case model.ProtoKube:
		return s.Kube.Namespace + "/" + s.Kube.Workload
	}
	return target(s)
}

// target is the address of a session, with what differs from the usual.
func target(s model.Session) string {
	to := s.Host
	if s.Username != "" {
		to = s.Username + "@" + to
	}
	if s.Port != 0 && s.Port != model.DefaultPort(s.Protocol) {
		to += ":" + digits(s.Port)
	}
	return to
}

// called is the name of a connection that was opened by its address.
func called(s model.Session) string {
	if s.Name != "" && s.Name != s.Host {
		return s.Name
	}
	if s.Host != "" {
		return target(s)
	}
	return first(s.Serial.Device, "Shell")
}

// addressOf tells connections apart that are not saved.
func addressOf(s model.Session) string {
	switch s.Protocol {
	case "serial":
		return "serial " + s.Serial.Device
	case "local":
		return "local " + s.Name
	case model.ProtoKube:
		b, _ := json.Marshal(s.Kube)
		return "kube " + string(b)
	}
	port := s.Port
	if port == 0 {
		port = model.DefaultPort(s.Protocol)
	}
	return s.Protocol + " " + s.Username + "@" + strings.ToLower(s.Host) + " " + digits(port)
}

// recents are the latest connections. Those that are not saved have no ID.
func (u *UI) recents() []model.Session {
	var out []model.Session
	for _, r := range u.state.Recent {
		if r.Session != nil {
			s := *r.Session
			s.ID = ""
			out = append(out, s)
		} else if s := u.sessionByID(r.ID); s != nil {
			out = append(out, *s)
		}
	}
	return out
}

var levelWord = regexp.MustCompile(`^crit(?:icality)?(?::|>=|=)(\d+)$`)

// fits tells whether a session matches the words of a filter. crit:7 finds
// those with 7 and higher, crit:0 those without a level.
func fits(s *model.Session, words []string) bool {
	text := strings.ToLower(strings.Join(append([]string{s.Name, s.Host, s.Folder, s.Username, s.Serial.Device}, s.Tags...), " "))
	for _, w := range words {
		if m := levelWord.FindStringSubmatch(w); m != nil {
			n, _ := strconv.Atoi(m[1])
			if n > 0 && s.Criticality < n || n == 0 && s.Criticality != 0 {
				return false
			}
		} else if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// looksLikeAddress tells an address from the name of a session.
func looksLikeAddress(s string) bool {
	if s = strings.TrimSpace(s); strings.Trim(s, "0123456789.") == "" {
		return net.ParseIP(s) != nil // not the start of one
	}
	return strings.ContainsAny(s, "@:.") && !slices.ContainsFunc(strings.Fields(strings.ToLower(s)), levelWord.MatchString)
}

// savedAs are the saved sessions that a typed address stands for: the same
// host, port and protocol, and the same user if one was typed. They know the
// login, and that a device is in production.
func (u *UI) savedAs(a model.Session) []model.Session {
	port := func(s model.Session) int { return firstInt(s.Port != 0, s.Port, model.DefaultPort(s.Protocol)) }
	var out []model.Session
	for _, s := range u.state.Sessions {
		if s.Protocol == a.Protocol && sameName(s.Host, a.Host) && port(s) == port(a) && (a.Username == "" || a.Username == s.Username) {
			out = append(out, s)
		}
	}
	return out
}

// calls tells whether a text is the whole name or host of a session. sw1 is not
// meant for sw10.
func calls(s model.Session, text string) bool {
	text = strings.TrimSpace(text)
	return sameName(s.Name, text) || sameName(s.Host, text)
}

// plainly is a command for a shell that makes the same connection.
func plainly(s model.Session) string {
	to := s.Host
	if s.Username != "" {
		to = s.Username + "@" + to
	}
	port := ""
	if s.Port != 0 && s.Port != 22 {
		port = "-p " + digits(s.Port) + " "
	}
	// Names from an import could hold anything.
	if strings.HasPrefix(to, "-") || strings.IndexFunc(to, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_.@%+-", r))
	}) >= 0 {
		to = "-- '" + strings.ReplaceAll(to, "'", `'\''`) + "'"
	}
	return "ssh " + port + to
}

// startShell opens a shell of this computer, the first one without a name.
func (u *UI) startShell(name, side string, private bool) {
	for _, s := range u.state.Shells {
		if name == "" || s.Name == name {
			u.launchAt(model.Session{Name: s.Name, Protocol: "local", Local: model.LocalOptions{Command: s.Command, Args: s.Args}}, private, side)
			return
		}
	}
	u.say("Local shells are not available here.", true)
}

// ---- workspaces

func (u *UI) freeName() string {
	for n := 1; ; n++ {
		name := "Workspace " + digits(n)
		if !slices.ContainsFunc(u.spaces, func(w *space) bool { return w.name == name }) {
			return name
		}
	}
}

func (u *UI) addSpace() *space {
	w := &space{name: u.freeName()}
	u.spaces = append(u.spaces, w)
	u.showSpace(len(u.spaces) - 1)
	return w
}

func (u *UI) showSpace(i int) {
	if i < 0 || i >= len(u.spaces) {
		return
	}
	if u.comparing() {
		u.hideCompare()
	}
	u.space = i
	if t := u.front(); t != nil {
		t.unread, t.alert, t.silent = false, false, time.Time{}
	}
	u.refocus()
	u.scheduleSave()
}

func (u *UI) stepSpace(by int) { u.showSpace((u.space + by + len(u.spaces)) % len(u.spaces)) }

func names(list []string, most int) string {
	if len(list) > most {
		return strings.Join(list[:most], ", ") + " and " + digits(len(list)-most) + " more"
	}
	return strings.Join(list, ", ")
}

// closeSpace closes a workspace with everything in it. The last one is
// replaced by an empty one.
func (u *UI) closeSpace(w *space) {
	run := func() {
		i := slices.Index(u.spaces, w)
		if i < 0 {
			return
		}
		here := u.ws()
		u.spaces = slices.Delete(u.spaces, i, i+1)
		if len(u.spaces) == 0 {
			u.spaces = []*space{{name: "Workspace 1"}}
		}
		if k := slices.Index(u.spaces, here); k >= 0 {
			u.space = k
		} else {
			u.space = max(0, i-1)
		}
		for _, t := range w.all() {
			if !t.blank {
				u.remove(t.info.ID)
				u.a.CloseTab(t.info.ID)
			}
		}
		u.refocus()
		u.scheduleSave()
	}
	var busy []string
	for _, t := range w.all() {
		if !t.blank && t.info.State == "open" {
			busy = append(busy, t.title())
		}
	}
	if len(busy) == 0 {
		run()
		return
	}
	u.confirmDanger("Close "+w.name+"?", firstIf(len(busy) == 1, "This connection is", "These "+digits(len(busy))+" connections are")+" still open and will be closed: "+names(busy, 6)+".", "Close all of it", run)
}

func (u *UI) renameSpace(w *space) {
	u.askText("Rename the workspace", "Name", w.name, func(v string) { w.name = first(v, w.name); u.scheduleSave() })
}

func (u *UI) spaceMenu(w *space) {
	i := slices.Index(u.spaces, w)
	items := []entry{
		{name: "Rename…", icon: "edit", run: func() { u.renameSpace(w) }},
		{name: "New workspace", icon: "plus", keys: u.keysFor("new-space"), run: func() { u.addSpace() }},
		ruleLine,
		{name: "Close", icon: "x", keys: firstIf(i == u.space, u.keysFor("close-space"), ""), run: func() { u.closeSpace(w) }},
	}
	if slices.ContainsFunc(u.spaces, func(x *space) bool { return x != w && x.root == nil }) {
		items = append(items, entry{name: "Close the empty ones", run: func() {
			for _, x := range slices.Clone(u.spaces) {
				if x != w && x.root == nil {
					u.closeSpace(x)
				}
			}
		}})
	}
	u.openMenu(items...)
}

// sendTo moves a tab to another workspace, or to a new one.
func (u *UI) sendTo(t *tab, w *space) {
	i := u.spaceOf(t)
	if i < 0 || u.spaces[i] == w {
		return
	}
	u.spaces[i].take(t)
	if w == nil {
		w = u.addSpace()
	}
	u.put(w, t, "")
	u.refocus()
	u.scheduleSave()
}

// closeOthers closes everything in the workspace but the tab in front.
func (u *UI) closeOthers() {
	w := u.ws()
	var busy []string
	var others []*tab
	for _, t := range w.all() {
		if t == w.focus {
			continue
		}
		others = append(others, t)
		if !t.blank && t.info.State == "open" {
			busy = append(busy, t.title())
		}
	}
	run := func() {
		for _, t := range others {
			u.shut(t)
		}
	}
	if len(busy) == 0 {
		run()
		return
	}
	u.confirmDanger("Close all other tabs?", "Still connected: "+names(busy, 8)+".", "Close them", run)
}

// shut closes a tab without a question.
func (u *UI) shut(t *tab) {
	if t.blank {
		u.drop(t)
	} else {
		u.a.CloseTab(t.info.ID)
	}
}

// openAll opens several sessions. Many at once are worth a question.
func (u *UI) openAll(list []model.Session, fresh bool) {
	run := func() {
		if fresh {
			u.addSpace()
		}
		w := u.ws()
		alone := !slices.ContainsFunc(w.all(), func(t *tab) bool { return !t.blank })
		var tabs []*tab
		for _, s := range list {
			if t := u.launch(s, false); t != nil {
				tabs = append(tabs, t)
			}
		}
		// With nothing else there, they all get the same room.
		if alone && len(tabs) > 2 && len(w.all()) == len(tabs) {
			w.focus = tabs[0]
			how := "grid"
			if len(tabs) < 4 {
				how = u.few(len(tabs))
			}
			list := single(w.tiles())
			slices.SortStableFunc(list, func(a, b *node) int { return a.active.order - b.active.order })
			u.lay(w, list, how, usable)
			u.selectTab(tabs[0])
		}
	}
	if len(list) <= 6 {
		run()
		return
	}
	u.confirm("Open "+digits(len(list))+" sessions?", "Each of them connects at once.", "Open all "+digits(len(list)), run)
}

// set changes the settings. They are there at once and are saved a moment
// later, so that a slider does not write a file for every step.
func (u *UI) set(change func(s *model.Settings)) {
	before := u.state.Settings
	if u.before == nil {
		u.before = &before
	}
	after := clone(before)
	change(&after)
	after = u.security.Settings(after)
	u.state.Settings = after
	u.setAt = time.Now().Add(200 * time.Millisecond)
	u.applyLook()
	for _, t := range u.tabs {
		t.restyle()
	}
	u.wake()
}

func (u *UI) saveSettings() {
	if u.before == nil || u.a == nil {
		return
	}
	before := *u.before
	u.before = nil
	if err := u.a.ChangeSettings(before, u.state.Settings); err != nil {
		u.problem(err)
		u.changed()
	}
}

func clone[T any](v T) T {
	var out T
	b, _ := json.Marshal(v)
	_ = json.Unmarshal(b, &out)
	return out
}

// edit changes saved sessions.
func (u *UI) edit(ids []string, p app.SessionPatch, done string) {
	u.task(func() error {
		err := u.a.EditSessions(ids, p)
		if err == nil && done != "" {
			u.post(func() { u.toast(done) })
		}
		return err
	})
}
