package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"io"
	"net"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/keywords"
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
		{"SRX of an older release", "SSH-2.0-OpenSSH_6.6", "--- JUNOS 15.1X49-D170.4 built 2019-02-22 22:01:08 UTC\r\nadmin@fw-01> ", "juniper-junos", "juniper-srx"},
		{"SRX in a cluster", "SSH-2.0-OpenSSH_7.5", "--- JUNOS 21.4R3-S5.4 Kernel 64-bit XEN JNPR-12.1\r\n{primary:node0}\r\nadmin@fw-01> ", "juniper-junos", "juniper-srx"},
		{"switches in a virtual chassis", "SSH-2.0-OpenSSH_7.5", "--- JUNOS 21.4R3-S5.4 Kernel 64-bit\r\n{master:0}\r\nadmin@ex-01> ", "juniper-junos", ""},
		{"wireless controller", "SSH-2.0-Cisco-1.25", "\r\nwlc-01#show version | include Software\r\nCisco IOS Software [Cupertino], C9800-CL Software (C9800-CL-K9_IOSXE), Version 17.9.4a, RELEASE SOFTWARE (fc3)\r\nwlc-01#", "cisco-ios", "cisco-ios-wireless"},
		{"Firepower", "SSH-2.0-OpenSSH_7.5", "Cisco Fire Linux OS v7.0.1 (build 11)\r\nCisco Firepower 1120 Threat Defense v7.0.1 (build 84)\r\n\r\n> ", "cisco-asa", "cisco-ftd"},
		{"Secure Firewall", "SSH-2.0-CiscoSSH", "Cisco Secure Firewall 3110 Threat Defense v7.4.1 (build 172)\r\n\r\n> ", "cisco-asa", "cisco-ftd"},
		{"Palo Alto", "SSH-2.0-OpenSSH_8.0", "Number of failed attempts since last successful login: 0\r\n\r\nadmin@PA-440(active)> ", "paloalto-panos", ""},
		{"a firewall that says nothing", "SSH-2.0-OpenSSH_8.0", "Last login: Fri Dec 25 18:01:12 2026\r\nadmin@edge-01> ", "network-generic", ""},
		{"another that says nothing", "SSH-2.0-OpenSSH_9.6", "\r\nedge-02 # ", "network-generic", ""},
		{"Huawei", "SSH-2.0-HUAWEI-1.5", "Info: The max number of VTY users is 10.\r\n<core-01>", "huawei-comware", "huawei"},
		{"Comware", "SSH-2.0-Comware-7.1.070", "\r\n<sw-01>", "huawei-comware", "comware"},
		{"AOS-S", "SSH-2.0-Mocana SSH 6.3", "Aruba JL261A 2930F-24G-PoE+-4SFP+ Switch\r\nSoftware revision WC.16.10.0012\r\n\r\nsw-01# ", "aruba-hpe", "aruba-sw"},
		{"wireless controller of Aruba", "SSH-2.0-OpenSSH_7.5", "\r\n(wlc-01) [mynode] #", "aruba-hpe", "aruba-wireless"},
		{"SONiC", "SSH-2.0-OpenSSH_9.2p1 Debian-2+deb12u3", "You are on\r\n  ____   ___  _   _ _  ____\r\n-- Software for Open Networking in the Cloud --\r\nadmin@sonic:~$ ", "dell-sonic", "sonic"},
		{"VyOS", "SSH-2.0-OpenSSH_9.2p1 Debian-2+deb12u3", "Welcome to VyOS!\r\nvyos@rt-01:~$ ", "vyos-frr", "vyos"},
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

// A firewall that says nothing at first is known once its version is asked for.
func TestRecognizeLater(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	s := model.Session{Name: "edge", Protocol: "ssh", Host: "127.0.0.1", Port: talker(t, "SSH-2.0-OpenSSH_8.0", "--- JUNOS 21.4R3-S5.4 Kernel 64-bit\r\nadmin@fw-01> show version\r\nHostname: fw-01\r\nModel: srx345\r\nJunos: 21.4R3-S5.4\r\n\r\nadmin@fw-01> ", 700*time.Millisecond), Username: "admin"}
	w.reply["secret"] = map[string]any{"value": "pw"}
	id := connect(t, a, w, s)
	w.wait("the model", func() bool { return w.tabs[id].Detected == "juniper-junos" && w.tabs[id].Bar == "juniper-srx" })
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

// Only the answer to the question for the version tells what a device is.
func TestAboutItself(t *testing.T) {
	rules, err := keywords.NewLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct{ name, text, id, bar string }{
		{"SRX", "admin@fw-01> show version\nHostname: fw-01\nModel: srx345\nJunos: 21.4R3-S5.4\nJUNOS Software Release [21.4R3-S5.4]\n\nadmin@fw-01> ", "juniper-junos", "juniper-srx"},
		{"FortiGate", "edge-02 # get system status\nVersion: FortiGate-60F v7.4.3,build2573,240201 (GA.M)\nSerial-Number: FGT60FTK00000000\n\nedge-02 # ", "fortinet-fortios", ""},
		{"Palo Alto", "admin@edge-01> show system info | match model\nmodel: PA-440\n\nadmin@edge-01> ", "paloalto-panos", ""},
		{"Palo Alto, all", "admin@edge-01> show system info\nhostname: edge-01\nfamily: 400\nmodel: PA-440\nsw-version: 11.1.2\n", "paloalto-panos", ""},
		{"neighbors", "sw-01#show version\nArista DCS-7050SX3\nsw-01#show cdp neighbors detail\nVersion :\nCisco Nexus Operating System (NX-OS) Software\nsw-01#", "arista-eos", ""},
		{"only neighbors", "sw-01#show lldp neighbors detail\nSystem Description: Juniper Networks, Inc. srx345\nsw-01#", "", ""},
		{"AOS-CX", "6300# show version\n-----------------------------------------------------------------------------\nArubaOS-CX\n(c) Copyright 2017-2023 Hewlett Packard Enterprise Development LP\nVersion      : FL.10.10.1070\n6300# ", "aruba-hpe", "aruba-cx"},
		{"F5", "admin@(lb-01)(cfg-sync In Sync)(Active)(/Common)(tmos)# show sys version\n\nSys::Version\nMain Package\n  Product     BIG-IP\n  Version     16.1.4\n", "f5-bigip", ""},
		{"no question", "Welcome to FortiGate\nadmin@web-02:~$ ls\n", "", ""},
	} {
		text := aboutItself(x.text)
		id := ""
		if text != "" {
			id = rules.Detect("", text)
		}
		if id != x.id || barOf(id, "", text) != x.bar {
			t.Errorf("%s: %q, %q", x.name, id, barOf(id, "", text))
		}
	}
}
