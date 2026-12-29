package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
)

type historyWire struct {
	transport.Conn
	sent strings.Builder
}

func (w *historyWire) Write(p []byte) (int, error) { return w.sent.Write(p) }

// Junos replaces the pager in place with the first route of the next page.
// Inspect the list before the prompt returns as well as after a long answer.
func TestPagedCommandHistory(t *testing.T) {

	const more = "\x1b[7m---(more 12%)---\x1b[0m"
	for _, x := range []struct{ platform, prompt, command, pager string }{
		{"Junos", "root> ", "show route", more},
		{"Junos EX", "operator@edge> ", "show route", "---(more)---"},
		{"Junos MX", "{master:0}\r\noperator@edge-re0> ", "show route 2001:db8::/32", more},
		{"Junos SRX", "{primary:node0}\r\noperator@edge> ", "show security zones", more},
		{"Junos config", "[edit]\r\noperator@edge# ", "run show route", more},
		{"Junos custom", "lab [east] > ", "show route", more},
		{"Junos colored", "\x1b[35moperator@edge\x1b[0m> ", "show interfaces xe-0/1/0 extensive", more},
		{"IOS XE", "switch#", "show ip route", "\x1b[7m--More--\x1b[0m"},
		{"IOS router", "router(config-if)#", "do show ip int brief", " --More-- "},
		{"IOS XR", "RP/0/RP0/CPU0:edge#", "show route 192.0.2.1", "--More--"},
		{"NX-OS", "leaf-1#", "show interface Ethernet1/1", "--More-- (q = quit, space = next page)"},
		{"ASA", "firewall/pri/act#", "show conn", "<--- More --->"},
		{"FTD", "> ", "show version", "--More--"},
		{"WLC", "(Cisco Controller) >", "show version", "Press Enter to continue..."},
		{"EOS", "leaf(config-if-Et1)#", "show interfaces Et1", "--More--"},
		{"FortiOS", "FGT (root) # ", "get system status", "--More--"},
		{"PAN-OS", "operator@fw(active)> ", "show system info", "lines 1-25/40 (62%)"},
		{"Gaia", "gateway> ", "show version all", "More: <space>, Quit: q"},
		{"Gaia Expert", "[Expert@gateway:0]# ", "ip route", "(END)"},
		{"F5", "operator@(lb-01)(cfg-sync In Sync)(Active)(/Common)(tmos)# ", "show cm failover-status", "lines 1-22"},
		{"Huawei VRP", "<core-01>", "display ip routing-table", "  ---- More ----"},
		{"Huawei view", "[~core-01-GigabitEthernet0/0/1]", "display interface brief", "---- More ( Press 'Q' to break ) ----"},
		{"Comware", "[core-vlan10]", "display version", "---- More ----"},
		{"AOS-CX", "sw-01# ", "show interface brief", "-- MORE --, next page: Space, next line: Enter, quit: Control-C"},
		{"AOS-S", "switch# ", "show interfaces brief", "More [Enter: next line, Space: next page, q: quit]"},
		{"Aruba controller", "(wlc-01) *[mynode] #", "show version", "Press any key to continue (Q to quit)"},
		{"Dell OS10", "OS10(conf)# ", "show vlan", "--More--"},
		{"SONiC", "operator@sonic:~$ ", "show version", "lines 1-24/150 (16%)"},
		{"Extreme EXOS", "* X460.17 # ", "show vlan", "Press <SPACE> to continue or <Q> to quit"},
		{"Extreme VOSS", "edge:1# ", "show interfaces", "More..."},
		{"Ruckus ICX", "SSH@ICX-switch#", "show interfaces brief", "--More--"},
		{"Nokia SR OS", "A:pe-01>config>router#", "show port", "Press any key to continue (Q to quit)"},
		{"Nokia MD", "(ex)[/]\r\nA:operator@pe-01# ", "show port", "Press <space> to continue"},
		{"RouterOS", "[operator@gw-01] /ip/address> ", "/interface print without-paging", "-- [Q quit|D dump|down]"},
		{"FRR", "router# ", "show ip route", "--More--"},
		{"VyOS", "operator@vyos:~$ ", "show interfaces", "lines 1-22/85"},
		{"Linux bash", "operator@host:/srv$ ", "ls -la", "lines 1-22/85"},
		{"RHEL", "[operator@host ~]$ ", "df -h", "(END)"},
		{"macOS zsh", "operator@mac ~ % ", "pwd", "(END)"},
		{"fish", "operator@host ~/src ❯ ", "ip route", "(END)"},
		{"BSD", "host% ", "ifconfig", "(END)"},
		{"PowerShell", "PS C:\\Users\\operator> ", "Get-Service", "-- More --"},
		{"PowerShell remoting", "[DC01]: PS C:\\Users\\operator> ", "Get-NetAdapter", "-- More --"},
		{"cmd", "C:\\Users\\operator>", "ipconfig /all", "-- More (25%) --"},
		{"Hermes", "hermes> ", "/status", "(END)"},
		{"Ollama", ">>> ", "/show info", "(END)"},
		{"llama.cpp", "> ", "/regen", "(END)"},
		{"AI shell", "$ ", "ollama list", "(END)"},
	} {
		t.Run(x.platform, func(t *testing.T) {
			prompt, more := x.prompt, x.pager
			wire := &historyWire{}
			tab := &Tab{ID: "device", state: "open", life: t.Context(), conn: wire, cols: 100}
			a := &App{tabs: map[string]*Tab{tab.ID: tab}}
			tab.app = a
			defer tab.kept.Close()
			output := func(s string) {
				tab.stream.Write([]byte(s))
				tab.harvest(false)
			}
			send := func(s string) {
				t.Helper()
				if err := a.Input(tab.ID, s); err != nil {
					t.Fatal(err)
				}
			}
			command := func(s string) {
				for _, r := range s {
					send(string(r))
					output(string(r))
				}
				send("\r")
				output("\r\n")
			}
			check := func(want ...string) {
				t.Helper()
				got, err := a.Commands(tab.ID)
				if err != nil {
					t.Fatal(err)
				}
				if raw, _ := json.Marshal(got); strings.Contains(string(raw), "operator") || strings.Contains(string(raw), "BGP/170") {
					t.Fatal("prompt or output exposed in command history")
				}
				var cmds []string
				for _, e := range got.List {
					cmds = append(cmds, e.Command)
				}
				if strings.Join(cmds, "|") != strings.Join(want, "|") {
					t.Errorf("commands %q, want %q", cmds, want)
				}
			}
			// A redraw can leave blanks beyond the input cursor.
			output(strings.Repeat(" ", 60) + "\r" + prompt)
			command(x.command)
			const route = "192.0.2.10/32   *[BGP/170] 00:22:25, localpref 100, from 192.0.2.1\r\n"
			output("inet.0: 15000 destinations\r\n" + more)
			check(x.command)
			for _, key := range []string{" ", " ", "\r", " "} {
				send(key)
				output("\r                    \r" + route + more)
				check(x.command)
			}
			send("q")
			output("\r\x1b[K" + strings.Repeat(route, 4100))
			if x.platform == "Junos" {
				for range 5 {
					output(strings.Repeat(route, 4000))
				}
				list, _ := a.Commands(tab.ID)
				if len(list.List) != 1 || list.List[0].RowsBack != 0 {
					t.Error("expected a retained command with an expired link")
				}
			}
			output(prompt)
			check(x.command)
			command(x.command)
			output("inet.0: 15000 destinations\r\n" + prompt)
			check(x.command, x.command)
			tab.harvest(true)
			check(x.command, x.command)
			if got := wire.sent.String(); got != x.command+"\r  \r q"+x.command+"\r" {
				t.Errorf("keystrokes sent to device: %q", got)
			}
		})
	}
}

