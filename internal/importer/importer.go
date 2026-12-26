// Package importer reads connection profiles of other programs.
package importer

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

// Result is what was found, ready to be looked at and saved.
type Result struct {
	Sessions []model.Session   `json:"sessions"`
	Bars     []model.ButtonBar `json:"bars"`
	Rules    []RuleFile        `json:"rules"`
	Hosts    []HostKey         `json:"hosts"`
	Themes   []Theme           `json:"themes"`
	Proxies  []Proxy           `json:"proxies"` // only their names are known
	Logins   []string          `json:"logins"`  // sessions without SSH that logged in by steps, which cannot be read
	Warnings []string          `json:"warnings"`
	// Known tells what is there already: the ID of a session, or RulePrefix and
	// the path of a rule file, and the ID it has here.
	Known map[string]string `json:"known"`
}

// RuleFile is a file with highlighting rules. A session that uses it has
// RulePrefix and the path as the ID of its rule set until the file is imported.
type RuleFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

const RulePrefix = "file:"

// HostKey is the identity of a server that the user trusted before.
type HostKey struct {
	Host string `json:"host"`
	Type string `json:"type"`
	Line string `json:"line"` // for a known_hosts file
}

// Theme holds terminal colors: term, tink, cur, curt and a0 to a15.
type Theme struct {
	Name   string            `json:"name"`
	Colors map[string]string `json:"colors"`
}

// Proxy is a proxy that sessions use by its name.
type Proxy struct {
	Name     string   `json:"name"`
	Sessions []string `json:"sessions"` // their IDs
}

func newResult() Result {
	return Result{Sessions: []model.Session{}, Bars: []model.ButtonBar{}, Rules: []RuleFile{}, Hosts: []HostKey{}, Themes: []Theme{}, Proxies: []Proxy{}, Logins: []string{}, Warnings: []string{}, Known: map[string]string{}}
}

func (r *Result) empty() bool {
	return len(r.Sessions)+len(r.Bars)+len(r.Rules)+len(r.Hosts) == 0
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

func pick(i int, v ...string) string {
	if i >= 0 && i < len(v) {
		return v[i]
	}
	return ""
}

// link fills in the jump hosts of sessions that name another session. via maps
// the position of a session to that name.
func (r *Result) link(via map[int]string) {
	find := func(name string) int { // the path comes first, names can repeat
		i := slices.IndexFunc(r.Sessions, func(s model.Session) bool {
			return strings.EqualFold(name, strings.Trim(s.Folder+"/"+s.Name, "/"))
		})
		if i < 0 {
			i = slices.IndexFunc(r.Sessions, func(s model.Session) bool { return strings.EqualFold(name, s.Name) })
		}
		return i
	}
	for _, i := range slices.Sorted(maps.Keys(via)) {
		s := &r.Sessions[i]
		seen := map[int]bool{i: true}
		for name, ok := via[i], true; ok; {
			j := find(name)
			if j < 0 || seen[j] {
				r.warn("%s: the jump host %s was not found", s.Name, name)
				break
			}
			seen[j] = true
			s.SSH.Jump = append([]string{r.Sessions[j].ID}, s.SSH.Jump...)
			name, ok = via[j]
		}
	}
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

// OpenSSH reads an ssh_config file.
func OpenSSH(file string) (Result, error) {
	r := newResult()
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
// protocol, username, folder, tags, notes, criticality, jump and key.
func CSV(data []byte) (Result, error) {
	r := newResult()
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
		"description": "notes", "comment": "notes", "proto": "protocol", "type": "protocol", "identity": "key", "crit": "criticality",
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
		if port := get("port"); port != "" {
			p, err := strconv.Atoi(port)
			if err != nil || p < 1 || p > 65535 {
				r.warn("line %d: invalid port, skipped", n)
				continue
			}
			if p != model.DefaultPort(proto) {
				s.Port = p
			}
		}
		if raw := get("production"); raw != "" {
			switch strings.ToLower(raw) {
			case "1", "true", "yes":
				s.Production = true
			case "0", "false", "no":
			default:
				r.warn("line %d: unknown production classification, skipped", n)
				continue
			}
		}
		if proto == model.ProtoSerial {
			s.Serial.Device, s.Host = s.Host, ""
			s.Serial.Flow, s.Serial.Parity, s.Serial.StopBits = get("flow"), get("parity"), get("stopbits")
			s.Serial.NoDTR = get("dtr") == "off"
			s.Serial.NoRTS = get("rts") == "off"
			if raw := get("baud"); raw != "" {
				speed, err := strconv.Atoi(raw)
				if err != nil || speed <= 0 {
					r.warn("line %d: invalid baud rate, skipped", n)
					continue
				}
				s.Serial.Baud = speed
			}
			if raw := get("databits"); raw != "" {
				bits, err := strconv.Atoi(raw)
				if err != nil || bits < 5 || bits > 8 {
					r.warn("line %d: invalid data bits, skipped", n)
					continue
				}
				s.Serial.DataBits = bits
			}
		}
		for _, tag := range strings.FieldsFunc(get("tags"), func(c rune) bool { return c == ' ' || c == ';' || c == '|' || c == ',' }) {
			s.Tags = append(s.Tags, tag)
		}
		if v := get("criticality"); v != "" {
			level, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(v, "/10")))
			if err != nil || model.CheckCriticality(level) != nil {
				r.warn("line %d: the criticality %q is not one of 1 to 10", n, v)
			} else {
				s.Criticality = level
			}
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
	case "ftp", "ftps", "sftp", "scp":
		return strings.ToLower(strings.TrimSpace(p)), true
	case "local", "local shell":
		return model.ProtoLocal, true
	}
	return "", false
}

// Export writes sessions as CSV.
func Export(w io.Writer, sessions []model.Session) error {
	c := csv.NewWriter(w)
	c.Write([]string{"name", "host", "port", "protocol", "username", "folder", "tags", "notes", "criticality", "production", "baud", "databits", "parity", "stopbits", "flow", "dtr", "rts"})
	for _, s := range sessions {
		host, port := s.Host, ""
		if s.Port != 0 {
			port = strconv.Itoa(s.Port)
		}
		if s.Protocol == model.ProtoSerial {
			host = s.Serial.Device
		}
		level := ""
		if s.Criticality != 0 {
			level = strconv.Itoa(s.Criticality)
		}
		row := []string{s.Name, host, port, s.Protocol, s.Username, s.Folder, strings.Join(s.Tags, " "), s.Notes, level, strconv.FormatBool(s.Production)}
		var extra [7]string
		if s.Protocol == model.ProtoSerial {
			if s.Serial.Baud != 0 {
				extra[0] = strconv.Itoa(s.Serial.Baud)
			}
			if s.Serial.DataBits != 0 {
				extra[1] = strconv.Itoa(s.Serial.DataBits)
			}
			extra[2], extra[3], extra[4] = s.Serial.Parity, s.Serial.StopBits, s.Serial.Flow
			if s.Serial.NoDTR {
				extra[5] = "off"
			}
			if s.Serial.NoRTS {
				extra[6] = "off"
			}
		}
		if err := c.Write(append(row, extra[:]...)); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}
