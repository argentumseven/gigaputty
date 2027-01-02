package main

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type notices chan []any

func (n notices) Notify(app string, _ uint32, icon, title, text string, _ []string, hints map[string]dbus.Variant, _ int32) (uint32, *dbus.Error) {
	n <- []any{app, icon, title, text, hints["transient"].Value()}
	return 1, nil
}

// A desktop shows that a session wants someone, and not which one it is.
func TestAttention(t *testing.T) {
	file, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is not installed")
	}
	c := exec.Command(file, "--session", "--nofork", "--print-address")
	out, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { c.Process.Kill(); c.Wait() }()
	at, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(at))
	attention(nil) // nobody is there to show it
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer bus.Close()
	got := make(notices, 1)
	if err := bus.Export(got, "/org/freedesktop/Notifications", "org.freedesktop.Notifications"); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.RequestName("org.freedesktop.Notifications", 0); err != nil {
		t.Fatal(err)
	}
	attention(nil)
	select {
	case n := <-got:
		if n[0] != "GigaPuTTY" || n[2] != "Output has stopped" || n[4] != true {
			t.Errorf("it shows %q", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("it shows nothing")
	}
}
