package rx

import (
	"strings"
	"testing"
)

func TestNeeds(t *testing.T) {
	line := func(s string) *Line { return new(Line).Read(s) }
	for _, c := range []struct {
		pattern string
		yes, no string
	}{
		{`\b(?:up|unset)\b`, "is UP", "is down"},
		{`(?<!\S)err(?:or|s)?(?!\S)`, "an ERR", "all fine"},
		{`(?<=vlan )\d+`, "vlan 7", "7 names"},
		{`(?<=\bCOMMAND=)\S.*`, "; COMMAND=/bin/ls", "comma ls"},
		{`\w+(?=(?:\[\d+\])?: fail)`, "sshd[1]: fail", "sshd[1]: ok"},
		{`\bGi\d+/\d+`, "gi0/1", "te0/1"},
		{`a?b+c{2}`, "bcc", "xyz"},
		{`[ab]x|cd`, "AX", "ab"},
		{`(?>down)`, "Down", "up"},
	} {
		re, err := Compile(c.pattern, false)
		if err != nil {
			t.Fatal(err)
		}
		if len(re.need) == 0 || !re.May(line(c.yes)) || re.May(line(c.no)) {
			t.Errorf("%s: %v on %q, %v on %q", c.pattern, re.May(line(c.yes)), c.yes, re.May(line(c.no)), c.no)
		}
	}
	// Nothing can be said about these, or a wrong guess would hide a match.
	for pattern, text := range map[string]string{
		`.*`: "x", `[^a]`: "b", `(x)?\1`: "", `[a-z-[aeiou]](?=x)`: "bx", `k(?!z)`: "K", `s`: "ſ", `(?=ab)?c`: "c",
		`\d(?!x)`: "٣", `a*(?!q)`: "", `(?<n>a)|\k<n>b`: "a", `😀+`: "😀", `[\]a(](?=b)`: "]b", `(?:x|)y?`: "", `a(?=ab)?`: "a", `(?=ab|)a`: "a", `(?:(?<=x)|y)z`: "yz", `a(?=(?!b).)`: "ac",
	} {
		re, err := Compile(pattern, false)
		if err != nil {
			continue
		}
		if !re.May(line(text)) {
			t.Errorf("%s would miss %q", pattern, text)
		}
	}
}

// Whatever a pattern matches, the check in front of it must let through.
func FuzzNeeds(f *testing.F) {
	for _, p := range []string{`\b(up|down)\b`, `(?<!x)[0-9]{1,3}(?=\.)`, `Gi(?:gabitEthernet)?\d/\d`, `a(?!b)|[^c]d`, `(?i:SK)s+`, `(?<=by |for (?!x))\w+(?= from)`, `a(?=a?b|c)b?`} {
		f.Add(p, "GigabitEthernet1/0 is up 10.1.1.1 ask", true)
	}
	f.Fuzz(func(t *testing.T, pattern, text string, matchCase bool) {
		if len(pattern) > 60 || len(text) > 200 || strings.ContainsAny(text, "\r\n") {
			return
		}
		re, err := Compile(pattern, matchCase)
		if err != nil {
			return
		}
		if re.Match(text) && !re.May(new(Line).Read(text)) {
			t.Errorf("%q would miss %q", pattern, text)
		}
	})
}

func BenchmarkLine(b *testing.B) {
	s := strings.Repeat("interface up 10.1.1.1 ", 5)
	re, _ := Compile(`\b(?:error|failed|refused|denied)\b`, false)
	for b.Loop() {
		re.May(new(Line).Read(s))
	}
}
