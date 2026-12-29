package importer

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
)

func write(t *testing.T, path, data string) {
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPuTTYReg(t *testing.T) {
	r, err := PuTTYReg([]byte("Windows Registry Editor Version 5.00\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\core%20sw]\r\n\"HostName\"=\"admin@10.0.0.1\"\r\n\"PortNumber\"=dword:00000016\r\n" +
		"\"Protocol\"=\"ssh\"\r\n\"PublicKeyFile\"=\"C:\\\\keys\\\\a.ppk\"\r\n\"PortForwardings\"=\"L8080=web:80,4D1080,R[::1]:22=h:23,Lbad\"\r\n\"ProxyMethod\"=dword:00000002\r\n\"ProxyHost\"=\"px\"\r\n\"ProxyPort\"=dword:00000438\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\con]\r\n\"Protocol\"=\"serial\"\r\n\"SerialLine\"=\"COM3\"\r\n\"SerialSpeed\"=dword:00002580\r\n\"SerialParity\"=dword:00000002\r\n\r\n" +
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\SshHostKeys]\r\n\"x\"=\"y\"\r\n"))
	if err != nil || len(r.Sessions) != 2 || len(r.Warnings) != 2 { // the forwarding and the host key
		t.Fatalf("%v %+v", err, r)
	}
	s := r.Sessions[1]
	if s.Name != "core sw" || s.Host != "10.0.0.1" || s.Username != "admin" || s.Port != 0 || s.SSH.IdentityFiles[0] != `C:\keys\a.ppk` ||
		len(s.SSH.Forwards) != 3 || s.Proxy.Kind != "socks5" || s.Proxy.Port != 1080 {
		t.Errorf("%+v", s)
	}
	if f := s.SSH.Forwards[2]; f.Kind != "remote" || f.BindHost != "::1" || f.BindPort != 22 || f.DestPort != 23 {
		t.Errorf("%+v", f)
	}
	if s := r.Sessions[0]; s.Serial.Device != "COM3" || s.Serial.Baud != 9600 || s.Serial.Parity != "even" {
		t.Errorf("%+v", s.Serial)
	}
}

func TestOpenSSH(t *testing.T) {
	dir := t.TempDir()
	write(t, dir+"/config", "User fallback\nInclude conf.d/*\nHost web web2\n  HostName %h.example.com\n  Port 2222\n  IdentityFile \"~/my keys/id\"\n  LocalForward 8080 127.0.0.1:80\n  DynamicForward=1080\nHost *.lab !x.lab\n  User lab\nHost a.lab\n  ProxyJump bastion,b2\nHost *\n  User late\n  ForwardAgent yes\n")
	write(t, dir+"/conf.d/x", "Host inc\n  Hostname 1.2.3.4\n")
	r, err := OpenSSH(dir + "/config")
	if err != nil || len(r.Sessions) != 4 {
		t.Fatalf("%v %+v", err, r)
	}
	home, _ := os.UserHomeDir()
	web := r.Sessions[1]
	if web.Host != "web.example.com" || web.Port != 2222 || web.Username != "fallback" || web.SSH.IdentityFiles[0] != filepath.Join(home, "my keys/id") || len(web.SSH.Forwards) != 2 || !web.SSH.ForwardAgent {
		t.Errorf("%+v", web)
	}
	if r.Sessions[0].Host != "1.2.3.4" || !reflect.DeepEqual(r.Sessions[3].SSH.Jump, []string{"bastion", "b2"}) {
		t.Errorf("%+v", r.Sessions)
	}
}

