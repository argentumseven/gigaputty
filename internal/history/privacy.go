package history

import (
	"net/netip"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/store"
)

const HiddenCommand = "COMMAND HIDDEN"

// protect replaces parsed entries before they reach a client or long-term
// storage. Build a new value so additional parser fields default to private.
// A sub-string of the echo could otherwise keep the entire prompt alive.
func protect(list []Typed) []Typed {
	for i := range list {
		list[i] = protected(list[i])
	}
	return list
}

func protected(raw Typed) Typed {
	e := Typed{At: raw.At, Shell: raw.Shell, at: raw.at, Origin: raw.Origin, RowsBack: raw.RowsBack, stamp: raw.stamp, After: raw.After}
	if raw.When != "" {
		for _, layout := range []string{time.DateTime, "2006-01-02 15:04", time.TimeOnly, "Jan 2 15:04:05", time.ANSIC, time.RFC3339} {
			if t, err := time.Parse(layout, raw.When); err == nil {
				e.When = t.Format(layout)
				break
			}
		}
	}
	if v, ok := strings.CutSuffix(raw.Command, " …"); raw.Hidden && ok && verb.MatchString(v) {
		e.Command, e.Hidden = strings.ToLower(v)+" …", true
	} else {
		e.Command, e.Hidden = displayCommand(raw.Command)
	}
	if raw.Cut || raw.Hidden && !e.Hidden {
		e.Command, e.Hidden = HiddenCommand, true
	}
	if e.Hidden {
		return e
	}
	switch raw.Level {
	case "enable", "config", "user":
		e.Level = strings.Clone(raw.Level)
	case "root", "privileged":
		e.Level = "privileged"
	}
	if raw.Refused != "" {
		e.Refused = "Command refused"
	}
	// An entire path is needed to copy with context. Never splice around a
	// hidden parent or use a device-supplied name as a command.
	if raw.Known && len(raw.Path) > 0 {
		for _, step := range raw.Path {
			if !configStep.MatchString(step) {
				e.Path = nil
				return e
			}
			e.Path = append(e.Path, strings.Clone(step))
		}
		e.Known = true
	}
	return e
}

