package macro

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// A line with a password goes out by itself, and only when its turn comes.
func TestSecretLines(t *testing.T) {
	for _, c := range []struct {
		text   string
		answer map[string]string
		want   []string
	}{
		{`enable\r{{enable}}\rterm len 0\rshow run\r`, nil, []string{"send enable\r", "secret ‹enable›\r", "send term len 0\rshow run\r"}},
		{`{{username}}\r{{password}}\r`, nil, []string{"send <username>\r", "secret ‹password›\r"}},
		// A PIN and a code in one answer.
		{`{{password}},{{?!Code}}\r`, map[string]string{"Code": "123"}, []string{"secret (123)‹password›,‹Code›\r"}},
		{`{{?!A}}\n{{?!B}}`, map[string]string{"A": "1", "B": "2"}, []string{"secret (1)‹A›\n", "secret (2)‹B›"}},
		// Asked once, and hidden when it has to be hidden anywhere.
		{`{{?Key}}\r{{?!Key}}\r`, map[string]string{"Key": "k"}, []string{"secret (k)‹Key›\r", "secret (k)‹Key›\r"}},
		// An answer cannot press Enter.
		{`{{?!A}}{{?B}}\r`, map[string]string{"A": "x\ry\n", "B": "1\r\n2"}, []string{"secret (xy)‹A›12\r"}},
		{`{{for x:{{password}}}}{{$x}}{{end}}`, nil, []string{"error {{for x:{{password}}}}: a password cannot be a list"}},
		{`{{for x:{{?!L}}}}{{$x}}{{end}}`, nil, []string{"error {{for x:{{?!L}}}}: a password cannot be a list"}},
	} {
		e := &env{answer: c.answer}
		m, err := ParseLogin(c.text, nil)
		if err == nil {
			err = m.Run(context.Background(), e)
		}
		if err != nil {
			e.log = append(e.log, "error "+err.Error())
		}
		if !reflect.DeepEqual(e.log, c.want) {
			t.Errorf("%s\n got %q\nwant %q", c.text, e.log, c.want)
		}
	}
}

