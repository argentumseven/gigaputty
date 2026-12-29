package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/store"
)

func TestHistoryCatalog(t *testing.T) {
	n, bars := 0, 0
	for _, bar := range store.BuiltinBars() {
		hits := 0
		for _, b := range bar.Buttons {
			if b.Action != "send" || strings.Contains(b.Value, "{{") {
				continue
			}
			for _, part := range strings.Split(b.Value, "\\r") {
				cmd := strings.TrimSpace(part)
				if cmd == "" || strings.ContainsAny(cmd, "\\\r\n") {
					continue
				}
				if got, hidden := displayCommand(cmd); hidden || got != cmd {
					t.Errorf("bar %s, button %s unexpectedly hidden", bar.ID, b.Label)
				}
				for _, suffix := range []string{" accountSecret99", ";show accountSecret99", " | match accountSecret99", "\naccountSecret99"} {
					if got, hidden := displayCommand(cmd + suffix); !hidden || strings.Contains(got, "accountSecret99") {
						t.Fatalf("extra text visible for %s, %s", bar.ID, b.Label)
					}
				}
				hits++
			}
		}
		if hits > 0 {
			bars++
			n += hits
		} else if bar.ID != "general" {
			t.Errorf("no fixed commands exercised for %s", bar.ID)
		}
	}
	t.Logf("checked %d fixed commands across %d built-in bars", n, bars)
}

func TestHistoryPolicy(t *testing.T) {
	for _, cmd := range []string{
		"show route", "show route 2001:db8::/32", "run show route protocol bgp | no-more", "show route table inet.0",
		"show configuration | display set", "show interfaces xe-0/0/1.10 extensive", "show interfaces et-0/0/0:2",
		"show route destination 192.0.2.12", "show conn", "show conn address 192.0.2.44", "do sh ip int br",
		"SHOW IP ROUTE", "show ip bgp neighbors 192.0.2.1", "show interfaces Gi1/0/4", "show interface 1/1/1",
		"show wireless client mac-address 0050.56a1.7c2e detail", "display mac-address 0050-56a1-7c2e",
		"show fdb 00:50:56:a1:7c:2e", "display interface GigabitEthernet0/0/1", "show vlan id 4094",
		"get router info routing-table details 198.51.100.12", "show security flow session source-prefix 10.0.1.0/24",
		"get hardware nic port1", "ping 2001:db8::1", "tracert 192.0.2.1", "ip addr show dev eth0", "/ip address print",
		"Get-NetAdapter", "Get-History", "Get-Date", "ipconfig /all", "ls -la", "cd /", "pwd", "uname -a",
		"/status", "/show info", "/regen", "ollama ps",
	} {
		if got := protected(Typed{Command: cmd}); got.Command != cmd || got.Hidden {
			t.Errorf("unexpected display for %q: %q", cmd, got.Command)
		}
	}
	for _, cmd := range []string{
		"alice89", "StrongP@ss99", "enable password StrongP@ss99", "username alice89 privilege 15 secret 9 StrongP@ss99",
		"snmp-server community alice89 ro", "set system login user alice89 authentication encrypted-password StrongP@ss99",
		"set system root-authentication plain-text-password", "set password alice89", "set pre-shared-key alice89",
		"local-user alice89 password cipher StrongP@ss99", "/user add name=alice89 password=StrongP@ss99",
		"set cli user alice89", "show user alice89", "ssh alice89@host", "net user alice89 StrongP@ss99",
		"sudo -u alice89 id", "mysql -palice89", "curl -u alice89:StrongP@ss99 https://host", "Get-ADUser alice89",
		"docker login -u alice89 -p StrongP@ss99", "git clone https://alice89:StrongP@ss99@host/repo",
		"echo $TOKEN", "show route; echo alice89", "show route | match alice89", "show clock\nalice89",
		"show\u202eroute", "shоw route", "show \x00route", "show route\talice89", "show route\rshow version",
		"show route " + strings.Repeat("a", 1024), "show system users alice89", "show account alice89",
		"kubectl get secret alice89", "set token alice89", "Get-Credential alice89", "cd C:\\Users\\alice89", "login", "passphrase:",
		"/load alice89", "/new alice89", "здравствуй alice89", "COMMAND HIDDEN",
	} {
		got := protected(Typed{Command: cmd})
		if !got.Hidden || got.Command != HiddenCommand {
			t.Errorf("sensitive command %q was not hidden: %q", cmd, got.Command)
		}
	}
	for _, cmd := range []string{
		"show route table alice89.inet.0", "show vlan id 12alice89", "show interface Gi0/1alice89", "display interface alice89",
		"ping 192.0.2.1alice89", "ping fe80::1%alice89", "show ip route 10.1.2.0/33", "echo alice89",
		"ls /home/alice89", "cd /srv/alice89", "Get-Service alice89", "show route protocol alice89",
	} {
		verb, _, _ := strings.Cut(cmd, " ")
		got := protected(Typed{Command: cmd})
		if !got.Hidden || got.Command != strings.ToLower(verb)+" …" || !reflect.DeepEqual(got, protected(got)) {
			t.Errorf("unsafe partial label for %q: %q", cmd, got.Command)
		}
	}
}

