package history

import (
	"strings"
	"testing"
)

// parse runs a transcript. The first command of it was typed, and all lines were
// sent with Enter but those that end with a tab.
func parse(text string, cols int) []Typed {
	lines, spots, now := transcript(text)
	return parseWindow(lines, spots, now, cols)
}

func transcript(text string) (lines []Line, spots []Spot, now string) {
	raw := strings.Split(strings.TrimPrefix(text, "\n"), "\n")
	for i, l := range raw[:len(raw)-1] {
		text := strings.TrimSuffix(l, "\t")
		lines = append(lines, Line{text, int64(i)})
		if p, ok := read(text); ok && p.command != "" {
			if len(spots) == 0 {
				spots = append(spots, Spot{Line: i, Col: p.start})
			}
			if text == l {
				spots = append(spots, Spot{Line: i, Enters: 1})
			}
		}
	}
	return lines, spots, raw[len(raw)-1]
}

func show(e Typed) string {
	s := e.Level
	if e.User != "" {
		s = strings.TrimSpace(e.User + " " + s)
	}
	if len(e.Path) > 0 {
		s += " [" + strings.Join(e.Path, " / ") + "]"
	}
	if e.Dir != "" {
		s += " in " + e.Dir
	}
	if e.Refused != "" {
		s += " REFUSED"
	}
	if e.Cut {
		s += " CUT"
	}
	return strings.TrimSpace(s) + ": " + strings.ReplaceAll(e.Command, "\n", "⏎")
}