func TestCSVAndINI(t *testing.T) {
	r, err := CSV([]byte("Name;IP Address;Port;Type;Group;Tags\nsw1;10.0.0.1;22;ssh;DC1\\Core;a b\nsw2;10.0.0.2;2323;telnet;;\nbad;x;;gopher;;\n"))
	if err != nil || len(r.Sessions) != 2 || len(r.Warnings) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	if s := r.Sessions[0]; s.Folder != "DC1/Core" || s.Port != 0 || len(s.Tags) != 2 {
		t.Errorf("%+v", s)
	}
	var out bytes.Buffer
	if err := Export(&out, r.Sessions); err != nil {
		t.Fatal(err)
	}
	again, err := CSV(out.Bytes())
	if err != nil || !reflect.DeepEqual(again.Sessions, r.Sessions) {
		t.Errorf("round trip: %v\n%s", err, out.String())
	}
	r, err = CSV([]byte("host,criticality\na,9\nb, 4/10 \nc,\nd,11\ne,high\n"))
	var levels []int
	for _, x := range r.Sessions {
		levels = append(levels, x.Criticality)
	}
	if err != nil || !reflect.DeepEqual(levels, []int{9, 4, 0, 0, 0}) || len(r.Warnings) != 2 {
		t.Errorf("%v %v %q", err, levels, r.Warnings)
	}
	out.Reset()
	if err := Export(&out, r.Sessions); err != nil {
		t.Fatal(err)
	}
	if again, err := CSV(out.Bytes()); err != nil || !reflect.DeepEqual(again.Sessions, r.Sessions) {
		t.Errorf("levels round trip: %v\n%s", err, out.String())
	}
	if _, err := CSV([]byte("a,b\n1,2")); err == nil || !strings.Contains(err.Error(), "host") {
		t.Error(err)
	}

	dir := t.TempDir()
	write(t, dir+"/Site/r1.ini", "S:\"Protocol Name\"=SSH2\r\nS:\"Hostname\"=r1\r\nD:\"[SSH2] Port\"=000008ae\r\nS:\"Username\"=me\r\n")
	write(t, dir+"/Default.ini", "S:\"Protocol Name\"=SSH2\n")
	r, err = INIFolder(dir) // session files alone
	if err != nil || len(r.Sessions) != 1 || r.Sessions[0].Port != 2222 || r.Sessions[0].Folder != "Site" || r.Sessions[0].Protocol != model.ProtoSSH {
		t.Errorf("%v %+v", err, r)
	}
}

func TestPuTTYHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PuTTY keeps nothing in files there")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	write(t, home+"/.putty/sessions/my%20box", "HostName=box\nProtocol=telnet\nPortNumber=23\n")
	r, err := PuTTY()
	if err != nil || len(r.Sessions) != 1 || r.Sessions[0].Name != "my box" || r.Sessions[0].Protocol != "telnet" {
		t.Errorf("%v %+v", err, r)
	}
}

func TestPuTTYHostKeys(t *testing.T) {
	data, err := os.ReadFile("testdata/hostkeys.txt")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")[1:]
	if len(lines) != 14 {
		t.Fatal(len(lines))
	}
	for i := 0; i < len(lines); i += 2 {
		name, value, _ := strings.Cut(lines[i], " ")
		k, err := puttyHostKey(name, value)
		if err != nil || k.Line != lines[i+1] || k.Host != "h.example" {
			t.Errorf("%s: %v\n%s\n%s", name, err, k.Line, lines[i+1])
		}
	}
	k, err := puttyHostKey(strings.Replace(strings.Fields(lines[0])[0], "22:h.example", "2200:fe80%3A%3A1", 1), strings.Fields(lines[0])[1])
	if err != nil || k.Host != "[fe80::1]:2200" {
		t.Errorf("%v %+v", err, k)
	}
	for _, bad := range [][2]string{{"rsa2@22:*", strings.Fields(lines[0])[1]}, {"rsa2@22:a%2Cb", strings.Fields(lines[0])[1]}, {"rsa2@22:h", "0x10001"}, {"rsa2@22:h", "x,y"}, {"rsa@22:h", "0x23,0x1"}, {"nonsense", ""}, {"ssh-ed25519@22:h", "0x1,0x" + strings.Repeat("f", 65)}, {"ecdsa-sha2-nistp256@22:h", "nistp999,0x1,0x1"}, {"ecdsa-sha2-nistp256@22:h", "nistp256,0x1,0x1"}} {
		if k, err := puttyHostKey(bad[0], bad[1]); err == nil {
			t.Errorf("%v gave %+v", bad, k)
		}
	}
}