// nowhere fails when a secret of a history got to any place that stays.
func nowhere(t *testing.T, a *App, w *window, id, log, secret string) {
	t.Helper()
	tab, _ := a.tab(id)
	if strings.Contains(tab.stream.Tail(20000), secret) {
		t.Error("it is in the lines that scripts and rules see")
	}
	filepath.WalkDir(filepath.Dir(a.hosts.Path), func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), secret) {
				t.Errorf("it is in %s", p)
			}
		}
		return nil
	})
	if b, err := os.ReadFile(log); err != nil || strings.Contains(string(b), secret) {
		t.Errorf("it is in the log: %v", err)
	}
	if tab.reader != nil || tab.late != "" {
		t.Error("it is kept in memory")
	}
}

func TestAskHistory(t *testing.T) {
	a, w := open(t)
	var extra atomic.Value
	extra.Store("x")
	w.reply["secret"] = map[string]any{"value": "pw"}
	id := connect(t, a, w, model.Session{Name: "sw-01", Protocol: "ssh", Host: "127.0.0.1", Port: router(t, &extra), Username: "admin"})
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "sw-01#") })
	tab, _ := a.tab(id)
	log := filepath.Join(t.TempDir(), "session.log")
	if _, err := a.StartLog(id, LogStart{Path: log, Format: "raw", Exists: "replace"}); err != nil {
		t.Fatal(err)
	}
	a.Input(id, "low\r")
	w.wait("the other prompt", func() bool { return strings.HasSuffix(w.text(id), "sw-01>") })
	before := w.text(id)

	p, err := a.PlanHistory(id)
	if err != nil || p.Why != "" || p.Unsure {
		t.Fatalf("%+v %v", p, err)
	}
	done := make(chan *DeviceHistory)
	go func() {
		h, err := a.AskHistory(id, "show history", false)
		if err != nil {
			t.Error(err)
		}
		done <- h
	}()
	time.Sleep(700 * time.Millisecond) // it is on its way
	a.Input(id, "typed meanwhile")
	h := <-done
	if h == nil {
		t.Fatal("nothing")
	}
	var got []string
	for _, e := range h.Entries {
		got = append(got, e.Command)
	}
	if g := strings.Join(got, "|"); g != "enable|COMMAND HIDDEN|show version|configure terminal" || !h.Entries[1].Hidden {
		t.Errorf("device history %q", g)
	}
	w.wait("what was typed meanwhile", func() bool { return strings.HasSuffix(w.text(id), "typed meanwhile") })
	if s := w.text(id); s != before+"typed meanwhile" {
		t.Errorf("the window shows more: %q", strings.TrimPrefix(s, before))
	}
	nowhere(t, a, w, id, log, "Hunter2")

	// Something is on the line now, so nothing is asked.
	if _, err := a.AskHistory(id, "show history", false); err == nil || !strings.Contains(err.Error(), "without Enter") {
		t.Error(err)
	}
	a.Input(id, "\x15")
	w.wait("the line is free", func() bool { tab.mu.Lock(); defer tab.mu.Unlock(); return tab.begun == "" })

	// A question that Enter would answer is left alone.
	a.Input(id, "reload\r")
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "[confirm]") })
	for _, sure := range []bool{false, true} {
		if _, err := a.AskHistory(id, "show history", sure); err == nil || !strings.Contains(err.Error(), "asks something") {
			t.Error(err)
		}
	}
	if p, _ := a.PlanHistory(id); !strings.Contains(p.Why, "asks something") {
		t.Errorf("%+v", p)
	}
	if _, err := a.SaveConfig(id, ConfigPlan{Commands: "show running-config", Path: filepath.Join(t.TempDir(), "x")}); err == nil || !strings.Contains(err.Error(), "asks something") {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	if extra.Load() != "x" {
		t.Fatalf("the device was %s", extra.Load())
	}
	a.Input(id, "n")
	w.wait("the prompt again", func() bool { return strings.HasSuffix(w.text(id), "sw-01>") })

	// Refused: the reason is told, the window stays clean.
	before = w.text(id)
	if _, err := a.AskHistory(id, "history 0", false); err == nil || !strings.Contains(err.Error(), "Invalid input") {
		t.Error(err)
	}
	if w.text(id) != before {
		t.Error("the refused command is shown")
	}

	// One without an end is stopped. The log has nothing of it, also not of what still came.
	go func() {
		time.Sleep(1500 * time.Millisecond)
		a.mu.Lock()
		var ids []string
		for id := range a.jobs {
			ids = append(ids, id)
		}
		a.mu.Unlock()
		for _, id := range ids {
			a.StopJob(id)
		}
	}()
	if _, err := a.AskHistory(id, "endless", false); err == nil {
		t.Error("it has no end")
	}
	if strings.Contains(w.text(id), "Hunter3") || w.text(id) != before {
		t.Fatal("the interrupted reply leaked to the terminal")
	}
	w.wait("the log goes on", func() bool { tab.mu.Lock(); defer tab.mu.Unlock(); return tab.veil == seen })
	nowhere(t, a, w, id, log, "Hunter3")
	a.Input(id, "low\r")
	w.wait("a line in the log", func() bool {
		b, _ := os.ReadFile(log)
		return strings.HasSuffix(strings.TrimSpace(string(b)), "low\r\nsw-01>")
	})
}

