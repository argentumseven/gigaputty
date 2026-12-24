package importer

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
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
	for _, bad := range [][2]string{{"rsa2@22:h", "0x10001"}, {"rsa2@22:h", "x,y"}, {"rsa@22:h", "0x23,0x1"}, {"nonsense", ""}, {"ssh-ed25519@22:h", "0x1,0x" + strings.Repeat("f", 65)}, {"ecdsa-sha2-nistp256@22:h", "nistp999,0x1,0x1"}, {"ecdsa-sha2-nistp256@22:h", "nistp256,0x1,0x1"}} {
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
	if len(r.Themes) != 1 || r.Themes[0].Colours["tink"] != "#010203" || r.Themes[0].Colours["term"] != "#ffffff" || r.Themes[0].Colours["a1"] != "#c80000" || len(r.Themes[0].Colours) != 20 {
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
Z:"Login Script V3"=00000001
 something
`)
	session("loop", "l", "S:\"Firewall Name\"=Session:loop\n")
	session("px", "p", "S:\"Firewall Name\"=office\n")
	write(t, c+"/Sessions/Lab/__FolderData__.ini", "S:\"x\"=y\n")
	write(t, c+"/Keywords/Mine.ini", "Z:\"Keyword List V2\"=00000001\n \"up\",0000ff00\n")
	keys, _ := os.ReadFile("testdata/hostkeys.txt")
	f := strings.Fields(strings.Split(string(keys), "\n")[2])
	write(t, c+"/KnownHosts/r1[10.1.1.1]2222.pub", "---- BEGIN SSH2 PUBLIC KEY ----\r\nSubject: me\r\nComment: \"long \\\r\nline\"\r\n"+f[2][:70]+"\r\n"+f[2][70:]+"\r\n---- END SSH2 PUBLIC KEY ----\r\n")
	write(t, c+"/KnownHosts/abc.pub", f[1]+" "+f[2])
	write(t, c+"/ButtonBarV3.ini", "Z:\"Old\"=00000001\n SEND,\"a\\r\",\"b\"\n")
	write(t, c+"/ButtonBarV5.ini", "S:\"Other\"=x\nZ:\"Core && more\"=00000005\n"+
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
	if len(by) != 5 || !reflect.DeepEqual(s.SSH.Jump, []string{by["outer"].ID, by["Jump/Default"].ID}) || s.Notes != "first\nsecond" || s.KeepAlive.Seconds != 60 ||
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
	if len(r.Bars) != 1 || len(r.Bars[0].Buttons) != 2 || r.Bars[0].Buttons[0].Label != "Routes & more" || r.Bars[0].Buttons[0].Value != `show ip route | i 10\r` ||
		r.Bars[0].Buttons[1].Label != "Setup" || r.Bars[0].Buttons[1].Value != `terminal length 0\r\p` {
		t.Errorf("%+v", r.Bars)
	}
	all := strings.Join(r.Warnings, "\n")
	for _, w := range []string{"broken", "loop: the jump host", "proxy office", "steps after login", "1 host keys", "runs a script", "one,two", "MENU_COPY"} {
		if !strings.Contains(all, w) {
			t.Errorf("no warning about %s in\n%s", w, all)
		}
	}
	if _, err := INIFolder(t.TempDir()); err == nil {
		t.Error("an empty folder is no error")
	}
}