func TestPuTTYOptions(t *testing.T) {
	r := puttyResult(puttyData{sessions: map[string]map[string]string{
		"gate": {"HostName": "gate.example", "UserName": "jump", "Protocol": "ssh"},
		"in":   {"HostName": "10.0.0.9", "Protocol": "ssh", "ProxyMethod": "6", "ProxyHost": "gate"},
		"in2": {"HostName": "10.0.0.8", "Protocol": "ssh", "ProxyMethod": "6", "ProxyHost": "other", "ProxyPort": "2222", "ProxyUsername": "me",
			"LogType": "1", "LogFileName": `C:\log\&H-&Y&M&D-&T.log`, "Environment": `LANG=C,A\,B=x\=y`, "Cipher": "aes,des,WARN,3des",
			"LineCodePage": "ISO-8859-15:1999 (Latin-9, \"euro\")", "CurType": "2", "LocalEcho": "0", "ScrollbackLines": "9000", "Font": "Consolas", "FontHeight": "12",
			"Colour0": "1,2,3", "Colour2": "255,255,255", "Colour8": "200,0,0"},
		"plain": {"HostName": "x", "Protocol": "ssh", "Cipher": "aes,chacha20,aesgcm,3des,WARN,des,blowfish,arcfour", "KEX": "ecdh,WARN,dh-group1-sha1", "Colour0": "187,187,187", "Font": "Courier New", "FontHeight": "10", "ScrollbackLines": "2000", "LocalEcho": "2", "CurType": "0", "LineCodePage": "UTF-8", "LogType": "0"},
	}})
	by := map[string]model.Session{}
	for _, s := range r.Sessions {
		by[s.Name] = s
	}
	if len(by) != 4 || len(r.Warnings) != 0 || by["in"].SSH.Jump[0] != by["gate"].ID || by["in2"].SSH.Jump[0] != "me@other:2222" {
		t.Errorf("%+v", r)
	}
	s := by["in2"]
	if s.Logging.Path != `C:\log\%H-%Y%M%D-%h%m%s.log` || s.Logging.Auto != "on" || !reflect.DeepEqual(s.SSH.Env, []string{"LANG=C", "A,B=x=y"}) || s.SSH.Algorithms != "legacy" ||
		!reflect.DeepEqual(s.Terminal, model.TerminalOptions{Encoding: "iso-8859-15", CursorStyle: "bar", LocalEcho: "on", Scrollback: 9000, FontFamily: "Consolas", FontSize: 16}) {
		t.Errorf("%+v", s)
	}
	if p := by["plain"]; p.SSH.Algorithms != "" || !reflect.DeepEqual(p.Terminal, model.TerminalOptions{}) || p.Logging != (model.LogOptions{}) {
		t.Errorf("%+v", p)
	}
	if len(r.Themes) != 1 || r.Themes[0].Colors["tink"] != "#010203" || r.Themes[0].Colors["term"] != "#ffffff" || r.Themes[0].Colors["a1"] != "#c80000" || len(r.Themes[0].Colors) != 20 {
		t.Errorf("%+v", r.Themes)
	}
}

