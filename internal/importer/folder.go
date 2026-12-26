package importer

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"golang.org/x/text/encoding/htmlindex"
)

// entry is a line T:"Key"=value. T is S for text, D for a hexadecimal number,
// Z for a list, whose items are the indented lines that follow, and B for bytes
// in such lines.
type entry struct {
	kind, key, value string
	list             []string
}

var entryLine = regexp.MustCompile(`^([A-Z]):"([^"]+)"=(.*)$`)

func entries(data []byte) (out []entry) {
	for _, line := range strings.Split(text(data), "\n") {
		line = strings.TrimRight(line, "\r")
		if m := entryLine.FindStringSubmatch(line); m != nil {
			if m[1] == "D" {
				n, _ := strconv.ParseUint(m[3], 16, 32)
				m[3] = strconv.FormatUint(n, 10)
			}
			out = append(out, entry{kind: m[1], key: m[2], value: m[3]})
		} else if n := len(out); n > 0 && strings.HasPrefix(line, " ") {
			out[n-1].list = append(out[n-1].list, line[1:])
		}
	}
	return out
}

func isINI(name string) bool { return strings.EqualFold(filepath.Ext(name), ".ini") }
func stem(name string) string {
	return strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
}

// archive collects what one configuration holds, from a folder or a file.
type archive struct {
	*Result
	global  map[string]string            // options for all sessions
	ansi    map[string]string            // their 16 colors, when changed
	schemes map[string]map[string]string // colors by the name of the scheme
	used    []string                     // schemes of sessions, in order
	via     map[int]string               // jump hosts by the position of a session
	notes   []note
}

// note is a remark about one or more sessions.
type note struct {
	text  string
	names []string
}

func newArchive(r *Result) *archive {
	return &archive{Result: r, global: map[string]string{}, schemes: map[string]map[string]string{}, via: map[int]string{}}
}

func (a *archive) note(name, format string, v ...any) {
	t := fmt.Sprintf(format, v...)
	for i := range a.notes {
		if a.notes[i].text == t {
			a.notes[i].names = append(a.notes[i].names, name)
			return
		}
	}
	a.notes = append(a.notes, note{t, []string{name}})
}

// finish links the jump hosts and writes down what is left to say.
func (a *archive) finish() {
	a.link(a.via)
	for _, n := range a.notes {
		names := n.names[:min(4, len(n.names))]
		more := ""
		if k := len(n.names) - len(names); k > 0 {
			more = fmt.Sprintf(" and %d more", k)
		}
		a.warn("%s%s: %s", strings.Join(names, ", "), more, n.text)
	}
	for _, name := range a.used {
		if c := a.schemes[name]; c != nil {
			c = maps.Clone(c)
			maps.Copy(c, a.ansi)
			a.Themes = append(a.Themes, Theme{Name: name, Colors: c})
		}
	}
}

// options takes the settings that hold for all sessions.
func (a *archive) options(list []entry) {
	for _, e := range list {
		if e.kind == "B" && e.key == "ANSI Color RGB" {
			a.ansi = ansiColors(e.bytes())
		} else if e.value != "" {
			a.global[e.key] = e.value
		}
	}
}

func (a *archive) colors(list []entry) {
	for _, e := range list {
		if e.kind != "B" {
			continue
		}
		if c, ok := schemeColors(e.bytes()); ok {
			a.schemes[e.key] = c
		}
	}
}

func (e entry) bytes() []byte {
	b, _ := hex.DecodeString(strings.Join(strings.Fields(strings.Join(e.list, " ")), ""))
	return b
}

// schemeColors reads a scheme: four bytes, eight text colors and eight
// background colors, from the plain one to the one of reversed bold text.
func schemeColors(b []byte) (map[string]string, bool) {
	if len(b) != 68 {
		return nil, false
	}
	ink, back := rgb(b[4:]), rgb(b[36:])
	return map[string]string{"tink": ink, "term": back, "cur": ink, "curt": back}, ink != back
}