// There is no way to write a button that sends a saved password, the clipboard,
// or anything secret in a line that the device repeats.
func TestNoPasswordsInButtons(t *testing.T) {
	snippet := func(name string) (string, bool) {
		return map[string]string{"p": `{{password}}\r`, "open": "username bob secret "}[name], true
	}
	refused := func(err error) bool {
		r := Refused("")
		return errors.As(err, &r)
	}
	for _, tag := range []string{"{{password}}", "{{enable}}", "{{clipboard}}", `\v`, "{{ PassWord }}", "{{ENABLE}}", "{{snippet:p}}"} {
		for _, text := range []string{"%", `enable\r%\r`, `enable\r{{wait:assword}}%\r`, `{{if ?A:x}}%{{end}}`, `{{?A}}{{for x:1-2}}%{{end}}`, `{{for x:%}}{{$x}}{{end}}`, `{{?!A}}%`} {
			if _, err := Parse(strings.ReplaceAll(text, "%", tag), snippet); !refused(err) {
				t.Errorf("%s in %s: %v", tag, text, err)
			}
		}
		if _, err := ParseTemplate("a=" + tag); tag[0] == '{' && tag != "{{snippet:p}}" && !refused(err) {
			t.Errorf("%s in a web request: %v", tag, err)
		}
	}
	// A sign-in step has the two passwords, but not by way of a snippet, which
	// buttons have as well.
	for _, text := range []string{"{{clipboard}}", `\v`, "{{snippet:p}}", `login {{username}} {{password}}\r`} {
		if _, err := ParseLogin(text, snippet); !refused(err) {
			t.Errorf("%s in a sign-in step: %v", text, err)
		}
	}
	for _, text := range []string{
		`username bob secret {{?!P}}\r`,
		`copy ftp://bob:{{?!P}}@x\r`,
		` {{?!P}}\r`,
		`{{username}} {{?!P}}\r`,
		`{{?A}}{{?!P}}`,
		`{{snippet:open}}{{?!P}}`,
		`show clock\rset {{?!P}}\r`,
		`{{if ?A:x}}secret {{end}}{{?!P}}`,
		`{{if ?A:x}}\r{{else}}secret {{end}}{{?!P}}`,
		`secret {{if ?A:x}}{{?!P}}{{end}}`,
		`{{for x:1-2}}{{?!P}}\rsecret {{end}}`,
		`username bob secret {{?New password}}\r`,
	} {
		if _, err := Parse(text, snippet); !refused(err) || !strings.Contains(err.Error(), "}} stands in a command") {
			t.Errorf("%s: %v", text, err)
		}
	}
	for _, text := range []string{
		`enable\r{{?!P}}\r`,
		`{{?!P}}`,
		`{{?!P}}{{?!Q}}\r`,
		`{{?!P}} and more\r{{?!Q}}\r`,
		`enable\r{{wait:assword}}{{?!P}}\rshow clock\r`,
		`{{for x:1-2}}enable\r{{?!P}}\r{{end}}`,
		`{{if ?A:x}}su\r{{else}}enable\r{{end}}{{?!P}}\r`,
	} {
		if _, err := Parse(text, snippet); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestWritten(t *testing.T) {
	const x = "Hunter2!"
	for _, text := range []string{
		`enable\r{{wait:assword}}` + x + `\r`,
		`enable\r{{wait:[Pp]assword:\s*$}}` + x + `\r`,
		`su\r{{wait 5:pass(word|code): *$}}` + x,
		`{{wait:PIN:}}` + x + `{{?Code}}\r`,
		`conf t\rusername bob privilege 15 secret 0 ` + x + `\r`,
		`username bob algorithm-type scrypt secret ` + x + `\r`,
		`{{if ?Mode:x}}a{{else}}enable secret ` + x + `\r{{end}}`,
		`enable password level 15 ` + x + `\renable password 7 ` + x + `\r`,
		`snmp-server community ` + x + ` RO\r`,
		`snmp-server user u g v3 auth sha ` + x + ` priv aes 128 {{?Priv}}\r`,
		`snmp-server user u g v3 auth sha {{?Auth}} priv aes 128 ` + x + `\r`,
		`tacacs-server host 10.0.0.1 key 7 ` + x + `\r`,
		`tacacs server a\r key 7 ` + x + `\r`,
		`crypto isakmp key ` + x + ` address 192.0.2.1\r`,
		`neighbor 192.0.2.1 password ` + x + `\r`,
		`ip ospf message-digest-key 1 md5 ` + x + `\r`,
		`ntp authentication-key 1 md5 ` + x + `\r`,
		`set system root-authentication encrypted-password "` + x + `"\r`,
		`set security ike policy p pre-shared-key ascii-text "` + x + `"\r`,
		`copy run ftp://bob:` + x + `@192.0.2.1/x\r`,
		`copy run ftp://{{username}}:` + x + `@{{host}}/x\r`,
		`curl --password=` + x + ` https://x\r`,
		`PGPASSWORD=` + x + ` psql\r`,
		`sshpass -p ` + x + ` ssh x\r`,
		`enable\r{{?!Enable|` + x + `}}\r`,
	} {
		m, err := Parse(text, nil)
		if err != nil {
			t.Fatal(text, err)
		}
		if got := m.Written(); got == "" || strings.Contains(got, x) {
			t.Errorf("%s: %q", text, got)
		}
	}
	for _, text := range []string{
		`enable\r{{wait:assword}}{{?!Enable}}\rconf t\r`,
		`enable\r{{?!Enable}}\rshow run\r`,
		`{{wait:Password:}}\r\rshow clock\r`,
		`{{wait:password changed}}show clock\r`,
		`copy running-config tftp://192.0.2.1/x\r`,
		`show running-config | include password foo\r`,
		`do show run | i secret 5\r`,
		`no username bob password foo\r`,
		`service password-encryption\r`,
		`password encryption aes\r`,
		`security passwords min-length 15\r`,
		`show snmp community\r`,
		`crypto key generate rsa modulus 4096\r`,
		`key chain ospf\r key 1\r`,
		`grep -i password /var/log/auth.log\r`,
		`passwd {{?User}}\r`,
		`request system set-encryption-key\r`,
		`https://192.0.2.1:8443/x\r`,
	} {
		m, err := Parse(text, nil)
		if err != nil {
			t.Fatal(text, err)
		}
		if got := m.Written(); got != "" {
			t.Errorf("%s: %q", text, got)
		}
	}
	if WrittenIn("ssh bob@sw1") != "" || WrittenIn("snmp-server community "+x) != "snmp-server community …" {
		t.Error(WrittenIn("snmp-server community " + x))
	}
}