func TestFolder(t *testing.T) {
	dir := t.TempDir()
	c := dir + "/Config"
	session := func(path, host, more string) {
		write(t, c+"/Sessions/"+path+".ini", "\ufeffS:\"Protocol Name\"=SSH2\r\nS:\"Hostname\"="+host+"\r\nS:\"Username\"=me\r\nD:\"[SSH2] Port\"=00000016\r\nS:\"Firewall Name\"=None\r\n"+strings.ReplaceAll(more, "\n", "\r\n"))
	}
	session("Default", "", "")
	session("Default_LocalShell", "", "")
	session("Jump/outer", "wrong.example", "") // the path decides, not the name
	session("Jump/Default", "gate", "S:\"Firewall Name\"=Session:outer\n")
	session("outer", "outer.example", "")
	session("Lab/r1", "10.1.1.1", `S:"Firewall Name"=Session:Jump\Default
S:"Identity Filename V2"=C:\keys\id::rawkey
S:"Keyword Set"=mine
Z:"Port Forward Table V2"=00000003
 web|127.0.0.1,8033|1|192.168.1.222|80||
 own|8022|0||22||
 broken|x|1|h|1||
Z:"Reverse Forward Table V2"=00000001
 back|9000|1|localhost|9001||
Z:"Description"=00000002
 first
 second
D:"Idle NO-OP Check"=00000001
D:"Idle NO-OP Timeout"=0000003c
S:"Log Filename V2"=C:\logs\%S-%Y%M%D.log
D:"Start Log Upon Connect"=00000001
D:"Use Login Script"=00000001
S:"Login Script V3"=02:00
`)
	// What a new installation writes says nothing about the user.
	session("fresh", "f", `S:"Emulation"=VT100
D:"Scrollback"=000001f4
D:"Line Send Delay"=00000005
D:"Character Send Delay"=00000000
D:"Auto Reconnect"=00000002
D:"Enable Agent Forwarding"=00000002
D:"Use Login Script"=00000000
S:"Login Script V2"=
S:"Output Transformer Name"=Default
S:"Color Scheme"=Plain
S:"Keyword Set"=<None>
`)
	session("loop", "l", "S:\"Firewall Name\"=Session:loop\n")
	session("px", "p", `S:"Firewall Name"=office
S:"Emulation"=Xterm
D:"Use Terminal Type"=00000001
S:"Terminal Type"=xterm-old
D:"Scrollback"=0000c350
D:"Newline Mode"=00000001
D:"Line Send Delay"=00000032
D:"Character Send Delay"=00000002
D:"Auto Reconnect"=00000001
D:"Enable Agent Forwarding"=00000001
D:"Local Echo"=00000001
S:"Output Transformer Name"=ISO-8859-2
S:"Color Scheme"=Yellow / Teal
D:"Use Global Public Key"=00000001
S:"Identity Filename V2"=own
D:"Use Script File"=00000001
S:"Script Filename V2"=C:\x.vbs
`)
	session("px2", "p2", "S:\"Firewall Name\"=office\n")
	for i := range 6 {
		session(fmt.Sprint("fax", i), "f", "S:\"Protocol Name\"=TAPI\n")
	}
	write(t, c+"/Sessions/con.ini", `S:"Protocol Name"=Serial
S:"Com Port"=COM3
D:"Baud Rate"=0001c200
D:"Data Bits"=00000007
D:"Parity"=00000002
D:"Stop Bits"=00000002
D:"XON Flow"=00000001
D:"CTS Flow"=00000001
D:"Use Login Script"=00000001
`)
	write(t, c+"/SSH2.ini", "S:\"Identity Filename V2\"=C:\\keys\\all\n")
	write(t, c+"/Global.ini", `B:"ANSI Color RGB"=00000040
 01 02 03 00 a0 00 00 00 00 a0 00 00 a0 a0 00 00 00 00 a0 00 a0 00 a0 00 00 a0 a0 00 c0 c0 c0 00
 80 80 80 00 ff 00 00 00 00 ff 00 00 ff ff 00 00 00 00 ff 00 ff 00 ff 00 00 ff ff 00 ff ff ff 00
`)
	write(t, c+"/Color Schemes.ini", `B:"Yellow / Teal"=00000044
 00 01 01 01 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00
 ff ff 00 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00
 00 80 81 00
B:"Unused"=00000044
 00 01 01 01 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00 ff ff 00 00
 ff ff 00 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00 00 80 81 00
 00 80 81 00
`)
	write(t, c+"/Sessions/Lab/__FolderData__.ini", "S:\"x\"=y\n")
	write(t, c+"/Keywords/Mine.ini", "Z:\"Keyword List V2\"=00000001\n \"up\",0000ff00\n")
	keys, _ := os.ReadFile("testdata/hostkeys.txt")
	f := strings.Fields(strings.Split(string(keys), "\n")[2])
	write(t, c+"/KnownHosts/r1[10.1.1.1]2222.pub", "---- BEGIN SSH2 PUBLIC KEY ----\r\nSubject: me\r\nComment: \"long \\\r\nline\"\r\n"+f[2][:70]+"\r\n"+f[2][70:]+"\r\n---- END SSH2 PUBLIC KEY ----\r\n")
	write(t, c+"/KnownHosts/abc.pub", f[1]+" "+f[2])
	write(t, c+"/ButtonBarV3.ini", "Z:\"Old\"=00000001\n SEND,\"a\\r\",\"b\"\n")
	write(t, c+"/ButtonBarV5.ini", "S:\"Other\"=x\nZ:\"Core && more\"=00000006\n SEND,\"show arp\\r\",\"ACE\",0,0,\"\"\n"+
		" MENU_SEND,\"show ip route | i 10\\r\",0,\"&Routes && more\"\n SEND|terminal length 0\\\\r\\\\p|Setup||0\n RUN_SCRIPT,\"C:\\x.vbs\",Go\n one,two\n MENU_COPY,,Copy\n")

	r, err := INIFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]model.Session{}
	for _, s := range r.Sessions {
		by[strings.Trim(s.Folder+"/"+s.Name, "/")] = s
	}
	s := by["Lab/r1"]
	if len(by) != 9 || !reflect.DeepEqual(s.SSH.Jump, []string{by["outer"].ID, by["Jump/Default"].ID}) || s.Notes != "first\nsecond" || s.KeepAlive.Seconds != 60 ||
		s.SSH.IdentityFiles[0] != `C:\keys\id` || s.Logging.Path != `C:\logs\%N-%Y%M%D.log` || s.Highlight.Mode != "sets" || s.Highlight.Sets[0].ID != RulePrefix+r.Rules[0].Path || s.Port != 0 {
		t.Errorf("%+v", by)
	}
	for i := range s.SSH.Forwards {
		s.SSH.Forwards[i].ID = ""
	}
	if want := []model.PortForward{
		{Name: "web", Kind: "local", BindHost: "127.0.0.1", BindPort: 8033, DestHost: "192.168.1.222", DestPort: 80},
		{Name: "own", Kind: "local", BindPort: 8022, DestHost: "localhost", DestPort: 22},
		{Name: "back", Kind: "remote", BindPort: 9000, DestHost: "localhost", DestPort: 9001},
	}; !reflect.DeepEqual(s.SSH.Forwards, want) {
		t.Errorf("%+v", s.SSH.Forwards)
	}
	if len(r.Hosts) != 2 || r.Hosts[0].Host != "[r1]:2222" || r.Hosts[1].Host != "[10.1.1.1]:2222" || !strings.HasSuffix(r.Hosts[0].Line, f[1]+" "+f[2]) {
		t.Errorf("%+v", r.Hosts)
	}
	got := ""
	for _, b := range r.Bars[0].Buttons {
		got += b.Label + "=" + b.Value + ";"
	}
	if want := `ACE=show arp\r;Routes & more=show ip route | i 10\r;Setup=terminal length 0\r\p;`; len(r.Bars) != 1 || got != want {
		t.Errorf("got %s", got)
	}

	f1, px, con := by["fresh"], by["px"], by["con"]
	f1.ID = ""
	if want := (model.Session{Name: "fresh", Protocol: "ssh", Host: "f", Username: "me"}); !reflect.DeepEqual(f1, want) {
		t.Errorf("%+v", f1)
	}
	if want := (model.TerminalOptions{Type: "xterm-old", Encoding: "iso-8859-2", Scrollback: 50000, EnterSends: "crlf", LocalEcho: "on", ImplicitCR: "on", CharDelayMs: 2, LineDelayMs: 50}); px.Terminal != want ||
		!px.AutoReconnect || !px.SSH.ForwardAgent || px.SSH.IdentityFiles[0] != `C:\keys\all` {
		t.Errorf("%+v", px)
	}
	if want := (model.SerialOptions{Device: "COM3", Baud: 115200, DataBits: 7, Parity: "even", StopBits: "2", Flow: "rtscts+xonxoff"}); con.Serial != want {
		t.Errorf("%+v", con.Serial)
	}
	if want := []Proxy{{Name: "office", Sessions: []string{px.ID, by["px2"].ID}}}; !reflect.DeepEqual(r.Proxies, want) || !reflect.DeepEqual(r.Logins, []string{con.ID}) {
		t.Errorf("%+v %v", r.Proxies, r.Logins)
	}
	if len(r.Themes) != 1 || r.Themes[0].Name != "Yellow / Teal" || r.Themes[0].Colors["tink"] != "#ffff00" || r.Themes[0].Colors["term"] != "#008081" || r.Themes[0].Colors["a0"] != "#010203" {
		t.Errorf("%+v", r.Themes)
	}
	all := strings.Join(r.Warnings, "\n")
	for _, w := range []string{"broken", "loop: the jump host", "1 host keys", "runs a script or", "one,two", "MENU_COPY", "fax0, fax1, fax2, fax3 and 2 more: skipped, protocol TAPI", `px: runs a script after login, which has to be set up again: C:\x.vbs`, "con: uses RTS/CTS", "r1: set the steps after login"} {
		if !strings.Contains(all, w) {
			t.Errorf("no warning about %s in\n%s", w, all)
		}
	}
	if len(r.Warnings) != 10 {
		t.Errorf("%d warnings in\n%s", len(r.Warnings), all)
	}
	// The folder with the sessions leads to the same.
	if x, err := INIFolder(c + "/Sessions"); err != nil || len(x.Sessions) != len(r.Sessions) || len(x.Bars) != 1 {
		t.Errorf("%v %d", err, len(x.Sessions))
	}
	if _, err := INIFolder(t.TempDir()); err == nil {
		t.Error("an empty folder is no error")
	}
}