// ansiColors reads 16 colors, unless they are the ones of a new installation.
func ansiColors(b []byte) map[string]string {
	const fresh = "000000a0000000a000a0a0000000a0a000a000a0a0c0c0c0808080ff000000ff00ffff000000ffff00ff00ffffffffff"
	if len(b) != 64 {
		return nil
	}
	out, all := map[string]string{}, ""
	for i := range 16 {
		c := rgb(b[i*4:])
		all += c[1:]
		out["a"+strconv.Itoa(i)] = c
	}
	if all == fresh {
		return nil
	}
	return out
}

func rgb(b []byte) string { return fmt.Sprintf("#%02x%02x%02x", b[0], b[1], b[2]) }

func subfolder(at string, names ...string) string {
	list, _ := os.ReadDir(at)
	for _, d := range list {
		for _, n := range names {
			if d.IsDir() && strings.EqualFold(d.Name(), n) {
				return filepath.Join(at, d.Name())
			}
		}
	}
	return ""
}

// template tells the settings for new sessions from sessions. In a folder they
// are names like any other.
func template(folder, name string) bool {
	return folder == "" && templateName.MatchString(name)
}

var templateName = regexp.MustCompile(`(?i)^default(_\w+)?$`)

// INIFolder reads the configuration folder of a terminal program that keeps
// one .ini file per session in the folder Sessions, next to rule sets, button
// bars and host keys. A folder of session files alone will do as well.
func INIFolder(dir string) (Result, error) {
	r := newResult()
	a := newArchive(&r)
	if c := subfolder(dir, "Config"); c != "" && subfolder(c, "Sessions") != "" {
		dir = c
	} else if abs, err := filepath.Abs(dir); err == nil && strings.EqualFold(filepath.Base(abs), "Sessions") {
		dir = filepath.Dir(abs)
	}
	sessions := subfolder(dir, "Sessions")
	if sessions != "" {
		if k := subfolder(dir, "Keywords"); k != "" {
			r.ruleFiles(k)
		}
		if k := subfolder(dir, "KnownHosts", "Known Hosts", "Known_Hosts"); k != "" {
			r.hostKeyFiles(k)
		}
		r.buttonFiles(dir)
		for name, read := range map[string]func([]entry){"Global.ini": a.options, "SSH2.ini": a.options, "Color Schemes.ini": a.colors} {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err == nil {
				read(entries(data))
			}
		}
		if k := subfolder(dir, "Color Schemes"); k != "" {
			files, _ := filepath.Glob(filepath.Join(k, "*.ini"))
			for _, f := range files {
				if data, err := os.ReadFile(f); err == nil {
					a.colors(entries(data))
				}
			}
		}
	} else {
		sessions = dir
	}
	err := filepath.WalkDir(sessions, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isINI(p) || strings.HasPrefix(d.Name(), "__") {
			return err
		}
		folder := ""
		if rel, err := filepath.Rel(sessions, filepath.Dir(p)); err == nil && rel != "." {
			folder = filepath.ToSlash(rel)
		}
		if template(folder, stem(p)) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			r.warn("%v", err)
			return nil
		}
		a.session(folder, stem(p), entries(data))
		return nil
	})
	a.finish()
	if err == nil && r.empty() {
		err = errors.New("nothing to import was found in this folder")
	}
	return r, err
}