func TestHistoryMetadata(t *testing.T) {
	raw := Typed{User: "alice89", Host: "alice89", Level: "as alice89", Dir: "/home/alice89",
		Known: true, Path: []string{"interface Gi1/0/1", "edit alice89"}, Refused: "failed for alice89",
		When: "alice89", Command: "show version"}
	got := protected(raw)
	if got.Command != "show version" || got.Refused == "" || got.Known || len(got.Path) != 0 || got.Level != "" {
		t.Fatal(got)
	}
	noIdentity(t, got)
	raw.Cut = true
	if e := protected(raw); !e.Hidden || e.Command != HiddenCommand || e.Refused != "" {
		t.Fatal("partial command exposed", e)
	}
	for _, reply := range []string{
		"1 show version\n2 username alice89 secret StrongP@ss99\n",
		"16:51:48 -- show version\n16:52:01 -- set system login user alice89\n",
		"Dec 25 10:11:12 edge mgd[1]: UI_CMDLINE_READ_LINE: User 'alice89', command 'show version '\n",
		"Sun Apr 27 04:56:25 2014:type=update:id=device:user=alice89: cmd=configure terminal ; username alice89 secret StrongP@ss99 (FAILURE)\n",
		"2026-12-25T10:11:12+00:00 host sudo[1]: alice89 : TTY=pts/0 ; PWD=/home/alice89 ; USER=alice89 ; COMMAND=/usr/bin/id\n",
		"Get-Date\nSet-LocalUser alice89 -Password StrongP@ss99\n",
	} {
		list := Device(reply, "show history")
		if len(list) == 0 {
			t.Fatal("lost every device entry", reply)
		}
		noIdentity(t, list)
	}
}

func noIdentity(t *testing.T, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"alice89", "StrongP@ss99", "\"line\":", "\"user\":", "\"host\":", "\"dir\":", "\"stamp\":"} {
		if strings.Contains(string(raw), word) {
			t.Fatalf("identity or echo in history: %s", raw)
		}
	}
}

func TestHiddenHistoryAcrossStorage(t *testing.T) {
	lines, spots, now := transcript("\nalice89@edge> show version\nok\nalice89@edge> username alice89 secret StrongP@ss99\nalice89@edge> echo alice89\nalice89@edge> ")
	check := func(list []Typed) {
		t.Helper()
		noIdentity(t, list)
		if len(list) != 3 || list[0].Command != "show version" || list[1].Command != HiddenCommand || !list[1].Hidden || list[2].Command != "echo …" || !list[2].Hidden {
			t.Fatal(list)
		}
	}
	current := Window(lines, spots, now, 0)
	check(current)
	if !current[1].MatchesLine(lines[2].Text) || current[1].MatchesLine(lines[0].Text) {
		t.Fatal("incorrect hidden location")
	}
	var k Keeper
	defer k.Close()
	k.Take(0, lines, spots, now, 0, 0, true)
	check(k.All(0, lines, spots, now, 0))
	unsaved, _ := k.Unsaved()
	check(unsaved)
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s := Saved{filepath.Join(dir, "commands")}
	if err := s.Add(key.Public(), nil, "abc", Visit{"test", current}); err != nil {
		t.Fatal(err)
	}
	// Inspect the actual new sealed data after decryption, before read filters.
	path := filepath.Join(s.Dir, "abc.sealed")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	parts, err := key.open(strings.TrimSpace(string(data)), "abc")
	if err != nil || len(parts) != 1 {
		t.Fatal(err)
	}
	check(parts[0].List)
	if parts[0].List[1].RowsBack != 0 || parts[0].List[1].Origin != 0 {
		t.Fatal("a saved command retained a link to another session")
	}
	// Simulate an older installation by directly sealing unfiltered entries.
	old, err := seal(key.Public(), "abc", []Visit{{"test", parseWindow(lines, spots, now, 0)}})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(old+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	visits, bad, err := s.Read(key, "abc")
	if err != nil || bad != 0 || len(visits) != 1 {
		t.Fatal(err)
	}
	check(visits[0].List)
	src, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	value, err := Transfer(src, dst, key.String())
	if err != nil {
		t.Fatal(err)
	}
	next, err := ParseKey(value)
	if err != nil {
		t.Fatal(err)
	}
	data, err = dst.ReadFile(filepath.Join("commands", "abc.sealed"))
	if err != nil {
		t.Fatal(err)
	}
	parts, err = next.open(strings.TrimSpace(string(data)), "abc")
	if err != nil || len(parts) != 1 {
		t.Fatal(err)
	}
	check(parts[0].List)
}