// Only fixed, shipped strings qualify. Never consult editable bars, snippets,
// button labels, user-supplied parameters, or expanded macro values.
var commands = sync.OnceValue(func() map[string]bool {
	m := map[string]bool{}
	for _, bar := range store.BuiltinBars() {
		for _, b := range bar.Buttons {
			if b.Action != "send" || strings.Contains(b.Value, "{{") {
				continue
			}
			for _, cmd := range strings.Split(b.Value, "\\r") {
				if cmd != "" && !strings.ContainsAny(cmd, "\\\r\n") {
					m[strings.ToLower(strings.TrimSpace(cmd))] = true
				}
			}
		}
	}

	// Extra complete spellings, grouped by command family. There is no
	// prefix matching here. Even a single additional word needs validation.
	add := func(prefix string, forms ...string) {
		for _, form := range forms {
			m[prefix+form] = true
		}
	}
	add("show ", "conn", "xlate", "nat", "access-list", "failover", "route", "routes", "version", "ver",
		"clock", "users", "tech", "tech-support", "history", "cli history", "interfaces", "interface",
		"int", "int status", "ip int br", "ip int brief", "ip interface br", "ip interface brief",
		"ip route", "ip arp", "ip bgp", "ip bgp summary", "ip ospf neighbor", "ipv6 route",
		"bgp summary", "arp", "lldp neighbors", "cdp neighbors", "vlan", "vlan brief", "log",
		"logging", "run", "running-config", "startup-config", "config", "configuration", "system uptime",
		"interfaces terse", "interfaces descriptions", "chassis hardware", "route summary", "route detail",
		"route extensive", "route hidden", "route active-path", "route forwarding-table", "system information",
		"ospf neighbor", "ospf database", "isis adjacency", "route table inet.0", "route table inet6.0",
		"route table mpls.0", "route table bgp.l3vpn.0", "system processes extensive", "system storage")
	add("show route protocol ", "bgp", "isis", "ospf", "ospf3", "static", "direct", "local")
	add("display ", "version", "interface brief", "ip routing-table", "current-configuration",
		"history-command", "arp", "bgp peer", "ospf peer", "device", "vlan")
	add("", "enable", "en", "disable", "conf", "conf t", "configure", "configure terminal",
		"configure exclusive", "configure private", "system-view", "end", "exit", "quit", "back",
		"return", "top", "up", "next", "commit", "commit check", "commit and-quit", "discard",
		"rollback", "save", "shut", "no shut", "shutdown", "no shutdown", "terminal length 0",
		"terminal monitor", "terminal no monitor", "write memory", "copy running-config startup-config",
		"/ip address print", "/ip route print", "/interface print", "/system resource print")
	add("", "ls", "ls -l", "ls -a", "ls -la", "ls -al", "ls -lh", "ls -lah", "ls -alh",
		"cd", "cd /", "cd ..", "pwd", "date", "uptime", "clear", "history", "whoami", "hostname",
		"id", "uname", "uname -a", "uname -r", "df", "df -h", "free", "free -h", "top", "ps",
		"ps aux", "ps -ef", "ss", "ss -tulpn", "ifconfig", "netstat", "netstat -an", "docker ps",
		"docker ps -a", "kubectl get nodes", "kubectl get pods", "kubectl get services")
	add("ip ", "a", "addr", "address", "link", "r", "route", "neigh", "addr show", "link show", "route show")
	add("", "dir", "cls", "ver", "systeminfo", "ipconfig", "ipconfig /all", "route print", "arp -a",
		"tasklist", "doskey /history", "netstat -ano")
	add("get-", "date", "service", "process", "childitem", "location", "history", "netadapter",
		"netipconfiguration", "netroute", "netipaddress", "computerinfo", "nettcpconnection")
	add("", "/help", "/exit", "/clear", "/bye", "/new", "hermes")
	return m
})

// Named hosts, paths, VRFs, communities and IPv6 zone identifiers are free
// text. Only numeric addresses and structured interfaces can be shown.
const port = "(?:(?:fa|fastethernet|gi|gigabitethernet|te|tengige|tengigabitethernet|fo|fortygige|" +
	"hu|hundredgige|eth|et|ethernet|po|port-channel|vlan|vl|loopback|lo|ae|irb|reth|bond|bridge|" +
	"tunnel|twe|twentyfivegige|hundredgigabitethernet|x?ge|10ge|25ge|40ge|100ge|ether|sfp|swp|" +
	"port|[gxfemt]e-|et-|mgmt|ens|enp) ?[0-9]{1,4}(?:/[0-9]{1,4}){0,4}(?:[.:][0-9]{1,4})?|" +
	"[0-9]{1,3}/[0-9]{1,3}/[0-9]{1,3})"

