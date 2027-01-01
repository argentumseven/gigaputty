package pointed

import (
	"strings"
	"testing"
)

func TestRead(t *testing.T) {
	for _, tc := range []struct {
		line, at string
		shell    bool
		want     string
	}{
		{"Internet  10.20.0.7   12   001a.2b3c.4d5e  ARPA   Vlan20", "20.0", false, "address 10.20.0.7"},
		{"Internet  10.20.0.7   12   001a.2b3c.4d5e  ARPA   Vlan20", "1a.2b", false, "mac 001a.2b3c.4d5e"},
		{"    inet 10.0.0.5/24 brd 10.0.0.255 scope global eth0", "10.0.0.5", true, "address 10.0.0.5"},
		{"10.0.0.0/24 dev eth0", "10.0", true, ""},
		{"tcp  LISTEN 0 128 192.0.2.4:22  0.0.0.0:*", "192", true, "address 192.0.2.4"},
		{"tcp  LISTEN 0 128 192.0.2.4:22  0.0.0.0:*", "0.0.0", true, ""},
		{"inet6 2001:db8::5/64 scope global", "db8", true, "address 2001:db8::5"},
		{"inet6 fe80::1/64 scope link", "fe80", true, ""},
		{"ip address 10.0.0.1 255.255.255.0", "255", false, ""},
		{"access-list 1 permit 10.0.0.0 0.0.0.255", "0.0.0.255", false, ""},
		{"see /var/log/nginx/error.log.", "error", true, "file /var/log/nginx/error.log"},
		{"see /var/log/nginx/error.log.", "error", false, ""},
		{"see (/etc/hosts)", "hosts", true, "file /etc/hosts"},
		{"a /24 network, or/and /help", "/24", true, ""},
		{"a /24 network, or/and /help", "/help", true, ""},
		{"core-sw1.example.com  Gig 1/0/1   157   R S I  C9300", "core", false, "name core-sw1.example.com"},
		{"--force", "force", true, ""},
		{"host=db1;rm -rf /", "db1", true, "name db1"},
		{"12:30:45 up 3 days", "12", true, ""},
		{"1.2.3", "1", true, ""},
	} {
		got := ""
		if x, ok := Read(Word(tc.line, strings.Index(tc.line, tc.at)), tc.shell); ok {
			got = x.Kind + " " + x.Text
		}
		if got != tc.want {
			t.Errorf("%s at %s: %q, not %q", tc.line, tc.at, got, tc.want)
		}
	}
	for line, want := range map[string]bool{
		"permit tcp 10.0.5.0 0.0.0.255 any":        true,
		"ip route 10.0.5.0 255.255.255.0 10.0.0.2": true,
		"ip address 10.0.5.1 255.255.255.0":        false,
		"permit ip host 10.0.5.0 any":              false,
		"permit ip 10.0.5.0 0.0.0.0 any":           false, // this one alone
		"ip address 10.0.5.0 255.255.255.254":      false, // one end of a link
		"Internet 10.0.5.0 12 001a.2b3c.4d5e":      false,
		"10.0.5.0":                                 false,
	} {
		if got := Network(line, strings.Index(line, "10.0.5.")); got != want {
			t.Errorf("%s is a network: %v", line, got)
		}
	}
	if x, _ := Read("001a4b-334455", false); x.Kind != MAC {
		t.Error("the address of a ProCurve is", x)
	}
	if Word("a  b", 1) != "" || Word("ab", 9) != "" || Word("", 0) != "" || Word("ab", -1) != "" {
		t.Error("a word where there is none")
	}
}
