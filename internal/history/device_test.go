package history

import (
	"strings"
	"testing"
)

func TestDevice(t *testing.T) {
	for _, x := range []struct{ name, text, want string }{
		{"bash with times", "garbage of the line that was typed\n  501  2026-12-24 10:11:12 ls -la\n  502  2026-12-24 10:12:00 for i in 1 2; do\n10 echo\ndone\n  503  2026-12-25 08:00:00 2to3 x.py\n", "2026-12-24 10:11:12 : ls -la\n2026-12-24 10:12:00 : for i in 1 2; do⏎10 echo⏎done\n2026-12-25 08:00:00 : 2to3 x.py"},
		{"bash that has kept no times", strings.Repeat("  1  2026-12-25 10:00:00 a\n", 0) + "    1  2026-12-25 10:00:00 a\n    2  2026-12-25 10:00:00 b\n    3  2026-12-25 10:00:00 c\n    4  2026-12-25 10:00:00 d\n    5  2026-12-25 10:00:00 e\n    6  2026-12-25 10:00:00 f\n    7  2026-12-25 10:05:00 g\n", ": a\n: b\n: c\n: d\n: e\n: f\n2026-12-25 10:05:00 : g"},
		{"zsh", "    1* 2026-12-24 10:11 ls\n    2  2026-12-24 10:12 cd /etc\n", "2026-12-24 10:11 : ls\n2026-12-24 10:12 : cd /etc"},
		{"fish, the latest first", "2026-12-25 10:12:00 cd /etc\n2026-12-24 10:11:12 ls\n", "2026-12-24 10:11:12 : ls\n2026-12-25 10:12:00 : cd /etc"},
		{"BusyBox", "   0 ls\n   1 cd /etc\n", ": ls\n: cd /etc"},
		{"IOS", "  enable\n  show ip int brief\n  configure terminal\n  show history\n", ": enable\n: show ip int brief\n: configure terminal"},
		{"IOS, archive", " idx   sess           user@line      Logged command\n    1     1        console@console  |  logging enable\n    2     2          admin@vty0     |interface GigabitEthernet1/0/3\n    3     2          admin@vty0     | description uplink\n    4     2          admin@vty0     | shutdown\n    5     2          admin@vty0     |router bgp 65000\n    6     2          admin@vty0     | address-family ipv4\n    7     2          admin@vty0     |  neighbor 10.0.0.1 activate\n    8     3   unknown user@vty1     |vlan 20\n", `console config: logging enable
admin config: interface GigabitEthernet1/0/3
admin config [interface GigabitEthernet1/0/3]: description uplink
admin config [interface GigabitEthernet1/0/3]: shutdown
admin config: router bgp 65000
admin config [router bgp 65000]: address-family ipv4
admin config [router bgp 65000 / address-family ipv4]: neighbor 10.0.0.1 activate
unknown user config: vlan 20`},
		{"NX-OS", `Sun Apr 27 04:56:25 2014:type=update:id=10.10.10.10@pts/2:user=admin1: cmd=configure terminal ; interface Ethernet114/1/1 (SUCCESS)
Sun Apr 27 04:56:30 2014:type=update:id=10.10.10.10@pts/2:user=admin1: cmd=configure terminal ; interface Ethernet114/1/1 ; shutdown (REDIRECT)
Sun Apr 27 04:56:30 2014:type=update:id=10.10.10.10@pts/2:user=admin1: cmd=configure terminal ; interface Ethernet114/1/1 ; shutdown (SUCCESS)
Sat Oct  5 01:39:06 2024:type=update:id=vsh.bin.10027:user=admin:cmd=configure terminal ; aaa bypass (FAILURE)
Sat Oct  5 01:40:06 2024:type=update:id=console0:user=admin:cmd=copy running-config startup-config (SUCCESS)
`, `Sun Apr 27 04:56:25 2014 admin1 config: interface Ethernet114/1/1
Sun Apr 27 04:56:30 2014 admin1 config [interface Ethernet114/1/1]: shutdown
Sat Oct  5 01:39:06 2024 admin config REFUSED: aaa bypass
Sat Oct  5 01:40:06 2024 admin enable: copy running-config startup-config`},
		{"Junos", "  16:51:48 -- show version\n  16:52:01 -- configure\n", "16:51:48 : show version\n16:52:01 : configure"},
		{"Junos, all users", "Dec 25 10:11:12  fw-01 mgd[4163]: UI_CMDLINE_READ_LINE: User 'admin', command 'show version '\nDec 25 10:11:13  fw-01 mgd[4163]: UI_CHILD_START: Starting child\nDec 25 10:12:00  fw-01 mgd[4163]: UI_CMDLINE_READ_LINE: User 'lab', command 'set interfaces ge-0/0/3 disable '\n", "Dec 25 10:11:12 admin: show version\nDec 25 10:12:00 lab: set interfaces ge-0/0/3 disable"},
		{"sudo", "2026-12-25T10:11:12+00:00 web-01 sudo[4211]:      ops : TTY=pts/0 ; PWD=/etc/nginx ; USER=root ; COMMAND=/usr/bin/systemctl restart nginx\n2026-12-25T10:12:12+00:00 web-01 sudo[4212]:      eve : user NOT in sudoers ; TTY=pts/1 ; PWD=/home/eve ; USER=root ; COMMAND=/usr/bin/id\n2026-12-25T10:13:12+00:00 web-01 sudo[4213]:      ops : TTY=pts/0 ; PWD=/ ; USER=postgres ; COMMAND=/usr/bin/psql\n", "2026-12-25 10:11:12+00:00 ops root in /etc/nginx: /usr/bin/systemctl restart nginx\n2026-12-25 10:12:12+00:00 eve root in /home/eve REFUSED: /usr/bin/id\n2026-12-25 10:13:12+00:00 ops as postgres in /: /usr/bin/psql"},
		{"PowerShell", "Get-Service\ncd C:\\inetpub\n2 + 2\n", ": Get-Service\n: cd C:\\inetpub\n: 2 + 2"},
		{"OS10", "1 Thu Apr 20 19:44:38 UTC 2017 show vlan\n2 Thu Apr 20 19:47:01 UTC 2017 show version\n", "Thu Apr 20 19:44:38 UTC 2017 : show vlan\nThu Apr 20 19:47:01 UTC 2017 : show version"},
		{"nothing", "\n", ""},
	} {
		got := []string{}
		for _, e := range parseDevice(x.text, "show history") {
			got = append(got, strings.TrimSpace(e.When+" "+show(e)))
		}
		if g := strings.Join(got, "\n"); g != x.want {
			t.Errorf("%s:\n%s\nwant\n%s", x.name, g, x.want)
		}
	}
}