var transcripts = []struct{ name, text, want string }{
	{"IOS", `
sw-01>enable
Password:
sw-01#conf t
Enter configuration commands, one per line.  End with CNTL/Z.
sw-01(config)#interface Gi1/0/3
sw-01(config-if)#description uplink
sw-01(config-if)#shutdown
sw-01(config-if)#int gi1/0/4
sw-01(config-if)#shutdwn
                  ^
% Invalid input detected at '^' marker.

sw-01(config-if)#do show ip int brief
Interface              IP-Address      OK? Method Status                Protocol
sw-01(config-if)#exit
sw-01(config)#router bgp 65000
sw-01(config-router)#address-family ipv4
sw-01(config-router-af)#neighbor 10.0.0.1 activate
sw-01(config-router-af)#exit
sw-01(config-router)#neighbor 10.0.0.1 shutdown
sw-01(config-router)#vlan 20
sw-01(config-vlan)#name users
sw-01(config-vlan)#end
sw-01#write memory
Building configuration...
sw-01#`, `
user: enable
enable: conf t
config: interface Gi1/0/3
config [interface Gi1/0/3]: description uplink
config [interface Gi1/0/3]: shutdown
config [interface Gi1/0/3]: int gi1/0/4
config [int gi1/0/4] REFUSED: shutdwn
config [int gi1/0/4]: do show ip int brief
config [int gi1/0/4]: exit
config: router bgp 65000
config [router bgp 65000]: address-family ipv4
config [router bgp 65000 / address-family ipv4]: neighbor 10.0.0.1 activate
config [router bgp 65000 / address-family ipv4]: exit
config [router bgp 65000]: neighbor 10.0.0.1 shutdown
config [router bgp 65000]: vlan 20
config [vlan 20]: name users
config [vlan 20]: end
enable: write memory`},
	{"a refused interface is no level", `
sw-01(config)#interface Gi1/0/3
sw-01(config-if)#interface Gi9/9/9
                           ^
% Invalid input detected at '^' marker.

sw-01(config-if)#shutdown
sw-01(config-if)#`, `
config: interface Gi1/0/3
config [interface Gi1/0/3] REFUSED: interface Gi9/9/9
config [interface Gi1/0/3]: shutdown`},
	{"it began in the middle", `
sw-01(config-if)#shutdown
sw-01(config-if)#interface Gi1/0/9
sw-01(config-if)#no shutdown
sw-01(config-if)#`, `
config [(config-if)]: shutdown
config [(config-if)]: interface Gi1/0/9
config [(config-if)]: no shutdown`},
	{"IOS XR", `
RP/0/RP0/CPU0:pe-01#conf
RP/0/RP0/CPU0:pe-01(config)#router bgp 65000
RP/0/RP0/CPU0:pe-01(config-bgp)#neighbor 10.0.0.1
RP/0/RP0/CPU0:pe-01(config-bgp-nbr)#address-family ipv4 unicast
RP/0/RP0/CPU0:pe-01(config-bgp-nbr-af)#route-policy PASS in
RP/0/RP0/CPU0:pe-01(config-bgp-nbr-af)#commit
RP/0/RP0/CPU0:pe-01(config)#`, `
enable: conf
config: router bgp 65000
config [router bgp 65000]: neighbor 10.0.0.1
config [router bgp 65000 / neighbor 10.0.0.1]: address-family ipv4 unicast
config [router bgp 65000 / neighbor 10.0.0.1 / address-family ipv4 unicast]: route-policy PASS in
config [router bgp 65000 / neighbor 10.0.0.1 / address-family ipv4 unicast]: commit`},
	{"Arista names the port in the prompt", `
leaf-01(config)#interface Ethernet1
leaf-01(config-if-Et1)#shutdown
leaf-01(config-if-Et1)#interface Ethernet2
leaf-01(config-if-Et2)#shutdown
leaf-01(config-if-Et2)#`, `
config: interface Ethernet1
config [interface Ethernet1]: shutdown
config [interface Ethernet1]: interface Ethernet2
config [interface Ethernet2]: shutdown`},
	{"Junos", `
admin@fw-01> configure
Entering configuration mode

[edit]
admin@fw-01# edit interfaces ge-0/0/3 unit 0

[edit interfaces ge-0/0/3 unit 0]
admin@fw-01# set family inet address 10.0.0.1/24

[edit interfaces ge-0/0/3 unit 0]
admin@fw-01# sett x
                ^
unknown command.

[edit interfaces ge-0/0/3 unit 0]
admin@fw-01# top

[edit]
admin@fw-01# commit and-quit
commit complete
Exiting configuration mode

admin@fw-01> `, `
admin: configure
admin config: edit interfaces ge-0/0/3 unit 0
admin config [interfaces ge-0/0/3 unit 0]: set family inet address 10.0.0.1/24
admin config [interfaces ge-0/0/3 unit 0] REFUSED: sett x
admin config [interfaces ge-0/0/3 unit 0]: top
admin config: commit and-quit`},
	{"PAN-OS", `
admin@PA-440(active)> configure
Entering configuration mode
[edit]
admin@PA-440(active)# set deviceconfig system hostname fw-02

[edit]
admin@PA-440(active)# `, `
admin: configure
admin config: set deviceconfig system hostname fw-02`},
	{"FortiGate", `
edge-01 # config system interface
edge-01 (interface) # edit port1
edge-01 (port1) # set allowaccess ping https
edge-01 (port1) # next
edge-01 (interface) # edit port2
edge-01 (port2) # set status down
edge-01 (port2) # end
edge-01 # get system status
Version: FortiGate-60F v7.4.3
edge-01 # `, `
: config system interface
config [config system interface]: edit port1
config [config system interface / edit port1]: set allowaccess ping https
config [config system interface / edit port1]: next
config [config system interface]: edit port2
config [config system interface / edit port2]: set status down
config [config system interface / edit port2]: end
: get system status`},
	{"Huawei", `
<core-01>system-view
Enter system view, return user view with return command.
[core-01]interface GigabitEthernet0/0/1
[core-01-GigabitEthernet0/0/1]shutdown
[core-01-GigabitEthernet0/0/1]quit
[~core-01]commit
[~core-01]`, `
: system-view
config: interface GigabitEthernet0/0/1
config [GigabitEthernet0/0/1]: shutdown
config [GigabitEthernet0/0/1]: quit
config: commit`},
	{"Nokia", `
A:pe-02# configure router bgp
A:pe-02>config>router>bgp# shutdown
A:pe-02>config>router>bgp# `, `
: configure router bgp
config [router / bgp]: shutdown`},
	{"Nokia, model driven", `
(ex)[/]
A:admin@pe-02# configure router "Base"
(ex)[/configure router "Base"]
A:admin@pe-02# bgp admin-state disable
*(ex)[/configure router "Base"]
A:admin@pe-02# `, `
admin: configure router "Base"
admin config [router "Base"]: bgp admin-state disable`},
	{"MikroTik", `
[admin@gw-01] > /ip/address
[admin@gw-01] /ip/address> add address=10.0.0.1/24 interface=ether2
[admin@gw-01] /ip/address> `, `
admin: /ip/address
admin [/ip/address]: add address=10.0.0.1/24 interface=ether2`},
	{"F5", `
admin@(lb-01)(cfg-sync In Sync)(Active)(/Common)(tmos)# ltm virtual
admin@(lb-01)(cfg-sync In Sync)(Active)(/Common)(tmos.ltm.virtual)# modify web disabled
admin@(lb-01)(cfg-sync In Sync)(Active)(/Common)(tmos.ltm.virtual)# `, `
admin: ltm virtual
admin [ltm virtual]: modify web disabled`},
	{"Aruba controller", `
(wlc-01) [mynode] #configure terminal
Enter Configuration commands, one per line. End with CNTL/Z
(wlc-01) [mynode] (config) #interface vlan 10
(wlc-01) [mynode] (config-submode)#shutdown
(wlc-01) [mynode] (config-submode)#`, `
enable: configure terminal
config: interface vlan 10
config [interface vlan 10]: shutdown`},
	{"Linux", `
ops@web-01:~$ sudo -i
root@web-01:~# cd /etc/nginx
root@web-01:/etc/nginx# cp nginx.conf nginx.conf.bak
root@web-01:/etc/nginx# for i in 1 2; do
> echo $i
> done
1
2
root@web-01:/etc/nginx# exit
logout
ops@web-01:~$ diff a b
2a3
> x
ops@web-01:~$ sudo su - postgres
[postgres@web-01 data]$ psql
psql: command not found
[postgres@web-01 data]$ `, `
ops in ~: sudo -i
root root in ~: cd /etc/nginx
root root in /etc/nginx: cp nginx.conf nginx.conf.bak
root root in /etc/nginx: for i in 1 2; do⏎echo $i⏎done
root root in /etc/nginx: exit
ops in ~: diff a b
ops in ~: sudo su - postgres
postgres in data REFUSED: psql`},
	{"a word completed by the shell, and a line that was given up", `
ops@web-01:~$ cat /etc/ho` + "\t" + `
host.conf    hostname     hosts
ops@web-01:~$ cat /etc/hosts
127.0.0.1 localhost
ops@web-01:~$ rm -rf ^C
ops@web-01:~$ `, `
ops in ~: cat /etc/hosts`},
	{"help is no command", `
sw-01#show ?
  aaa   Show AAA values
sw-01#show version
Cisco IOS Software
sw-01#`, `
enable: show version`},
	{"a configuration that was pasted", `
sw-01(config)#interface Gi1/0/1
sw-01(config-if)#interface Gi1/0/10
sw-01(config-if)# description a
sw-01(config-if)#`, `
config: interface Gi1/0/1
config [interface Gi1/0/1]: interface Gi1/0/10
config [interface Gi1/0/10]: description a`},
	{"a word completed by a switch", `
sw-01#conf` + "\t" + `
sw-01#configure t` + "\t" + `
sw-01#configure terminal
sw-01(config)#`, `
enable: configure terminal`},
	{"PowerShell and cmd", `
PS C:\Users\ops> Get-Service Spooler
Running  Spooler
PS C:\Users\ops> cd C:\inetpub
PS C:\inetpub> `, `
in C:\Users\ops: Get-Service Spooler
in C:\Users\ops: cd C:\inetpub`},
	{"what looks like a prompt in the output", `
ops@web-01:~$ cat notes
sw-01#reload
# a comment
root@db-01:/# rm -rf /srv
$ make
ops@web-01:~$ `, `
ops in ~: cat notes`},
	{"on to another device", `
ops@jump:~$ ssh admin@sw-07
sw-07#show clock
*10:11:12.000 UTC Fri Dec 25 2026
sw-07#`, `
ops in ~: ssh admin@sw-07
enable: show clock`},
}