func TestSettings(t *testing.T) {
	r, err := Settings([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<Export version="3.0">
	<key name="Global"><dword name="Rows">24</dword></key>
	<key name="Sessions">
		<key name="Default"><string name="Protocol Name">SSH2</string><string name="Hostname"/></key>
		<key name="DC &amp; Lab">
			<key name="SSH2">
				<key name="sw1">
					<string name="Protocol Name">SSH2</string><string name="Hostname">10.0.0.1</string>
					<dword name="[SSH2] Port">2222</dword><dword name="Scrollback">128000</dword>
					<string name="Firewall Name">Session:gate</string>
					<array name="Description"><string>one</string><string>two</string></array>
					<array name="Port Forward Table V2"><string>web|127.0.0.1,8033|1|192.168.1.222|80||</string></array>
				</key>
			</key>
		</key>
		<key name="gate"><string name="Protocol Name">Telnet</string><string name="Hostname">g</string><dword name="Port">00000019</dword></key>
	</key>
	<key name="Button Bars"><array name="Main"><string>SEND,"show clock\r","Clock"</string></array></key>
	<key name="Color Schemes"><binary name="x">00</binary></key>
</Export>`))
	if err != nil || len(r.Sessions) != 2 || len(r.Bars) != 1 || r.Bars[0].Buttons[0].Label != "Clock" || len(r.Warnings) != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	s, g := r.Sessions[0], r.Sessions[1]
	if s.Folder != "DC & Lab/SSH2" || s.Name != "sw1" || s.Port != 2222 || s.Notes != "one\ntwo" || s.Terminal.Scrollback != 128000 || len(s.SSH.Forwards) != 1 || s.SSH.Jump[0] != g.ID {
		t.Errorf("%+v", s)
	}
	if g.Protocol != "telnet" || g.Port != 25 {
		t.Errorf("%+v", g)
	}
	for _, bad := range []string{"", "text", "<a><b></a>", "<a><key name=\"x\"/></a>", "<a><key name=\"Sessions\"/></a>"} {
		if _, err := Settings([]byte(bad)); err == nil {
			t.Errorf("%q is no error", bad)
		}
	}
}

func TestFolders(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("other places")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	write(t, home+"/.maker/product/Config/Sessions/DC/a.ini", "x")
	write(t, home+"/.config/other/Config/Sessions/a.ini", "x")
	write(t, home+"/.config/empty/Config/Sessions/a.txt", "x")
	write(t, home+"/.config/none/Config/a.ini", "x")
	if got, want := Folders(), []string{home + "/.config/other/Config", home + "/.maker/product/Config"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

// Exercise the importer's text decoders and parsers without reading user files.
func FuzzMigration(f *testing.F) {
	f.Add([]byte("name,host,port\nr1,[::1],22"))
	f.Add([]byte("ProxyJump \"user@bastion:2222\""))
	f.Add([]byte{0xff, 0xfe, 0x41})
	f.Add([]byte("Windows Registry Editor Version 5.00\r\n\r\n[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\a%20b]\r\n\"HostName\"=\"h\"\r\n\"PortNumber\"=dword:00000016\r\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if len(b) > 65536 {
			t.Skip()
		}
		CSV(b)
		PuTTYReg(b)
		Settings(b)
		words(text(b))
		hostPort(string(b))
	})
}

func TestCSVProductionSerialAndFileSessions(t *testing.T) {
	in := []model.Session{{Name: "Console", Protocol: "serial", Production: true, Serial: model.SerialOptions{Device: "COM8", Baud: 115200, Flow: "rtscts", Parity: "even", DataBits: 7, StopBits: "2", NoDTR: true}}, {Name: "Files", Protocol: "sftp", Host: "box", Production: true}}
	var buf bytes.Buffer
	if err := Export(&buf, in); err != nil {
		t.Fatal(err)
	}
	got, err := CSV(buf.Bytes())
	if err != nil || !reflect.DeepEqual(got.Sessions, in) {
		t.Fatal(err, got, buf.String())
	}
	invalid, err := CSV([]byte("host,port,production\na,22,unknown\nb,70000,true\n"))
	if err != nil || len(invalid.Sessions) > 0 || len(invalid.Warnings) != 2 {
		t.Fatal(err, invalid)
	}
}
