// Package pointed reads what someone points at in the output of a terminal. It
// only looks at text.
package pointed

import (
	"encoding/binary"
	"net/netip"
	"path"
	"regexp"
	"strings"
)

// The kinds of things.
const (
	Address   = "address"
	MAC       = "mac"
	File      = "file" // or a folder
	Container = "container"
	Listener  = "listener" // a port at which a program waits
	Name      = "name"     // any other word
)

// Thing is what a place in a line names.
type Thing struct {
	Kind, Text string
	// Tool runs containers, and On tells that one runs. In front of it stands
	// sudo or doas if it was typed so, also as sudo -u deploy.
	Tool string
	On   bool
	// As is the user that the command had for itself, as with su -c.
	As *Turn
	// Ports of Host, which is the machine itself for a container.
	Host  string
	Ports []int
}

var (
	word  = regexp.MustCompile(`[^\s"'<>|(){}\[\],;=` + "`" + `]+`)
	macs  = regexp.MustCompile(`^(?:[0-9a-fA-F]{4}\.[0-9a-fA-F]{4}\.[0-9a-fA-F]{4}|[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}|[0-9a-fA-F]{2}(?::[0-9a-fA-F]{2}){5}|[0-9a-fA-F]{2}(?:-[0-9a-fA-F]{2}){5}|[0-9a-fA-F]{6}-[0-9a-fA-F]{6})$`)
	file  = regexp.MustCompile(`^(?:/[\w.+@%~\-:]+)+/?$`)
	plain = regexp.MustCompile(`^[A-Za-z0-9][\w.\-]{1,62}$`)
)

// Word is the one at a place of a line, without the marks of a sentence.
func Word(line string, at int) string {
	for _, m := range word.FindAllStringIndex(line, -1) {
		if at >= m[0] && at < m[1] {
			return trimmed(line[m[0]:m[1]])
		}
	}
	return ""
}

// Words are all of a text.
func Words(text string) (out []string) {
	for _, s := range word.FindAllString(text, -1) {
		out = append(out, trimmed(s))
	}
	return out
}

func trimmed(s string) string { return strings.Trim(strings.TrimRight(s, ".:!?"), "*") }

// Read tells what a word names, or nothing. Only a shell has files.
func Read(s string, shell bool) (Thing, bool) {
	if macs.MatchString(s) {
		return Thing{Kind: MAC, Text: s}, true
	}
	if a, ok := address(s); ok {
		return Thing{Kind: Address, Text: a}, true
	}
	// A path of one word, such as /24 or /help, is mostly something else.
	if shell && file.MatchString(s) && (strings.Count(s, "/") > 1 || strings.HasPrefix(s, "/etc") || strings.HasPrefix(s, "/var")) {
		return Thing{Kind: File, Text: path.Clean(s)}, true
	}
	// Numbers alone are masks, versions and counts.
	if plain.MatchString(s) && strings.Trim(s, "0123456789.-_") != "" {
		return Thing{Kind: Name, Text: s}, true
	}
	return Thing{}, false
}

// Network tells that the address at a place stands for a whole network, as the
// one before a mask in "permit 10.0.0.0 0.0.0.255".
func Network(line string, at int) bool {
	for _, m := range word.FindAllStringIndex(line, -1) {
		if at < m[0] || at >= m[1] {
			continue
		}
		a, err := netip.ParseAddr(line[m[0]:m[1]])
		b, err2 := netip.ParseAddr(word.FindString(line[m[1]:]))
		if err != nil || err2 != nil || !a.Is4() || !b.Is4() {
			return false
		}
		hosts := binary.BigEndian.Uint32(b.AsSlice())
		if hosts>>24 == 255 {
			hosts = ^hosts
		}
		return hosts>>24 == 0 && hosts > 1 && binary.BigEndian.Uint32(a.AsSlice())&hosts == 0
	}
	return false
}

// address leaves out what nobody connects to, such as masks and networks.
func address(s string) (string, bool) {
	if x, err := netip.ParsePrefix(s); err == nil {
		if !x.IsSingleIP() && x.Masked().Addr() == x.Addr() && x.Bits() < x.Addr().BitLen()-1 {
			return "", false
		}
		s = x.Addr().String()
	}
	s, _, _ = strings.Cut(s, "%")   // an interface
	if strings.Count(s, ":") == 1 { // a port
		s, _, _ = strings.Cut(s, ":")
	}
	a, err := netip.ParseAddr(s)
	if err != nil || !a.IsGlobalUnicast() || a.Is4In6() {
		return "", false
	}
	if b := a.AsSlice(); a.Is4() && (b[0] == 0 || b[0] >= 224) {
		return "", false
	}
	return a.String(), true
}