var (
	configStep = regexp.MustCompile("(?i)^(?:(?:interface|int|edit interfaces) " + port +
		"|vlan [0-9]{1,4}|(?:configure|conf) (?:terminal|t)|config system interface)$")
	portCommand = regexp.MustCompile("^(?:(?:show|display) (?:int|ports?|interfaces?(?: ethernet)?|running-config interfaces?|" +
		"current-configuration interface|interfaces diagnostics optics)|ip (?:addr|link) show(?: dev)?|get hardware nic) " +
		port + "(?: brief| terse| detail| extensive| status| counters| description| transceiver)?$")
	vlanCommand   = regexp.MustCompile("^(?:(?:show|display) vlan(?: id)?|show ports?) [0-9]{1,4}$")
	addressPrefix = regexp.MustCompile("^(?:ping6?|traceroute6?|tracert|test-connection|test-netconnection|execute (?:ping|traceroute)|" +
		"show (?:conn address|route(?: destination)?|ip route|ipv6 route|ip bgp|ip arp|arp|bgp neighbors?|ip bgp neighbors|" +
		"route forwarding-table destination|security flow session (?:source|destination)-prefix|session all filter (?:source|destination))|" +
		"display (?:ip routing-table|ipv6 routing-table|arp)|get router info routing-table details|ip route get)$")
	macCommand = regexp.MustCompile("^(?:show (?:fdb|mac-address|mac[ -]address-table address|wireless client mac-address)|display mac-address) " +
		"(?:(?:[a-f0-9]{2}:){5}[a-f0-9]{2}|(?:[a-f0-9]{4}[.-]){2}[a-f0-9]{4})(?: detail)?$")

	sensitive = regexp.MustCompile("(?i)(?:@|://|\\b(?:user(?:name)?s?|logins?|accounts?|identity|password|passphrase|passwd|pwd|" +
		"pass|secret|credentials?|key|community|snmp-server|auth(?:entication)?|authorization|token|cookie|bearer|" +
		"api[-_]?key|access[-_]?key|private[-_]?key|pre[-_]?shared|psk|radius|tacacs|sudo|ssh|su|pin|otp|ntlm|" +
		"hash|chap|ldap|binddn)\\b|(?:^| )-[up]\\S*)")
	// A partial entry exposes only a fixed keyword and is never actionable.
	verb = regexp.MustCompile("^(?:show|sh|display|get|list|diagnose|monitor|run|do|execute|print|ping|ping6|traceroute|" +
		"tracert|interface|int|configure|config|edit|set|delete|no|clear|commit|request|test|ip|ls|cd|cat|echo|grep|" +
		"tail|head|ps|systemctl|journalctl|docker|kubectl|git|dir|get-service|get-process|get-childitem|test-netconnection)$")
)

func recognized(cmd string) bool {
	if commands()[cmd] {
		return true
	}
	for _, prefix := range []string{"do ", "run "} {
		if rest, ok := strings.CutPrefix(cmd, prefix); ok && (strings.HasPrefix(rest, "show ") || strings.HasPrefix(rest, "sh ")) {
			cmd = rest
			break
		}
	}
	if rest, ok := strings.CutPrefix(cmd, "sh "); ok {
		cmd = "show " + rest
	}
	if strings.HasPrefix(cmd, "show ") {
		for _, modifier := range []string{" | no-more", " | count", " | display set"} {
			if rest, ok := strings.CutSuffix(cmd, modifier); ok {
				cmd = rest
				break
			}
		}
	}
	if commands()[cmd] || configStep.MatchString(cmd) || portCommand.MatchString(cmd) ||
		vlanCommand.MatchString(cmd) || macCommand.MatchString(cmd) {
		return true
	}
	i := strings.LastIndexByte(cmd, ' ')
	if i < 0 || !addressPrefix.MatchString(cmd[:i]) {
		return false
	}
	arg := cmd[i+1:]
	if ip, err := netip.ParseAddr(arg); err == nil {
		return ip.Zone() == ""
	}
	_, err := netip.ParsePrefix(arg)
	return err == nil
}

func displayCommand(text string) (string, bool) {
	// Reject control characters, non-ASCII lookalikes and multi-line
	// submissions before normalizing or interpreting any text.
	if len(text) == 0 || len(text) > 1024 || strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) >= 0 {
		return HiddenCommand, true
	}
	cmd := strings.Trim(text, " ")
	lower := strings.ToLower(cmd)
	if recognized(lower) {
		return strings.Clone(cmd), false
	}
	if v, args, ok := strings.Cut(lower, " "); ok && args != "" && verb.MatchString(v) && !sensitive.MatchString(lower) && !secretWord.MatchString(lower) && !strings.ContainsAny(lower, ";|&$\x60<>") {
		return v + " …", true
	}
	return HiddenCommand, true
}
