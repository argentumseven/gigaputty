package app

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestLeaves(t *testing.T) {
	for text, want := range map[string]bool{
		"core-sw-01#exit":                                     true,
		"core-sw-01#ex\n\n":                                   true,
		"<HUAWEI>quit\nInfo: closing":                         true,
		"[admin@MikroTik] > /quit":                            true,
		"me@host:~$ exit\nlogout":                             true,
		"asa# exit\n\nLogoff\n":                               true,
		"sw# logout\nDo you want to log out [y/n]? y":         true,
		"core-sw-01(config)#exit\ncore-sw-01#":                false,
		"core-sw-01#show run | include exit":                  false,
		"core-sw-01#reload\nProceed with reload? [confirm]\n": false,
		"interface Gi1/0/1\n exit-address-family":             false,
		"$ exit\n$ make\nbuilding\n":                          false,
		"":                                                    false,
	} {
		if got := leaves(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}

// Telnet ends in the same way when a device restarts and when somebody signs
// out. Only the first is a reason to connect again.
func TestTelnetConnectsAgain(t *testing.T) {
	for name, test := range map[string]struct {
		last  string
		lasts time.Duration
		again bool
	}{
		"restart":       {"sw#reload\r\nProceed with reload? [confirm]\r\n", time.Hour, true},
		"signed out":    {"sw#exit\r\n", time.Hour, false},
		"login timeout": {"% Username: timeout expired!\r\n", 30 * time.Second, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			hang := make(chan bool)
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					go func() {
						go io.Copy(io.Discard, c) // unread input would reset the connection
						io.WriteString(c, "sw#")
						if _, ok := <-hang; ok {
							io.WriteString(c, "\r\n"+test.last)
							time.Sleep(100 * time.Millisecond)
						}
						c.Close()
					}()
				}
			}()
			defer close(hang)
			a, w := open(t)
			id := connect(t, a, w, model.Session{Name: "old", Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, AutoReconnect: true})
			tab, err := a.tab(id)
			if err != nil {
				t.Fatal(err)
			}
			tab.mu.Lock()
			tab.since = time.Now().Add(-test.lasts)
			tab.mu.Unlock()
			hang <- true
			w.wait("the end", func() bool { return w.tabs[id].State == "closed" })
			time.Sleep(300 * time.Millisecond)
			w.mu.Lock()
			i := w.tabs[id]
			w.mu.Unlock()
			if got := strings.HasPrefix(i.Status, "Reconnecting"); got != test.again || i.Ended != (name == "signed out") {
				t.Fatalf("status %q, ended %v", i.Status, i.Ended)
			}
			if test.again {
				w.wait("the connection", func() bool { return w.tabs[id].State == "open" })
			}
		})
	}
}