func TestWindow(t *testing.T) {
	for _, x := range transcripts {
		got := []string{}
		for _, e := range parse(x.text, 0) {
			got = append(got, show(e))
		}
		if g, w := strings.Join(got, "\n"), strings.TrimSpace(x.want); strings.TrimSpace(g) != w {
			t.Errorf("%s:\n%s\nwant\n%s", x.name, g, w)
		}
	}
}

// Prompts of a form that nobody can know are learned from where one types.
func TestOwnPrompt(t *testing.T) {
	lines := []Line{{"➜  ~ ls", 1}, {"a  b", 2}, {"➜  ~ cd /tmp", 3}, {"Password: ", 4}, {"➜  ~ pwd", 5}, {"/tmp", 6}, {"mysql> select 1;", 7}}
	spots := []Spot{{Line: 0, Col: 5}, {Line: 0, Enters: 1}, {Line: 2, Col: 5}, {Line: 2, Enters: 1}, {Line: 3, Col: 10}, {Line: 3, Enters: 1}, {Line: 4, Enters: 1}, {Line: 6, Col: 7}, {Line: 6, Enters: 1}}
	got := []string{}
	for _, e := range parseWindow(lines, spots, "mysql> ", 0) {
		got = append(got, e.Command)
	}
	if s := strings.Join(got, "|"); s != "ls|cd /tmp|pwd|select 1;" {
		t.Error(s)
	}
}