func TestSources(t *testing.T) {
	for _, x := range []struct{ system, bar, line, want string }{
		{"cisco-ios", "", "sw-01#", "show history"},
		{"cisco-ios", "", "sw-01(config-if)#", "do show history"},
		{"cisco-ios", "cisco-nxos", "nx-01# ", "show accounting log"},
		{"cisco-ios", "cisco-nxos", "nx-01(config)# ", "show accounting log"},
		{"cisco-asa", "cisco-ftd", "> ", "history 0"},
		{"network-generic", "juniper", "root> ", "show cli history"},
		{"", "juniper-srx", "root# ", "run show cli history"},
		{"", "huawei", "<core-1>", "display history-command"},
		{"", "cisco-ios-router", "r(config)#", "do show history"},
		{"", "f5", "admin@(ltm)(tmos)# ", "show cli history"},
		{"", "mikrotik", "[admin@router] > ", "/system history print detail without-paging"},
		{"juniper-junos", "juniper-srx", "admin@fw-01> ", "show cli history"},
		{"juniper-junos", "", "root@fw-01% ", Shell},
		{"juniper-junos", "", "admin@fw-01# ", "run show cli history"},
		{"arista-eos", "", "[admin@leaf-01 ~]$ ", Shell},
		{"linux-admin", "linux-debian", "ops@web-01:~$ ", Shell},
		{"linux-admin", "", "➜  ~ ", Shell},
		{"checkpoint-gaia", "", "[Expert@gw-01:0]# ", Shell},
		{"checkpoint-gaia", "", "gw-01> ", "history"},
		{"windows-admin", "", "PS C:\\> ", "Get-Content (Get-PSReadLineOption).HistorySavePath"},
		{"windows-admin", "", "ops@DC-01 C:\\Users\\ops>", "doskey /history"},
		{"", "", "ops@web-01:~$ ", Shell},
	} {
		if s := Sources(x.system, x.bar, x.line); len(s) == 0 || s[0].Command != x.want {
			t.Errorf("%s, %s, %s: %v", x.system, x.bar, x.line, s)
		}
	}
	if s := Sources("fortinet-fortios", "", "edge-01 # "); s != nil {
		t.Errorf("nobody knows one for FortiGate: %v", s)
	}
}
