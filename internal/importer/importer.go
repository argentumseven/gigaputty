// Package importer reads connection profiles of other programs.
package importer

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

// Result is a list of sessions ready to be saved.
type Result struct {
	Sessions []model.Session `json:"sessions"`
	Warnings []string        `json:"warnings"`
}

func (r *Result) warn(format string, a ...any) {
	if len(r.Warnings) < 50 {
		r.Warnings = append(r.Warnings, fmt.Sprintf(format, a...))
	}
}

func text(data []byte) string {
	if len(data) >= 2 && (data[0] == 0xff && data[1] == 0xfe) {
		u := make([]uint16, (len(data)-2)/2)
		for i := range u {
			u[i] = uint16(data[2+i*2]) | uint16(data[3+i*2])<<8
		}
		return string(utf16.Decode(u))
	}
	return string(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
}

// PuTTY reads the sessions of this user: the registry on Windows and
// ~/.putty/sessions elsewhere.
func PuTTY() (Result, error) {
	raw, err := puttySessions()
	if err != nil {
		return Result{}, err
	}
	return puttyResult(raw), nil
}

// PuTTYReg reads an exported registry file.
func PuTTYReg(data []byte) (Result, error) {
	raw := map[string]map[string]string{}
	var cur map[string]string
	header := regexp.MustCompile(`(?i)^\[HKEY_[^\]]*\\PuTTY\\Sessions\\([^\\\]]+)\]$`)
	value := regexp.MustCompile(`^"((?:[^"\\]|\\.)*)"=(.*)$`)
	unescape := strings.NewReplacer(`\\`, `\`, `\"`, `"`)
	for _, line := range strings.Split(text(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			cur = nil
			if m := header.FindStringSubmatch(line); m != nil {
				cur = map[string]string{}
				raw[unmunge(m[1])] = cur
			}
			continue
		}
		m := value.FindStringSubmatch(line)
		if m == nil || cur == nil {
			continue
		}
		if hex, ok := strings.CutPrefix(m[2], "dword:"); ok {
			n, _ := strconv.ParseUint(hex, 16, 32)
			cur[m[1]] = strconv.FormatUint(n, 10)
		} else {
			cur[m[1]] = unescape.Replace(strings.TrimSuffix(strings.TrimPrefix(m[2], `"`), `"`))
		}
	}
	if len(raw) == 0 {
		return Result{}, errors.New("the file contains no PuTTY sessions")
	}
	return puttyResult(raw), nil
}

func unmunge(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func puttyResult(raw map[string]map[string]string) Result {
	r := Result{Sessions: []model.Session{}, Warnings: []string{}}
	names := make([]string, 0, len(raw))
	for n := range raw {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, name := range names {
		v := raw[name]
		num := func(k string) int { n, _ := strconv.Atoi(v[k]); return n }
		s := model.Session{Name: name, Folder: "PuTTY", Host: v["HostName"], Port: num("PortNumber"), Username: v["UserName"]}
		switch v["Protocol"] {
		case "ssh", "":
			s.Protocol = model.ProtoSSH
			if v["SshProt"] == "0" {
				s.Protocol = model.ProtoSSH1
			}
		case "telnet", "rlogin", "raw", "serial":
			s.Protocol = v["Protocol"]
		default:
			r.warn("%s: protocol %s is not supported", name, v["Protocol"])
			continue
		}
		if s.Protocol == model.ProtoSerial {
			s.Host, s.Port = "", 0
			s.Serial = model.SerialOptions{Device: v["SerialLine"], Baud: num("SerialSpeed"), DataBits: num("SerialDataBits")}
			s.Serial.Parity = pick(num("SerialParity"), "none", "odd", "even", "mark", "space")
			switch num("SerialStopHalfbits") {
			case 3:
				s.Serial.StopBits = "1.5"
			case 4:
				s.Serial.StopBits = "2"
			}
			if _, ok := v["SerialFlowControl"]; ok {
				s.Serial.Flow = pick(num("SerialFlowControl"), "none", "xonxoff", "rtscts", "dsrdtr")
			}
		} else if s.Host == "" {
			if name != "Default Settings" {
				r.warn("%s: skipped, no host name", name)
			}
			continue
		}
		if user, host, ok := cutLast(s.Host, "@"); ok {
			s.Host = host
			if s.Username == "" {
				s.Username = user
			}
		}
		if s.Port == model.DefaultPort(s.Protocol) {
			s.Port = 0
		}
		if f := v["PublicKeyFile"]; f != "" {
			s.SSH.IdentityFiles = []string{f}
		}
		s.SSH.ForwardAgent = v["AgentFwd"] == "1"
		s.SSH.ForwardX11 = v["X11Forward"] == "1"
		s.SSH.NoPTY = v["NoPTY"] == "1"
		s.SSH.Command = v["RemoteCommand"]
		s.KeepAlive.Seconds = num("PingInterval")*60 + num("PingIntervalSecs")
		if v["BackspaceIsDelete"] == "0" {
			s.Terminal.Backspace = "bs"
		}
		s.Terminal.Type = v["TerminalType"]
		if s.Terminal.Type == "xterm" {
			s.Terminal.Type = ""
		}
		for _, f := range strings.Split(v["PortForwardings"], ",") {
			if f == "" {
				continue
			}
			if pf, ok := puttyForward(f); ok {
				s.SSH.Forwards = append(s.SSH.Forwards, pf)
			} else {
				r.warn("%s: cannot read port forwarding %s", name, f)
			}
		}
		if k := pick(num("ProxyMethod"), "", "socks4", "socks5", "http"); k != "" {
			s.Proxy = model.ProxyOptions{Kind: k, Host: v["ProxyHost"], Port: num("ProxyPort"), Username: v["ProxyUsername"]}
		} else if num("ProxyMethod") > 3 {
			r.warn("%s: the proxy type is not supported", name)
		}
		r.Sessions = append(r.Sessions, s)
	}
	return r
}

func pick(i int, v ...string) string {
	if i >= 0 && i < len(v) {
		return v[i]
	}
	return ""
}

func cutLast(s, sep string) (before, after string, ok bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// hostPort splits "[host:]port", with brackets around IPv6 addresses.
func hostPort(s string) (string, int, bool) {
	host, port, ok := cutLast(s, ":")
	if !ok {
		host, port = "", s
	}
	n, err := strconv.Atoi(port)
	return strings.Trim(host, "[]"), n, err == nil && n > 0 && n < 65536
}

// puttyForward reads [46]?[LRD][host:]port[=host:port].
func puttyForward(f string) (model.PortForward, bool) {
	pf := model.PortForward{ID: store.NewID()}
	f = strings.TrimLeft(f, "46")
	if f == "" {
		return pf, false
	}
	switch f[0] {
	case 'L':
		pf.Kind = "local"
	case 'R':
		pf.Kind = "remote"
	case 'D':
		pf.Kind = "dynamic"
	default:
		return pf, false
	}
	src, dst, _ := strings.Cut(f[1:], "=")
	var ok bool
	if pf.BindHost, pf.BindPort, ok = hostPort(src); !ok {
		return pf, false
	}
	if pf.Kind == "dynamic" {
		return pf, true
	}
	pf.DestHost, pf.DestPort, ok = hostPort(dst)
	return pf, ok && pf.DestHost != ""
}

// OpenSSH reads an ssh_config file.
func OpenSSH(file string) (Result, error) {
	r := Result{Sessions: []model.Session{}, Warnings: []string{}}
	type block struct {
		patterns []string
		opts     [][2]string
	}
	blocks := []*block{{patterns: []string{"*"}}}
	var load func(file string, depth int) error
	load = func(file string, depth int) error {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || line[0] == '#' {
				continue
			}
			i := strings.IndexAny(line, " \t=")
			if i < 0 {
				continue
			}
			key, val := strings.ToLower(line[:i]), strings.TrimLeft(line[i:], " \t=")
			switch key {
			case "host":
				blocks = append(blocks, &block{patterns: words(val)})
			case "match":
				p := []string{}
				if strings.EqualFold(val, "all") {
					p = []string{"*"}
				} else {
					r.warn("ignored: Match %s", val)
				}
				blocks = append(blocks, &block{patterns: p})
			case "include":
				if depth > 8 {
					continue
				}
				for _, g := range words(val) {
					g = expand(g)
					if !filepath.IsAbs(g) {
						g = filepath.Join(filepath.Dir(file), g)
					}
					files, _ := filepath.Glob(g)
					for _, x := range files {
						if err := load(x, depth+1); err != nil {
							r.warn("%v", err)
						}
					}
				}
			default:
				b := blocks[len(blocks)-1]
				b.opts = append(b.opts, [2]string{key, val})
			}
		}
		return sc.Err()
	}
	if err := load(file, 0); err != nil {
		return r, err
	}
	matches := func(b *block, host string) bool {
		hit := false
		for _, p := range b.patterns {
			neg := strings.HasPrefix(p, "!")
			if ok, _ := path.Match(strings.TrimPrefix(p, "!"), host); ok {
				if neg {
					return false
				}
				hit = true
			}
		}
		return hit
	}
	seen := map[string]bool{}
	for _, b := range blocks {
		for _, alias := range b.patterns {
			if seen[alias] || strings.ContainsAny(alias, "*?!") {
				continue
			}
			seen[alias] = true
			first := map[string]string{} // the first value wins
			multi := map[string][]string{}
			for _, x := range blocks {
				if matches(x, alias) {
					for _, o := range x.opts {
						if _, ok := first[o[0]]; !ok {
							first[o[0]] = o[1]
						}
						multi[o[0]] = append(multi[o[0]], o[1])
					}
				}
			}
			r.Sessions = append(r.Sessions, sshSession(alias, first, multi, &r))
		}
	}
	return r, nil
}

func sshSession(alias string, first map[string]string, multi map[string][]string, r *Result) model.Session {
	yes := func(k string) bool { return strings.EqualFold(first[k], "yes") }
	s := model.Session{Name: alias, Folder: "OpenSSH", Protocol: model.ProtoSSH, Host: alias, Username: first["user"]}
	if h := first["hostname"]; h != "" {
		s.Host = strings.ReplaceAll(h, "%h", alias)
	}
	if p, _ := strconv.Atoi(first["port"]); p != 22 {
		s.Port = p
	}
	for _, f := range multi["identityfile"] {
		if !strings.EqualFold(f, "none") {
			s.SSH.IdentityFiles = append(s.SSH.IdentityFiles, expand(strings.Trim(f, `"`)))
		}
	}
	if j := first["proxyjump"]; j != "" && !strings.EqualFold(j, "none") {
		s.SSH.Jump = strings.Split(j, ",")
	} else if first["proxycommand"] != "" {
		r.warn("%s: ProxyCommand is not supported", alias)
	}
	s.SSH.ForwardAgent = yes("forwardagent")
	s.SSH.ForwardX11 = yes("forwardx11")
	s.SSH.Command = first["remotecommand"]
	s.KeepAlive.Seconds, _ = strconv.Atoi(first["serveraliveinterval"])
	for key, kind := range map[string]string{"localforward": "local", "remoteforward": "remote", "dynamicforward": "dynamic"} {
		for _, v := range multi[key] {
			w := words(v)
			if len(w) == 0 {
				continue
			}
			pf := model.PortForward{ID: store.NewID(), Kind: kind}
			var ok bool
			pf.BindHost, pf.BindPort, ok = hostPort(w[0])
			if ok && kind != "dynamic" {
				if ok = len(w) == 2; ok {
					pf.DestHost, pf.DestPort, ok = hostPort(w[1])
				}
			}
			if !ok {
				r.warn("%s: cannot read %s %s", alias, key, v)
				continue
			}
			s.SSH.Forwards = append(s.SSH.Forwards, pf)
		}
	}
	sort.Slice(s.SSH.Forwards, func(i, j int) bool { return s.SSH.Forwards[i].Kind < s.SSH.Forwards[j].Kind })
	return s
}

