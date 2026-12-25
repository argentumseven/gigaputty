package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// talker is an SSH server that says something once a shell is open.
func talker(t *testing.T, version, text string, after time.Duration) int {
	t.Helper()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{ServerVersion: version, PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) { return nil, nil }}
	cfg.AddHostKey(signer)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			nc, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(nc, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					c, r, err := ch.Accept()
					if err != nil {
						return
					}
					go func() {
						for q := range r {
							q.Reply(true, nil)
							if q.Type == "shell" {
								go func() {
									time.Sleep(after)
									io.WriteString(c, text)
								}()
							}
						}
					}()
				}
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}

// Devices are known by what they say. Many of them have the SSH server of Linux.
func TestRecognizeDevices(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ name, version, text, rules, bar string }{
		{"Junos", "SSH-2.0-OpenSSH_7.5", "Last login: Fri Dec 25 18:01:12 2026 from 10.0.0.9\r\n--- JUNOS 21.4R3-S5.4 Kernel 64-bit XEN JNPR-12.1\r\nadmin@srx345> ", "juniper-junos", ""},
		{"NX-OS", "SSH-2.0-OpenSSH_8.3 PKIX[12.5.1]", "Cisco Nexus Operating System (NX-OS) Software\r\nTAC support: http://www.cisco.com/tac\r\nnx-01# ", "cisco-ios", "cisco-nxos"},
		{"IOS XR", "SSH-2.0-Cisco-2.0", "\r\nRP/0/RP0/CPU0:pe-01#", "cisco-ios", "cisco-iosxr"},
		{"IOS XR over a server of another name", "SSH-2.0-OpenSSH_8.0", "Fri Dec 25 18:01:12.114 UTC\r\nRP/0/RP0/CPU0:pe-01#", "cisco-ios", "cisco-iosxr"},
		{"IOS-XE", "SSH-2.0-Cisco-1.25", "\r\nsw-01#", "cisco-ios", ""},
		{"Linux that says nothing", "SSH-2.0-OpenSSH_9.6", "admin@web-02:~$ ", "linux-admin", ""},
		{"Ubuntu", "SSH-2.0-OpenSSH_9.6p1 Ubuntu-3ubuntu13", "Welcome to Ubuntu 24.04.5 LTS\r\nadmin@web-02:~$ ", "linux-admin", "linux-debian"},
		{"Debian that says nothing", "SSH-2.0-OpenSSH_9.2p1 Debian-2+deb12u3", "admin@db-01:~$ ", "linux-admin", "linux-debian"},
		{"Rocky", "SSH-2.0-OpenSSH_8.7", "Activate the web console with: systemctl enable --now cockpit.socket\r\n\r\n[admin@app-01 ~]$ ", "linux-admin", "linux-redhat"},
		{"Alpine", "SSH-2.0-OpenSSH_9.7", "Welcome to Alpine!\r\n\r\nnode:~$ ", "linux-admin", "linux-other"},
		{"FreeBSD", "SSH-2.0-OpenSSH_9.7 FreeBSD-20240806", "admin@gate:~ $ ", "linux-admin", "general"},
		{"IOS-XE router", "SSH-2.0-Cisco-1.25", "\r\nrt-01#show version | include Software\r\nCisco IOS Software [Bengaluru], ISR Software (X86_64_LINUX_IOSD-UNIVERSALK9-M), Version 17.6.5, RELEASE SOFTWARE (fc2)\r\nrt-01#", "cisco-ios", "cisco-ios-router"},
		{"IOS-XE switch", "SSH-2.0-Cisco-1.25", "\r\nsw-01#show version | include Software\r\nCisco IOS Software [Cupertino], Catalyst L3 Switch Software (CAT9K_IOSXE), Version 17.9.4a, RELEASE SOFTWARE (fc3)\r\nsw-01#", "cisco-ios", ""},
		{"ASA", "SSH-2.0-Cisco-1.25", "Type help or '?' for a list of available commands.\r\nfw-01> ", "cisco-asa", ""},
	} {
		t.Run(x.name, func(t *testing.T) {
			t.Parallel()
			a, w := open(t)
			s := model.Session{Name: x.name, Protocol: "ssh", Host: "127.0.0.1", Port: talker(t, x.version, x.text, 700*time.Millisecond), Username: "admin"}
			w.reply["secret"] = map[string]any{"value": "pw"}
			id := connect(t, a, w, s)
			w.wait("the device", func() bool { return w.tabs[id].Detected == x.rules && w.tabs[id].Bar == x.bar })
			time.Sleep(1200 * time.Millisecond)
			w.mu.Lock()
			defer w.mu.Unlock()
			if i := w.tabs[id]; i.Detected != x.rules || i.Bar != x.bar {
				t.Errorf("later it is %s, %s", i.Detected, i.Bar)
			}
		})
	}
}

func TestReleaseBar(t *testing.T) {
	for text, want := range map[string]string{
		"NAME=\"Ubuntu\"\nID=ubuntu\nID_LIKE=debian\n":   "linux-debian",
		"ID=linuxmint\nID_LIKE=\"ubuntu debian\"\n":      "linux-debian",
		"ID=\"rocky\"\nID_LIKE=\"rhel centos fedora\"\n": "linux-redhat",
		"ID=fedora\n": "linux-redhat",
		"ID=arch\n":   "",
		"":            "",
	} {
		if got := releaseBar(text); got != want {
			t.Errorf("%q: %q, not %q", text, got, want)
		}
	}
}