// Folders finds configuration folders that INIFolder can read where programs
// usually keep them.
func Folders() (out []string) {
	at := configPaths()
	home, _ := os.UserHomeDir()
	conf, _ := os.UserConfigDir()
	for _, p := range []string{
		filepath.Join(conf, "*", "Config"), filepath.Join(conf, "*", "*", "Config"),
		filepath.Join(home, ".*", "*", "Config"),
	} {
		found, _ := filepath.Glob(p)
		at = append(at, found...)
	}
	seen := map[string]bool{}
	for _, p := range at {
		p = filepath.Clean(p)
		s := subfolder(p, "Sessions")
		if s == "" || seen[strings.ToLower(p)] {
			continue
		}
		seen[strings.ToLower(p)] = true
		for _, f := range []string{"*.ini", "*/*.ini", "*/*/*.ini"} {
			if m, _ := filepath.Glob(filepath.Join(s, f)); len(m) > 0 {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

// session reads one session. Everything that has a counterpart here is taken
// over, the rest is noted.
func (a *archive) session(folder, name string, list []entry) {
	v := map[string]string{}
	z := map[string][]string{}
	for _, e := range list {
		v[e.key] = e.value
		z[e.key] = e.list
	}
	if v["Protocol Name"] == "" {
		a.note(name, "skipped, no protocol is named")
		return
	}
	proto, ok := protocol(v["Protocol Name"])
	if !ok {
		a.note(name, "skipped, protocol %s", v["Protocol Name"])
		return
	}
	num := func(k string) int { n, _ := strconv.Atoi(v[k]); return n }
	on := func(k string) bool { return v[k] == "1" }
	s := model.Session{ID: store.NewID(), Name: name, Folder: folder, Protocol: proto, Host: v["Hostname"], Username: v["Username"], Notes: strings.Join(z["Description"], "\n")}
	port := num("Port")
	switch proto {
	case model.ProtoSSH:
		port = num("[SSH2] Port")
	case model.ProtoSSH1:
		port = num("[SSH1] Port")
	case model.ProtoSerial:
		s.Host, port = "", 0
		s.Serial = a.serial(name, v)
	case model.ProtoLocal:
		s.Host, port = "", 0
	}
	if port != model.DefaultPort(proto) {
		s.Port = port
	}
	if s.Host == "" && proto != model.ProtoSerial && proto != model.ProtoLocal {
		a.note(name, "skipped, no host name")
		return
	}

	key := v["Identity Filename V2"]
	if on("Use Global Public Key") {
		key = a.global["Identity Filename V2"]
	}
	if f, _, _ := strings.Cut(key, "::"); f != "" && proto == model.ProtoSSH {
		if strings.Contains(f, "${") {
			a.note(name, "choose the key file again, %s is not known here", f)
		} else {
			s.SSH.IdentityFiles = []string{f}
		}
	}
	s.SSH.ForwardX11 = on("Forward X11")
	s.SSH.ForwardAgent = on("Enable Agent Forwarding")
	for _, kind := range []string{"local", "remote"} {
		key := "Port Forward Table V2"
		if kind == "remote" {
			key = "Reverse Forward Table V2"
		}
		for _, line := range z[key] {
			if strings.TrimSpace(line) == "" {
				continue
			}
			if f, ok := folderForward(kind, line); ok {
				s.SSH.Forwards = append(s.SSH.Forwards, f)
			} else {
				a.note(name, "cannot read port forwarding %s", line)
			}
		}
	}
	if f, ok := strings.CutPrefix(v["Firewall Name"], "Session:"); ok {
		a.via[len(a.Sessions)] = strings.ReplaceAll(f, `\`, "/")
	} else if f != "" && !strings.EqualFold(f, "None") {
		a.proxy(f, s.ID)
	}

	if on("Idle NO-OP Check") {
		s.KeepAlive.Seconds = num("Idle NO-OP Timeout")
	}
	if on("Idle Check") && v["Idle String"] != "" {
		s.KeepAlive = model.KeepAlive{Seconds: num("Idle Timeout"), Send: sendText(v["Idle String"])}
	}
	s.AutoReconnect = on("Auto Reconnect")
	path := cmp.Or(v["Log Filename V2"], v["Log Filename"])
	if on("Start Log Upon Connect") && path != "" {
		s.Logging = model.LogOptions{Auto: "on", Path: strings.ReplaceAll(path, "%S", "%N")}
	}
	folderTerminal(&s.Terminal, v)
	if c := v["Color Scheme"]; c != "" && !slices.Contains(a.used, c) {
		a.used = append(a.used, c)
	}
	for _, f := range a.Rules {
		if strings.EqualFold(f.Name, v["Keyword Set"]) {
			s.Highlight = model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: RulePrefix + f.Path}}}
		}
	}

	// The steps can hold passwords, so that they are stored encrypted.
	steps, known := v["Use Login Script"]
	if steps == "1" || !known && (v["Login Script V3"] != "" || v["Login Script V2"] != "") {
		if proto == model.ProtoSSH || proto == model.ProtoSSH1 {
			a.note(name, "set the steps after login again, they are stored encrypted")
		} else {
			a.Logins = append(a.Logins, s.ID)
		}
	}
	if on("Use Script File") {
		a.note(name, "runs a script after login, which has to be set up again: %s", cmp.Or(v["Script Filename V2"], v["Script Filename"]))
	}
	a.Sessions = append(a.Sessions, s)
}

func (a *archive) proxy(name, session string) {
	for i := range a.Proxies {
		if a.Proxies[i].Name == name {
			a.Proxies[i].Sessions = append(a.Proxies[i].Sessions, session)
			return
		}
	}
	a.Proxies = append(a.Proxies, Proxy{Name: name, Sessions: []string{session}})
}

func (a *archive) serial(name string, v map[string]string) model.SerialOptions {
	num := func(k string) int { n, err := strconv.Atoi(v[k]); return map[bool]int{true: n, false: -1}[err == nil] }
	o := model.SerialOptions{Device: v["Com Port"], Baud: max(0, num("Baud Rate")), DataBits: max(0, num("Data Bits"))}
	// Other systems than Windows have a key of their own.
	for _, k := range slices.Sorted(maps.Keys(v)) {
		if o.Device == "" && strings.HasSuffix(k, " Com Port") {
			o.Device = v[k]
		}
	}
	o.Parity = pick(num("Parity"), "", "odd", "even", "mark", "space")
	o.StopBits = pick(num("Stop Bits"), "", "1.5", "2")
	if v["XON Flow"] == "1" {
		o.Flow = "xonxoff"
	}
	if v["CTS Flow"] == "1" {
		if o.Flow == "xonxoff" {
			o.Flow = "rtscts+xonxoff"
			a.note(name, "uses RTS/CTS and XON/XOFF together")
		} else {
			o.Flow = "rtscts"
		}
	}
	return o
}

// folderTerminal takes only what differs from a new installation, since every
// session stores every setting.
func folderTerminal(t *model.TerminalOptions, v map[string]string) {
	num := func(k string) int { n, _ := strconv.Atoi(v[k]); return n }
	switch e := strings.ToLower(v["Emulation"]); e {
	case "vt220", "linux", "ansi":
		t.Type = e
	}
	if v["Use Terminal Type"] == "1" && v["Terminal Type"] != "" {
		t.Type = v["Terminal Type"]
	}
	if n := num("Scrollback"); n > model.DefaultSettings().Terminal.Scrollback {
		t.Scrollback = min(n, 200000)
	}
	if v["Local Echo"] == "1" {
		t.LocalEcho = "on"
	}
	if v["Newline Mode"] == "1" {
		t.EnterSends, t.ImplicitCR = "crlf", "on"
	}
	if n := num("Line Send Delay"); n != 5 {
		t.LineDelayMs = min(n, 10000)
	}
	t.CharDelayMs = min(num("Character Send Delay"), 1000)
	if e, err := htmlindex.Get(v["Output Transformer Name"]); err == nil {
		t.Encoding, _ = htmlindex.Name(e)
	}
}

// folderForward reads name|host,port|other target?|target host|target port||.
func folderForward(kind, line string) (f model.PortForward, ok bool) {
	p := strings.Split(line, "|")
	if len(p) < 5 {
		return f, false
	}
	f = model.PortForward{ID: store.NewID(), Kind: kind, Name: strings.TrimSpace(p[0])}
	host, port, both := cutLast(p[1], ",")
	if !both {
		host, port = "", p[1]
	}
	valid := func(s string) (int, bool) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		return n, err == nil && n > 0 && n < 65536
	}
	f.BindHost = strings.TrimSpace(host)
	if f.BindPort, ok = valid(port); !ok {
		return f, false
	}
	f.DestHost = strings.TrimSpace(p[3])
	if f.DestHost == "" || p[2] == "0" {
		f.DestHost = "localhost"
	}
	if t := strings.TrimSpace(p[4]); kind == "local" && (t == "" || t == "0") {
		f.Kind, f.DestHost = "dynamic", ""
		return f, true
	}
	f.DestPort, ok = valid(p[4])
	return f, ok
}

func (r *Result) ruleFiles(dir string) {
	files, _ := os.ReadDir(dir)
	for _, f := range files {
		p := filepath.Join(dir, f.Name())
		if !f.IsDir() && isINI(p) && !strings.HasPrefix(f.Name(), "__") {
			r.Rules = append(r.Rules, RuleFile{Path: p, Name: stem(p)})
		}
	}
}

var hostFile = regexp.MustCompile(`^(.*)\[([^\[\]]+)\](\d+)\.pub$`)

// hostKeyFiles reads one public key per file, named after the server as
// name[address]port.pub.
func (r *Result) hostKeyFiles(dir string) {
	files, _ := os.ReadDir(dir)
	unnamed := 0
	for _, f := range files {
		if f.IsDir() || !strings.EqualFold(filepath.Ext(f.Name()), ".pub") {
			continue
		}
		m := hostFile.FindStringSubmatch(f.Name())
		if m == nil {
			unnamed++
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		blob, ok := publicKey(data)
		if err != nil || !ok {
			r.warn("host key %s: cannot read the key", f.Name())
			continue
		}
		for i, host := range m[1:3] {
			if host == "" || i == 1 && host == m[1] {
				continue
			}
			if h, err := hostKey(net.JoinHostPort(host, m[3]), blob); err == nil {
				r.Hosts = append(r.Hosts, h)
			} else {
				r.warn("host key %s: %v", f.Name(), err)
				break
			}
		}
	}
	if unnamed > 0 {
		r.warn("%d host keys were left out, their files do not tell the server", unnamed)
	}
}

// publicKey reads the formats of RFC 4716 and of OpenSSH.
func publicKey(data []byte) ([]byte, bool) {
	t := text(data)
	if !strings.Contains(t, "---- BEGIN SSH2 PUBLIC KEY ----") {
		k, _, _, _, err := ssh.ParseAuthorizedKey([]byte(t))
		if err != nil {
			return nil, false
		}
		return k.Marshal(), true
	}
	var b strings.Builder
	header := false
	for _, line := range strings.Split(t, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "----") {
			if b.Len() > 0 {
				break
			}
			continue
		}
		was := header
		header = (was || strings.Contains(line, ":")) && strings.HasSuffix(line, `\`)
		if !was && !strings.Contains(line, ":") {
			b.WriteString(line)
		}
	}
	blob, err := base64.StdEncoding.DecodeString(b.String())
	return blob, err == nil && len(blob) > 0
}

var barFile = regexp.MustCompile(`(?i)^button ?bar.*\.ini$`)

var buttonKey = regexp.MustCompile(`(?i)^button ?bar`)

// buttonFiles reads the newest file of button bars: a list per bar with one
// button per line.
func (r *Result) buttonFiles(dir string) {
	files, _ := os.ReadDir(dir)
	name := ""
	for _, f := range files {
		if !f.IsDir() && barFile.MatchString(f.Name()) {
			name = f.Name() // sorted, so that the highest version is last
		}
	}
	if name == "" {
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		r.warn("%v", err)
		return
	}
	r.buttons(entries(data))
}

func (r *Result) buttons(list []entry) {
	for _, e := range list {
		if e.kind != "Z" || len(e.list) == 0 {
			continue
		}
		bar := model.ButtonBar{Name: e.key, Buttons: []model.Button{}}
		for _, line := range e.list {
			b, problem := folderButton(line)
			if problem != "" {
				r.warn("button bar %s: %s: %s", e.key, problem, strings.TrimSpace(line))
			} else if b.Value != "" {
				bar.Buttons = append(bar.Buttons, b)
			}
		}
		if len(bar.Buttons) > 0 {
			r.Bars = append(r.Bars, bar)
		}
	}
}

var (
	actionWord = regexp.MustCompile(`^[A-Z][A-Z0-9]*(_[A-Z0-9]+)*$`)
	numberWord = regexp.MustCompile(`^(0x)?[0-9a-fA-F]*$`)
	scriptFile = regexp.MustCompile(`(?i)\.(vbs|vbe|js|jse|py|pls?)\b`)
	escaped    = regexp.MustCompile(`\\([rnptbev\\]|[0-7]{3})`)
)

// folderButton reads a line of fields: an action such as SEND, the text to
// send and the label, then numbers. In lines without an action the fields are
// told apart by what they look like.
func folderButton(line string) (b model.Button, problem string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return b, ""
	}
	var fields []string
	if strings.Count(line, "|") >= 2 && !strings.Contains(line, `"`) {
		fields = strings.Split(line, "|")
	} else {
		c := csv.NewReader(strings.NewReader(line))
		c.LazyQuotes, c.TrimLeadingSpace, c.FieldsPerRecord = true, true, -1
		var err error
		if fields, err = c.Read(); err != nil {
			return b, "cannot read the button"
		}
	}
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	action, words := "", []string{}
	if len(fields) > 2 && isAction(fields[0]) {
		// The label follows the text, unless there is a number in between.
		label := fields[2]
		for _, f := range fields[2:] {
			if _, err := strconv.ParseUint(f, 0, 64); err != nil && f != "" {
				label = f
				break
			}
		}
		action, words = fields[0], []string{fields[1]}
		if label != "" {
			words = append(words, label)
		}
		fields = nil
	}
	for _, f := range fields {
		switch {
		case numberWord.MatchString(f):
		case action == "" && isAction(f):
			action = f
		default:
			words = append(words, f)
		}
	}
	if strings.Contains(action, "SCRIPT") || strings.Contains(action, "RUN") || scriptFile.MatchString(line) {
		return b, "it runs a script or a program, which has to be set up again"
	}
	if strings.Contains(action, "MENU") && !strings.Contains(action, "SEND") {
		return b, "it stands for a menu command"
	}
	send := -1
	for i, w := range words {
		if escaped.MatchString(w) && (send < 0 || len(w) > len(words[send])) {
			send = i
		}
	}
	if len(words) == 0 || len(words) > 3 {
		return b, "cannot read the button"
	}
	if send < 0 {
		if send = 0; len(words) > 1 && action == "" {
			return b, "cannot tell the label from the text"
		}
	}
	label := words[send]
	for i, w := range words {
		if i != send {
			label = w
			break
		}
	}
	value := sendText(words[send])
	if _, err := macro.Parse(value, nil); err != nil {
		return b, "cannot read the text to send"
	}
	label = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(escaped.ReplaceAllString(label, " "), "&&", "\x00"), "&", ""), "\x00", "&"))
	return model.Button{ID: store.NewID(), Label: label, Action: "send", Value: value}, ""
}

func isAction(f string) bool {
	return actionWord.MatchString(f) && (strings.Contains(f, "SEND") || strings.Contains(f, "RUN") || strings.Contains(f, "MENU"))
}

// sendText turns text with escapes into a macro. The escapes are the same, but
// files can hold every backslash twice.
func sendText(s string) string {
	if twice := regexp.MustCompile(`\\\\([rnptbev]|[0-7]{3})`); twice.MatchString(s) && !regexp.MustCompile(`(^|[^\\])\\([rnptbev]|[0-7]{3})`).MatchString(s) {
		s = string(bytes.ReplaceAll([]byte(s), []byte(`\\`), []byte(`\`)))
	}
	return strings.ReplaceAll(s, "{{", `{\x7b`)
}