// What is pasted goes out at once, before the first of it comes back.
func TestPasted(t *testing.T) {
	lines := []Line{{"sw-01(config)#interface Gi1/0/1", 1}, {"sw-01(config-if)#interface Gi1/0/10", 1}, {"sw-01(config-if)#interface Gi1/0/100", 1}, {"sw-01(config-if)#shut", 2}, {"sw-01(config-if)#shutdown", 3}}
	e := parseWindow(lines, []Spot{{Line: 0, Col: 14}, {Line: 0, Enters: 3}, {Line: 4, Enters: 1}}, "sw-01(config-if)#", 0)
	if len(e) != 4 || show(e[3]) != "config [interface Gi1/0/100]: shutdown" {
		t.Errorf("%+v", e)
	}
}

func TestCutAndAfter(t *testing.T) {
	long := "sw-01(config-if)#" + strings.Repeat("x", 23)
	e := parse("sw-01#show clock\n"+long+"\nsw-01(config)#$ription to the other building\nsw-01#show clock\nnow\nsw-01#show clock\nsw-01#", 40)
	if len(e) != 5 || !e[1].Cut || !e[2].Cut || e[0].Cut {
		t.Fatalf("%+v", e)
	}
	if e[0].After != 2 || e[3].After != 1 || e[4].After != 0 || e[1].After != 0 {
		t.Errorf("%d %d %d", e[0].After, e[3].After, e[4].After)
	}
}

func TestIsPrompt(t *testing.T) {
	for _, s := range []string{"sw-01#", "sw-01(config-if)# ", "admin@fw-01> ", "ops@web-01:~$ ", "[root@db ~]# ", "edge-01 # ", "<core-01>", "[~core-01-GE1/0/1]", "PS C:\\Users\\ops> ", "RP/0/RP0/CPU0:pe-01#", "[admin@gw] > ", "* x450.12 # ", "A:pe-02>config>router# ", "[Expert@gw-01:0]# "} {
		if !IsPrompt(s) {
			t.Errorf("%q is a prompt", s)
		}
	}
	for _, s := range []string{"", "Password: ", "Proceed with reload? [confirm]", "Do you want to continue? [Y/n] ", "sw-01#show run", " --More-- ", "login: ", "Overwrite (y/n)?", "Destination filename [startup-config]?", "some text", "100%", "ops@web-01:~$ rm"} {
		if IsPrompt(s) {
			t.Errorf("%q is no prompt", s)
		}
	}
	for _, s := range []string{"Proceed with reload? [confirm]", "Do you want to continue? [Y/n] ", "Destination filename [startup-config]?", "Password: "} {
		if !Asks(s) {
			t.Errorf("%q asks", s)
		}
	}
}

func TestHostOf(t *testing.T) {
	for line, want := range map[string]string{
		"sw-01#": "sw-01", "sw-01(config-if)# ": "sw-01", "admin@fw-01> ": "fw-01", "ops@web-01:~$ ": "web-01", "<core-01>": "core-01",
		"alpine:~# ": "alpine", "alpine:/etc/apk$ ": "alpine", "[sudo] password for ops: ": "",
		"RP/0/RP0/CPU0:pe-01#": "pe-01", "[admin@gw] > ": "gw", "[~core-01-GE1/0/1]": "", "sw-01#show run": "", "Password: ": "", "PS C:\\> ": "", "": "",
	} {
		if got := HostOf(line); got != want {
			t.Errorf("%q is of %q, not of %q", line, got, want)
		}
	}
}

func TestGivenOnAlpine(t *testing.T) {
	for line, want := range map[string]Waiting{
		"alp:~# docker ps":                   {"shell", "root", "alp", "~", "#"},
		"alp:/home/ops# docker ps":           {"shell", "root", "alp", "/home/ops", "#"},
		"alp:~/a$ docker ps":                 {"shell", "", "alp", "~/a", "$"},
		"alp:/#docker ps":                    {}, // no blank, as in an address
		"see http://a.test/# there":          {},
		"[sudo] password for ops: docker ps": {},
	} {
		w, command, ok := Given(line)
		if w != want || ok != (want.Host != "") || ok && command != "docker ps" {
			t.Errorf("%q is %+v %q %v", line, w, command, ok)
		}
	}
}

func BenchmarkWindow(b *testing.B) {
	var lines []Line
	for range 1000 {
		lines = append(lines, Line{Text: "sw-01(config)#interface Gi1/0/3"})
		for range 19 {
			lines = append(lines, Line{Text: "GigabitEthernet1/0/14 is up, line protocol is up (connected) # 45% <x>"})
		}
	}
	for b.Loop() {
		if n := len(Window(lines, []Spot{{Line: 0, Col: 14}, {Line: 0, Enters: 1000}}, "sw-01(config)#", 0)); n != 1000 {
			b.Fatal(n)
		}
	}
}
