package importer

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// entry is a line T:"Key"=value. T is S for text, D for a hexadecimal number
// and Z for a list, whose items are the indented lines that follow.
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

// INIFolder reads the configuration folder of a terminal program that keeps
// one .ini file per session in the folder Sessions, next to rule sets, button
// bars and host keys. A folder of session files alone will do as well.
func INIFolder(dir string) (Result, error) {
	r := newResult()
	sub := func(at string, names ...string) string {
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
	if c := sub(dir, "Config"); c != "" && sub(c, "Sessions") != "" {
		dir = c
	}
	sessions := sub(dir, "Sessions")
	if sessions != "" {
		if k := sub(dir, "Keywords"); k != "" {
			r.ruleFiles(k)
		}
		if k := sub(dir, "KnownHosts", "Known Hosts", "Known_Hosts"); k != "" {
			r.hostKeyFiles(k)
		}
		r.buttonFiles(dir)
	} else {
		sessions = dir
	}
	via := map[int]string{}
	err := filepath.WalkDir(sessions, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isINI(p) || strings.HasPrefix(d.Name(), "__") {
			return err
		}
		// Default holds the settings of new sessions. In a folder it is a name
		// like any other.
		if filepath.Dir(p) == filepath.Clean(sessions) && strings.EqualFold(d.Name(), "default.ini") {
			return nil
		}
		folder := ""
		if rel, err := filepath.Rel(sessions, filepath.Dir(p)); err == nil && rel != "." {
			folder = filepath.ToSlash(rel)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			r.warn("%v", err)
			return nil
		}
		s, jump, ok := r.folderSession(stem(p), entries(data))
		if !ok {
			return nil
		}
		s.Folder = folder
		if jump != "" {
			via[len(r.Sessions)] = jump
		}
		r.Sessions = append(r.Sessions, s)
		return nil
	})
	r.link(via)
	if err == nil && r.empty() {
		err = errors.New("nothing to import was found in this folder")
	}
	return r, err
}

func (r *Result) folderSession(name string, list []entry) (s model.Session, jump string, ok bool) {
	v := map[string]string{}
	z := map[string][]string{}
	for _, e := range list {
		v[e.key] = e.value
		z[e.key] = e.list
	}
	if v["Protocol Name"] == "" {
		r.warn("%s: skipped, it names no protocol", name)
		return s, "", false
	}
	proto, ok := protocol(v["Protocol Name"])
	if !ok {
		r.warn("%s: skipped, protocol %q", name, v["Protocol Name"])
		return s, "", false
	}
	num := func(k string) int { n, _ := strconv.Atoi(v[k]); return n }
	s = model.Session{ID: store.NewID(), Name: name, Protocol: proto, Host: v["Hostname"], Username: v["Username"], Notes: strings.Join(z["Description"], "\n")}
	port := num("Port")
	switch proto {
	case model.ProtoSSH:
		port = num("[SSH2] Port")
	case model.ProtoSSH1:
		port = num("[SSH1] Port")
	case model.ProtoSerial:
		s.Host, port = "", 0
		s.Serial.Device = v["Com Port"]
		s.Serial.Baud = num("Baud Rate")
	}
	if port != model.DefaultPort(proto) {
		s.Port = port
	}
	if s.Host == "" && proto != model.ProtoSerial && proto != model.ProtoLocal {
		r.warn("%s: skipped, no host name", name)
		return s, "", false
	}

	if f, _, _ := strings.Cut(v["Identity Filename V2"], "::"); f != "" && v["Use Global Public Key"] != "1" {
		if strings.Contains(f, "${") {
			r.warn("%s: choose its key file again, %s is not known here", name, f)
		} else {
			s.SSH.IdentityFiles = []string{f}
		}
	}
	s.SSH.ForwardX11 = v["Forward X11"] == "1"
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
				r.warn("%s: cannot read port forwarding %s", name, line)
			}
		}
	}
	if f := v["Firewall Name"]; strings.HasPrefix(f, "Session:") {
		jump = strings.ReplaceAll(strings.TrimPrefix(f, "Session:"), `\`, "/")
	} else if f != "" && !strings.EqualFold(f, "None") {
		r.warn("%s: enter the proxy %s in its settings", name, f)
	}

	if v["Idle NO-OP Check"] == "1" {
		s.KeepAlive.Seconds = num("Idle NO-OP Timeout")
	}
	if v["Idle Check"] == "1" && v["Idle String"] != "" {
		s.KeepAlive = model.KeepAlive{Seconds: num("Idle Timeout"), Send: sendText(v["Idle String"])}
	}
	path := v["Log Filename V2"]
	if path == "" {
		path = v["Log Filename"]
	}
	if v["Start Log Upon Connect"] == "1" && path != "" {
		s.Logging = model.LogOptions{Auto: "on", Path: strings.ReplaceAll(path, "%S", "%N")}
	}
	switch e := strings.ToLower(v["Emulation"]); e {
	case "vt100", "vt220", "linux":
		s.Terminal.Type = e
	}
	if k := v["Keyword Set"]; k != "" {
		for _, f := range r.Rules {
			if strings.EqualFold(f.Name, k) {
				s.Highlight = model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: RulePrefix + f.Path}}}
			}
		}
	}
	for _, e := range list {
		if strings.HasPrefix(e.key, "Login Script") && strings.TrimSpace(strings.Join(e.list, "")) != "" {
			r.warn("%s: set its steps after login again, they were not taken over", name)
			break
		}
	}
	return s, jump, true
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
	for _, e := range entries(data) {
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

// folderButton reads a line of fields. Their order differs between versions,
// so that they are told apart by what they look like: an action such as SEND,
// numbers, the text to send, which has escapes, and the label.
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
	action, words := "", []string{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		switch {
		case numberWord.MatchString(f):
		case action == "" && (strings.Contains(f, "SEND") || strings.Contains(f, "RUN") || strings.Contains(f, "MENU")) && actionWord.MatchString(f):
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

// sendText turns text with escapes into a macro. The escapes are the same, but
// files can hold every backslash twice.
func sendText(s string) string {
	if twice := regexp.MustCompile(`\\\\([rnptbev]|[0-7]{3})`); twice.MatchString(s) && !regexp.MustCompile(`(^|[^\\])\\([rnptbev]|[0-7]{3})`).MatchString(s) {
		s = string(bytes.ReplaceAll([]byte(s), []byte(`\\`), []byte(`\`)))
	}
	return strings.ReplaceAll(s, "{{", `{\x7b`)
}
