package serve

import (
	"strings"
	"testing"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Obsolete encryption is only there when somebody asked for it.
func TestSCPOldAlgorithms(t *testing.T) {
	dial := func(port string, c ssh.Config, hostKeys ...string) error {
		cl, err := ssh.Dial("tcp", "127.0.0.1:"+port, &ssh.ClientConfig{Config: c, User: "u", Auth: []ssh.AuthMethod{ssh.Password("p")},
			HostKeyCallback: ssh.InsecureIgnoreHostKey(), HostKeyAlgorithms: hostKeys})
		if err == nil {
			cl.Close()
		}
		return err
	}
	for _, old := range []bool{false, true} {
		_, _, port, _ := start(t, Options{Kind: SCP, User: "u", Password: "p", OldAlgorithms: old, LegacyPeer: "127.0.0.1", Minutes: 15})
		for name, c := range map[string]ssh.Config{
			"des":    {Ciphers: []string{"des-cbc"}},
			"rc4":    {Ciphers: []string{"arcfour"}},
			"3des":   {Ciphers: []string{"3des-cbc"}},
			"group1": {KeyExchanges: []string{"diffie-hellman-group1-sha1"}},
			"md5":    {MACs: []string{"hmac-md5-96"}, Ciphers: []string{"aes128-ctr"}},
		} {
			if err := dial(port, c); err == nil {
				t.Errorf("%s with old=%v: %v", name, old, err)
			}
		}
		for _, c := range []ssh.Config{{Ciphers: []string{"aes128-cbc"}}, {KeyExchanges: []string{"diffie-hellman-group14-sha1"}}} {
			if err := dial(port, c); (err == nil) != old {
				t.Errorf("maintenance %v: %v", old, err)
			}
		}
		if err := dial(port, ssh.Config{}, ssh.KeyAlgoRSA); (err == nil) != old {
			t.Errorf("ssh-rsa with old=%v: %v", old, err)
		}
		if err := dial(port, ssh.Config{}); err != nil {
			t.Errorf("modern client with old=%v: %v", old, err)
		}
		if err := dial(port, ssh.Config{}, ssh.KeyAlgoRSASHA256); err != nil {
			t.Errorf("rsa-sha2-256 with old=%v: %v", old, err)
		}
	}
}

// A password alone protects nothing, so it must not look as if it did.
func TestPasswordNeedsUser(t *testing.T) {
	for _, kind := range []string{FTP, HTTP, HTTPS, SCP} {
		s, err := Start(Options{Kind: kind, Dir: t.TempDir(), Host: "127.0.0.1", Port: 1, Password: "p"}, func(Event) {})
		if err == nil {
			s.Close()
		}
		if err == nil || !strings.Contains(err.Error(), "user name") {
			t.Errorf("%s: %v", kind, err)
		}
	}
}

func TestBoundLegacyServer(t *testing.T) {
	for _, bad := range []Options{
		{Host: "0.0.0.0", LegacyPeer: "127.0.0.1", Minutes: 10},
		{Host: "127.0.0.1", LegacyPeer: "", Minutes: 10},
		{Host: "127.0.0.1", LegacyPeer: "example.test", Minutes: 10},
		{Host: "127.0.0.1", LegacyPeer: "127.0.0.1", Minutes: 0},
		{Host: "127.0.0.1", LegacyPeer: "127.0.0.1", Minutes: 16},
	} {
		bad.Kind, bad.OldAlgorithms = SCP, true
		if _, err := Start(bad, func(Event) {}); err == nil || !strings.Contains(err.Error(), "legacy SCP") {
			t.Errorf("%+v: %v", bad, err)
		}
	}
	_, _, port, _ := start(t, Options{Kind: SCP, User: "u", Password: "p", OldAlgorithms: true, LegacyPeer: "192.0.2.1", Minutes: 10})
	conn, err := ssh.Dial("tcp", "127.0.0.1:"+port, &ssh.ClientConfig{User: "u", Auth: []ssh.AuthMethod{ssh.Password("p")}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err == nil {
		conn.Close()
		t.Fatal("legacy listener accepted an unlisted client")
	}
}
