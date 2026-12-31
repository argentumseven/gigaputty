package diff

import (
	"regexp"
	"strings"
)

// View selects original, one-based line numbers. Numbers may be discontiguous
// (e.g. Junos set commands for one interface). An empty view has no lines.
type View struct {
	Lines   []string
	Numbers []int
	Ignored map[int]bool
}

// Align removes exclusions before matching, then weaves them back in as
// non-differences. No excluded line can anchor, consume or mask another line.
// Pair numbers always point into the original sources, even for excerpts.
func Align(a, b View, key func(string) string) []Pair {
	included := func(v View) []string {
		lines := make([]string, 0, len(v.Numbers))
		for _, n := range v.Numbers {
			if !v.Ignored[n] {
				lines = append(lines, v.Lines[n-1])
			}
		}
		return lines
	}
	pairs := Compare(included(a), included(b), key)
	out := make([]Pair, 0, len(pairs))
	skip := func(v *View) int {
		if len(v.Numbers) == 0 || !v.Ignored[v.Numbers[0]] {
			return 0
		}
		n := v.Numbers[0]
		v.Numbers = v.Numbers[1:]
		return n
	}
	flush := func() {
		for {
			l, r := skip(&a), skip(&b)
			if l == 0 && r == 0 {
				return
			}
			out = append(out, Pair{l, r, true})
		}
	}
	for _, p := range pairs {
		flush()
		if p.A != 0 {
			p.A, a.Numbers = a.Numbers[0], a.Numbers[1:]
		}
		if p.B != 0 {
			p.B, b.Numbers = b.Numbers[0], b.Numbers[1:]
		}
		out = append(out, p)
	}
	flush()
	return out
}

var (
	junos  = regexp.MustCompile(`^set (interfaces \S+|protocols bgp group \S+|protocols \S+|system|routing-options|routing-instances \S+|policy-options (?:policy-statement|prefix-list) \S+|vlans \S+|firewall (?:family \S+ )?filter \S+)(?: |$)`)
	stanza = regexp.MustCompile(`^(?:interface|vlan|router|ip access-list|ipv6 access-list|line|route-map|class-map|policy-map|vrf definition|address-family|ip vrf|vrf context|vlan-group) \S`)
	ini    = regexp.MustCompile(`^\[[^\[\]]+\]$`)
)

// Sections recognizes IOS-style stanzas, Junos display-set groups and INI
// headings. Repeated headings share a section, in the original line order.
func Sections(lines []string) map[string][]int {
	out := map[string][]int{}
	name := ""
	inINI := false
	for i, line := range lines {
		s := strings.TrimSpace(line)
		switch {
		case len(s) <= 200 && ini.MatchString(s):
			name, inINI = s, true
		case inINI:
		case strings.HasPrefix(s, "set "):
			name = ""
			if m := junos.FindStringSubmatch(s); m != nil && len(m[1]) <= 200 {
				name = m[1]
			}
		case line != "" && line[0] != ' ' && line[0] != '\t' && !strings.HasPrefix(s, "---- Page "):
			name = ""
			if len(s) <= 200 && stanza.MatchString(s) {
				name = s
			}
		}
		if name != "" {
			out[name] = append(out[name], i+1)
		}
	}
	return out
}

var (
	byteCount  = regexp.MustCompile(`^Current configuration\s*:\s*[0-9]+ bytes\s*$`)
	changeTime = regexp.MustCompile(`^(!+ ?Last configuration change at |## Last (?:commit|changed): )([0-9]{4}-[0-9]{2}-[0-9]{2} )?[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?: [+-]?[0-9:]+| [A-Z]{2,5}| [A-Z][a-z]{2}| [0-9]{1,4})*\b`)
)

// MetadataKey ignores known device-generated fields only. Preserve attribution
// and any other text on a matching line.
func MetadataKey(line string) string {
	if byteCount.MatchString(line) {
		return "Current configuration : <bytes>"
	}
	if m := changeTime.FindStringSubmatchIndex(line); m != nil {
		return line[:m[3]] + "<time>" + line[m[1]:]
	}
	return line
}