func words(s string) (out []string) {
	for s = strings.TrimSpace(s); s != ""; s = strings.TrimSpace(s) {
		if s[0] == '"' {
			w, rest, _ := strings.Cut(s[1:], `"`)
			out, s = append(out, w), rest
			continue
		}
		i := strings.IndexAny(s, " \t")
		if i < 0 {
			i = len(s)
		}
		out, s = append(out, s[:i]), s[i:]
	}
	return out
}

func expand(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, "%d/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[min(2, len(p)):])
		}
	}
	return p
}

// CSV reads a table with a header row. Known columns are name, host, port,
// protocol, username, folder, tags, notes, jump and key.
func CSV(data []byte) (Result, error) {
	r := Result{Sessions: []model.Session{}, Warnings: []string{}}
	t := text(data)
	first, _, _ := strings.Cut(t, "\n")
	c := csv.NewReader(strings.NewReader(t))
	for _, sep := range ";\t" {
		if strings.Count(first, string(sep)) > strings.Count(first, ",") {
			c.Comma = sep
		}
	}
	c.FieldsPerRecord, c.TrimLeadingSpace, c.LazyQuotes = -1, true, true
	head, err := c.Read()
	if err != nil {
		return r, errors.New("the file is empty")
	}
	alias := map[string]string{
		"hostname": "host", "address": "host", "ip": "host", "ip address": "host", "ipaddress": "host", "device": "name",
		"label": "name", "user": "username", "login": "username", "group": "folder", "path": "folder", "site": "folder",
		"description": "notes", "comment": "notes", "proto": "protocol", "type": "protocol", "identity": "key",
	}
	col := map[string]int{}
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(h))
		if a, ok := alias[h]; ok {
			h = a
		}
		if h == "password" {
			r.warn("the password column was ignored, use credentials instead")
		}
		if _, dup := col[h]; !dup {
			col[h] = i
		}
	}
	if _, ok := col["host"]; !ok {
		return r, errors.New("the first row must name the columns, at least one called host")
	}
	for n := 2; ; n++ {
		row, err := c.Read()
		if err == io.EOF {
			return r, nil
		}
		if err != nil {
			return r, err
		}
		get := func(k string) string {
			if i, ok := col[k]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		s := model.Session{Name: get("name"), Host: get("host"), Username: get("username"), Folder: get("folder"), Notes: get("notes")}
		if s.Host == "" {
			continue
		}
		s.Folder = strings.ReplaceAll(s.Folder, `\`, "/")
		proto, ok := protocol(get("protocol"))
		if !ok {
			r.warn("line %d: unknown protocol %q", n, get("protocol"))
			continue
		}
		s.Protocol = proto
		if p, err := strconv.Atoi(get("port")); err == nil && p != model.DefaultPort(proto) {
			s.Port = p
		}
		for _, tag := range strings.FieldsFunc(get("tags"), func(c rune) bool { return c == ' ' || c == ';' || c == '|' || c == ',' }) {
			s.Tags = append(s.Tags, tag)
		}
		if j := get("jump"); j != "" {
			s.SSH.Jump = []string{j}
		}
		if k := get("key"); k != "" {
			s.SSH.IdentityFiles = []string{expand(k)}
		}
		r.Sessions = append(r.Sessions, s)
	}
}

func protocol(p string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "", "ssh", "ssh2":
		return model.ProtoSSH, true
	case "ssh1":
		return model.ProtoSSH1, true
	case "telnet":
		return model.ProtoTelnet, true
	case "telnets", "telnet/ssl", "telnet/tls":
		return model.ProtoTelnetS, true
	case "rlogin":
		return model.ProtoRlogin, true
	case "raw", "tcp":
		return model.ProtoRaw, true
	case "serial":
		return model.ProtoSerial, true
	case "local", "local shell":
		return model.ProtoLocal, true
	}
	return "", false
}

// INIFolder reads a directory tree with one .ini file per session, where each
// line has the form T:"Key"=value and T is S for text and D for hexadecimal
// numbers.
func INIFolder(dir string) (Result, error) {
	r := Result{Sessions: []model.Session{}, Warnings: []string{}}
	entry := regexp.MustCompile(`^([SD]):"([^"]+)"=(.*)$`)
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".ini") {
			return err
		}
		name := strings.TrimSuffix(d.Name(), filepath.Ext(p))
		if strings.HasPrefix(name, "__") || strings.EqualFold(name, "Default") {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			r.warn("%v", err)
			return nil
		}
		v := map[string]string{}
		for _, line := range strings.Split(text(data), "\n") {
			if m := entry.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
				if m[1] == "D" {
					n, _ := strconv.ParseUint(m[3], 16, 32)
					m[3] = strconv.FormatUint(n, 10)
				}
				v[m[2]] = m[3]
			}
		}
		proto, ok := protocol(v["Protocol Name"])
		if !ok || v["Protocol Name"] == "" {
			r.warn("%s: skipped, protocol %q", name, v["Protocol Name"])
			return nil
		}
		s := model.Session{Name: name, Protocol: proto, Host: v["Hostname"], Username: v["Username"]}
		if rel, err := filepath.Rel(dir, filepath.Dir(p)); err == nil && rel != "." {
			s.Folder = filepath.ToSlash(rel)
		}
		port := v["Port"]
		switch proto {
		case model.ProtoSSH:
			port = v["[SSH2] Port"]
		case model.ProtoSSH1:
			port = v["[SSH1] Port"]
		case model.ProtoSerial:
			s.Host, port = "", ""
			s.Serial.Device = v["Com Port"]
			s.Serial.Baud, _ = strconv.Atoi(v["Baud Rate"])
		}
		if n, _ := strconv.Atoi(port); n != model.DefaultPort(proto) {
			s.Port = n
		}
		if s.Host == "" && proto != model.ProtoSerial && proto != model.ProtoLocal {
			r.warn("%s: skipped, no host name", name)
			return nil
		}
		r.Sessions = append(r.Sessions, s)
		return nil
	})
	if err == nil && len(r.Sessions) == 0 {
		err = errors.New("no sessions found in this folder")
	}
	return r, err
}

// Export writes sessions as CSV.
func Export(w io.Writer, sessions []model.Session) error {
	c := csv.NewWriter(w)
	c.Write([]string{"name", "host", "port", "protocol", "username", "folder", "tags", "notes"})
	for _, s := range sessions {
		host, port := s.Host, ""
		if s.Port != 0 {
			port = strconv.Itoa(s.Port)
		}
		if s.Protocol == model.ProtoSerial {
			host = s.Serial.Device
		}
		c.Write([]string{s.Name, host, port, s.Protocol, s.Username, s.Folder, strings.Join(s.Tags, " "), s.Notes})
	}
	c.Flush()
	return c.Error()
}
