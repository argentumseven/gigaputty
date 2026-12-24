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
	if err != nil || len(r.Sessions) != 2 || len(r.Warnings) != 1 {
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
	r, err = INIFolder(dir)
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