// A real shell: what was typed in the window, and what the shell has kept.
func TestShellHistory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs bash")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PS1", "ops@web-01:$PWD\\$ ")
	t.Setenv("HISTCONTROL", "ignoreboth")
	os.WriteFile(filepath.Join(home, ".bash_history"), []byte("#1766657472\nmysql -p'Hunter4'\n#1766657500\nls /srv\n"), 0o600)
	os.WriteFile(filepath.Join(home, ".bashrc"), []byte("PS1='ops@web-01:\\w\\$ '\n"), 0o600)
	a, w := open(t)
	id := connect(t, a, w, model.Session{Name: "bash", Protocol: "local", Local: model.LocalOptions{Command: "bash"}})
	w.wait("the prompt", func() bool { return strings.Contains(w.text(id), "ops@web-01:") })
	log := filepath.Join(t.TempDir(), "session.log")
	if _, err := a.StartLog(id, LogStart{Path: log, Format: "raw", Exists: "replace"}); err != nil {
		t.Fatal(err)
	}
	long := "echo " + strings.Repeat("abcdefghi ", 14) + "end"
	for i, c := range []string{"cd /", long, "echo two"} {
		a.Input(id, c+"\r")
		w.wait(c, func() bool { l, _ := a.Commands(id); return len(l.List) == i+1 })
	}
	list, err := a.Commands(id)
	l := list.List
	if err != nil || len(l) != 3 || l[0].User != "" || l[2].Dir != "" || l[0].Command != "cd /" || l[2].Command != "echo …" || !l[2].Hidden || time.Since(time.UnixMilli(l[2].At)) > time.Minute {
		t.Fatalf("%+v %v", l, err)
	}
	h, err := a.AskHistory(id, history.Shell, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range h.Entries {
		got = append(got, e.Command)
	}
	if g := strings.Join(got, "|"); g != "COMMAND HIDDEN|ls …|cd /|echo …|echo …" || !strings.HasPrefix(h.Entries[0].When, "20") {
		t.Errorf("%s %+v", g, h.Entries[0])
	}
	if strings.Contains(w.text(id), "Hunter4") || strings.Contains(w.text(id), "ZSH_VERSION") {
		t.Error("the window shows it")
	}
	nowhere(t, a, w, id, log, "Hunter4")
	if l, _ := a.Commands(id); len(l.List) != 3 {
		t.Errorf("the question is among the commands: %+v", l)
	}
	a.Input(id, "vi -u NONE\r")
	w.wait("the whole screen", func() bool {
		p, _ := a.PlanHistory(id)
		return p.Why != "" || strings.Contains(w.text(id), "not found")
	})
}

