package importer

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

// puttyData is what PuTTY stores, as text.
type puttyData struct {
	sessions map[string]map[string]string
	hosts    map[string]string
}

// PuTTY reads what PuTTY keeps for this user: in the registry on Windows and
// below ~/.putty elsewhere.
func PuTTY() (Result, error) {
	d, err := puttyStored()
	if err != nil {
		return Result{}, err
	}
	return puttyResult(d), nil
}

// PuTTYReg reads an exported registry file.
func PuTTYReg(data []byte) (Result, error) {
	d := puttyData{sessions: map[string]map[string]string{}, hosts: map[string]string{}}
	var cur map[string]string
	header := regexp.MustCompile(`(?i)^\[HKEY_[^\]]*\\PuTTY\\(?:(SshHostKeys)|Sessions\\([^\\\]]+))\]$`)
	value := regexp.MustCompile(`^"((?:[^"\\]|\\.)*)"=(.*)$`)
	unescape := strings.NewReplacer(`\\`, `\`, `\"`, `"`)
	for _, line := range strings.Split(text(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			cur = nil
			if m := header.FindStringSubmatch(line); m != nil && m[1] != "" {
				cur = d.hosts
			} else if m != nil {
				cur = map[string]string{}
				d.sessions[unmunge(m[2])] = cur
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
			cur[unescape.Replace(m[1])] = unescape.Replace(strings.TrimSuffix(strings.TrimPrefix(m[2], `"`), `"`))
		}
	}
	if len(d.sessions)+len(d.hosts) == 0 {
		return Result{}, errors.New("the file contains no PuTTY sessions")
	}
	return puttyResult(d), nil
}

func unmunge(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func puttyResult(d puttyData) Result {
	r := newResult()
	via := map[int]string{}
	themes := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(d.sessions)) {
		v := d.sessions[name]
		if t, ok := puttyColors(v); ok && themes[fmt.Sprint(t)] == "" {
			themes[fmt.Sprint(t)] = name
			r.Themes = append(r.Themes, Theme{Name: name, Colors: t})
		}
		num := func(k string) int { n, _ := strconv.Atoi(v[k]); return n }
		s := model.Session{ID: store.NewID(), Name: name, Folder: "PuTTY", Host: v["HostName"], Port: num("PortNumber"), Username: v["UserName"]}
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
		s.SSH.NoAgent = v["TryAgent"] == "0"
		s.SSH.ForwardAgent = v["AgentFwd"] == "1"
		s.SSH.ForwardX11 = v["X11Forward"] == "1"
		s.SSH.X11Display = v["X11Display"]
		s.SSH.NoPTY = v["NoPTY"] == "1"
		s.SSH.Command = v["RemoteCommand"]
		if s.Protocol == model.ProtoSSH && puttyWeak(v) {
			s.SSH.Algorithms = "legacy"
		}
		for _, e := range puttyMap(v["Environment"]) {
			s.SSH.Env = append(s.SSH.Env, e[0]+"="+e[1])
		}
		s.Telnet.Passive = v["PassiveTelnet"] == "1"
		s.KeepAlive.Seconds = num("PingInterval")*60 + num("PingIntervalSecs")
		puttyTerminal(&s.Terminal, v)
		puttyLog(&s.Logging, v)
		for _, f := range strings.Split(v["PortForwardings"], ",") {
			if f == "" {
				continue
			}
			if pf, ok := puttyForward(f); ok {
				s.SSH.Forwards = append(s.SSH.Forwards, pf)
			} else {
				r.warn("%s: cannot read SSH tunnel %s", name, f)
			}
		}
		switch m := num("ProxyMethod"); m {
		case 0:
		case 1, 2, 3:
			s.Proxy = model.ProxyOptions{Kind: pick(m, "", "socks4", "socks5", "http"), Host: v["ProxyHost"], Port: num("ProxyPort"), Username: v["ProxyUsername"]}
		case 6: // through another SSH server, which can be the name of a session
			if x, ok := d.sessions[v["ProxyHost"]]; ok && x["HostName"] != "" {
				via[len(r.Sessions)] = v["ProxyHost"]
			} else {
				s.SSH.Jump = []string{Address(v["ProxyUsername"], v["ProxyHost"], num("ProxyPort"))}
			}
		default:
			r.warn("%s: the proxy type is not supported", name)
		}
		r.Sessions = append(r.Sessions, s)
	}
	r.link(via)
	for _, k := range slices.Sorted(maps.Keys(d.hosts)) {
		h, err := puttyHostKey(k, d.hosts[k])
		if err != nil {
			r.warn("host key %s: %v", k, err)
			continue
		}
		r.Hosts = append(r.Hosts, h)
	}
	return r
}

// Address is a jump host as user@host:port.
func Address(user, host string, port int) string {
	if port != 0 && port != 22 {
		host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if user != "" {
		host = user + "@" + host
	}
	return host
}

// puttyWeak tells whether an algorithm that PuTTY warns about by default was
// moved above the warning line.
func puttyWeak(v map[string]string) bool {
	for k, weak := range map[string][]string{"Cipher": {"des", "blowfish", "arcfour"}, "KEX": {"dh-group1-sha1"}} {
		above, _, found := strings.Cut(v[k], "WARN")
		if found && slices.ContainsFunc(strings.Split(above, ","), func(a string) bool { return slices.Contains(weak, a) }) {
			return true
		}
	}
	return false
}

func puttyTerminal(t *model.TerminalOptions, v map[string]string) {
	if v["BackspaceIsDelete"] == "0" {
		t.Backspace = "bs"
	}
	if t.Type = v["TerminalType"]; t.Type == "xterm" {
		t.Type = ""
	}
	// Only what differs from a fresh PuTTY says something about the user.
	if f := v["Font"]; f != "" && f != "Courier New" && v["FontHeight"] != "" {
		t.FontFamily = f
		if n, _ := strconv.Atoi(v["FontHeight"]); n > 0 && n != 10 {
			t.FontSize = float64((n*4 + 1) / 3) // points to pixels
		}
	}
	if n, _ := strconv.Atoi(v["ScrollbackLines"]); n > 2000 {
		t.Scrollback = min(n, 200000)
	}
	switch v["CurType"] {
	case "1":
		t.CursorStyle = "underline"
	case "2":
		t.CursorStyle = "bar"
	}
	switch v["LocalEcho"] {
	case "0":
		t.LocalEcho = "on"
	case "1":
		t.LocalEcho = "off"
	}
	if v["LFImpliesCR"] == "1" {
		t.ImplicitCR = "on"
	}
	// "ISO-8859-1:1998 (Latin-1, West Europe)" and similar
	c, _, _ := strings.Cut(strings.ToLower(v["LineCodePage"]), " ")
	c, _, _ = strings.Cut(c, ":")
	switch {
	case strings.HasPrefix(c, "iso-8859-"), strings.HasPrefix(c, "koi8-"):
		t.Encoding = c
	case strings.HasPrefix(c, "win125"):
		t.Encoding = "windows-" + c[3:]
	case c == "cp437", c == "cp850":
		t.Encoding = c
	}
}

func puttyLog(l *model.LogOptions, v map[string]string) {
	if v["LogType"] != "1" && v["LogType"] != "2" {
		return
	}
	l.Auto, l.Format, l.Overwrite = "on", "clean", "off"
	if v["LogType"] == "2" {
		l.Format = "raw"
	}
	if v["LogFileClash"] == "1" {
		l.Overwrite = "on"
	}
	l.Path = regexp.MustCompile(`&(.)`).ReplaceAllStringFunc(strings.ReplaceAll(v["LogFileName"], "%", "%%"), func(m string) string {
		switch strings.ToLower(m[1:]) {
		case "y":
			return "%Y"
		case "m":
			return "%M"
		case "d":
			return "%D"
		case "t":
			return "%h%m%s"
		case "h":
			return "%H"
		case "p":
			return v["PortNumber"]
		}
		return m
	})
}

// puttyMap reads "key=value,key=value" with backslashes before special ones.
func puttyMap(s string) (out [][2]string) {
	var e [2]string
	at := 0
	add := func() {
		if e[0] != "" {
			out = append(out, e)
		}
		e, at = [2]string{}, 0
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 < len(s):
			i++
			e[at] += s[i : i+1]
		case c == ',':
			add()
		case c == '=' && at == 0:
			at = 1
		default:
			e[at] += s[i : i+1]
		}
	}
	add()
	return out
}

// puttyColors reads the 22 colors, unless they are the ones of a fresh PuTTY.
func puttyColors(v map[string]string) (map[string]string, bool) {
	fresh := strings.Split("187,187,187 255,255,255 0,0,0 85,85,85 0,0,0 0,255,0 0,0,0 85,85,85 187,0,0 255,85,85 0,187,0 85,255,85 187,187,0 255,255,85 0,0,187 85,85,255 187,0,187 255,85,255 0,187,187 85,255,255 187,187,187 255,255,255", " ")
	names := strings.Fields("tink - term - curt cur a0 a8 a1 a9 a2 a10 a3 a11 a4 a12 a5 a13 a6 a14 a7 a15")
	out := map[string]string{}
	own := false
	for i, n := range names {
		c := cmp.Or(v["Colour"+strconv.Itoa(i)], fresh[i])
		var r, g, b uint8
		if _, err := fmt.Sscanf(c, "%d,%d,%d", &r, &g, &b); err != nil {
			return nil, false
		}
		own = own || c != fresh[i]
		if n != "-" {
			out[n] = fmt.Sprintf("#%02x%02x%02x", r, g, b)
		}
	}
	return out, own
}

// puttyHostKey reads an entry such as "rsa2@22:host" = "0x10001,0xc0ff…".
func puttyHostKey(name, value string) (HostKey, error) {
	kind, rest, _ := strings.Cut(name, "@")
	port, host, ok := strings.Cut(rest, ":")
	if !ok || host == "" {
		return HostKey{}, errors.New("cannot read the name")
	}
	host = strings.Trim(unmunge(host), "[]")
	curve := ""
	parts := strings.Split(strings.TrimSpace(value), ",")
	if strings.HasPrefix(kind, "ecdsa-") {
		curve, parts = parts[0], parts[1:]
	}
	var n []*big.Int
	for _, p := range parts {
		x, ok := new(big.Int).SetString(strings.TrimPrefix(p, "0x"), 16)
		if !ok || x.Sign() < 0 || x.BitLen() > 16384 {
			return HostKey{}, errors.New("cannot read the key")
		}
		n = append(n, x)
	}
	want, typ := 2, kind
	switch kind {
	case "rsa2":
		typ = "ssh-rsa"
	case "dss":
		typ, want = "ssh-dss", 4
	case "ssh-ed25519", "ssh-ed448", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521":
	case "rsa":
		return HostKey{}, errors.New("SSH-1 keys are not taken over")
	default:
		return HostKey{}, errors.New("unknown kind of key")
	}
	if len(n) != want {
		return HostKey{}, errors.New("cannot read the key")
	}
	blob := field(nil, []byte(typ))
	switch {
	case curve != "":
		size := map[string]int{"nistp256": 32, "nistp384": 48, "nistp521": 66}[curve]
		if n[0].BitLen() > size*8 || n[1].BitLen() > size*8 {
			return HostKey{}, errors.New("cannot read the key")
		}
		point := make([]byte, 1+2*size)
		point[0] = 4
		n[0].FillBytes(point[1 : 1+size])
		n[1].FillBytes(point[1+size:])
		blob = field(field(blob, []byte(curve)), point)
	case strings.HasPrefix(kind, "ssh-ed"):
		size := 32
		if kind == "ssh-ed448" {
			size = 57
		}
		if n[1].BitLen() > size*8-1 {
			return HostKey{}, errors.New("cannot read the key")
		}
		// The y coordinate, lowest byte first, with the sign of x on top.
		y := n[1].FillBytes(make([]byte, size))
		slices.Reverse(y)
		y[size-1] |= byte(n[0].Bit(0)) << 7
		blob = field(blob, y)
	default:
		for _, x := range n {
			b := x.Bytes()
			if len(b) > 0 && b[0]&0x80 != 0 {
				b = append([]byte{0}, b...)
			}
			blob = field(blob, b)
		}
	}
	return hostKey(net.JoinHostPort(host, port), blob)
}

func field(to, b []byte) []byte {
	return append(binary.BigEndian.AppendUint32(to, uint32(len(b))), b...)
}

func hostKey(addr string, blob []byte) (HostKey, error) {
	// In the list of known hosts these make a pattern, or several names.
	if strings.ContainsAny(addr, "*?!,|# \t\r\n") {
		return HostKey{}, errors.New("the name is not that of one server")
	}
	key, err := ssh.ParsePublicKey(blob)
	if err != nil {
		return HostKey{}, err
	}
	addr = knownhosts.Normalize(addr)
	return HostKey{Host: addr, Type: key.Type(), Line: knownhosts.Line([]string{addr}, key)}, nil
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