func TestHistoryOnlyCommands(t *testing.T) {
	wire := &historyWire{}
	tab := &Tab{ID: "device", state: "open", life: t.Context(), conn: wire, cols: 100}
	a := &App{tabs: map[string]*Tab{tab.ID: tab}}
	tab.app = a
	defer tab.kept.Close()
	output := func(s string) { tab.stream.Write([]byte(s)) }
	send := func(s string) {
		t.Helper()
		if err := a.Input(tab.ID, s); err != nil {
			t.Fatal(err)
		}
	}
	// Echoed login answers never establish a prompt, even if a username
	// or a password would be legal command syntax.
	for _, label := range []string{"Username: ", "login: ", "Password: ", "[sudo] password for alice89: ", "密码：", "Enter PIN: ", "User ID: ", "OTP: ", "Password> ", "Verification code: ", "Name (host:alice89): ", "Login as: "} {
		output(label)
		p, err := a.PlanHistory(tab.ID)
		if err != nil || p.Why == "" || strings.Contains(p.Why, "alice89") {
			t.Fatal(p, err)
		}
		for _, r := range "show version" {
			send(string(r))
			output(string(r))
			if tab.begun != "" || tab.untouched() == nil {
				t.Fatal("a partial authentication reply must block automated passwords without retaining text")
			}
		}
		send("\r")
		output("\r\n")
	}
	if len(tab.spots) != 0 || tab.begun != "" || tab.answering {
		t.Fatal("tracked a reply", tab.spots)
	}

	output("alice89@edge> ")
	send("show rot")
	output("show rot")
	send("\x7f")
	output("\b \b")
	send("ute\r")
	output("ute\r\n")
	// An output line which is identical to a prompt followed by a command
	// can appear while a page is redrawing. It must not acquire an Enter.
	output("BGP table\r\n")
	send(" ")
	send("\r")
	output("BGP/170\r\nalice89@edge> show version\r\n")
	output("\x1b[?1049h")
	send("show users\r")
	output("alice89@edge> show users\r\n\x1b[?1049l")
	output("alice89@edge> ")
	send("show ver\t")
	output("show version")
	send("\r")
	output("\r\nok\r\nalice89@edge> ")
	send("echo alice89\x03")
	output("echo alice89^C\r\nalice89@edge> ")
	send("\x1b[A")
	output("show clock")
	send("\r")
	output("\r\n12:00\r\nalice89@edge> ")
	list, err := a.Commands(tab.ID)
	if err != nil {
		t.Fatal(err)
	}
	var cmds []string
	for _, e := range list.List {
		cmds = append(cmds, e.Command)
	}
	if strings.Join(cmds, "|") != "show route|show version|show clock" {
		t.Fatal("incorrect command boundaries", cmds)
	}
	if raw, _ := json.Marshal(list); strings.Contains(string(raw), "alice89") {
		t.Fatal("leaked prompt")
	}
}

func TestHistoryPolicyStillOff(t *testing.T) {
	for _, mode := range []string{"private", "stig", "machine", "session", "volatile"} {
		t.Run(mode, func(t *testing.T) {
			tab := &Tab{ID: "device", state: "open", life: t.Context(), conn: &historyWire{}, cols: 100}
			a := &App{tabs: map[string]*Tab{tab.ID: tab}}
			tab.app = a
			defer tab.kept.Close()
			switch mode {
			case "private":
				tab.private = true
			case "stig":
				a.security = Security{Mode: StrictSecurity, Off: []string{"commandHistory"}}
			case "machine":
				a.admin.Off = []string{"commandHistory"}
			case "session":
				tab.term.Commands = keepOff
			case "volatile":
				a.security = Security{Mode: CustomSecurity, Volatile: true, Off: []string{"commandHistory"}}
			}
			tab.stream.Write([]byte("sw#"))
			if err := a.Input(tab.ID, "show route\r"); err != nil {
				t.Fatal(err)
			}
			tab.stream.Write([]byte("show route\r\nok\r\nsw#"))
			tab.harvest(true)
			l, err := a.Commands(tab.ID)
			if err != nil || len(l.List) != 0 || len(tab.spots) > 0 || tab.kept.From() != 0 {
				t.Fatal("retained command", l, err)
			}
			if mode == "stig" {
				if _, err := a.PlanHistory(tab.ID); err == nil {
					t.Fatal("permitted device history")
				}
				if _, err := a.AskHistory(tab.ID, "show history", true); err == nil {
					t.Fatal("fetched device history")
				}
			}
		})
	}
}
