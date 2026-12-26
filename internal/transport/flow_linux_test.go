package transport

import (
	"strings"
	"testing"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"

	"github.com/argentumseven/gigaputty/internal/model"
)

func TestSerialFlow(t *testing.T) {
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	o := &Options{Session: &model.Session{Serial: model.SerialOptions{Device: slave.Name(), Flow: "rtscts"}}}
	c, err := openSerial(o)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	flags, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil || flags.Cflag&unix.CRTSCTS == 0 {
		t.Fatal(err, flags)
	}
	o.Session.Serial.NoRTS = true
	if _, err = openSerial(o); err == nil || !strings.Contains(err.Error(), "handshaking") {
		t.Fatal(err)
	}
	o.Session.Serial.Flow = "dsrdtr"
	if _, err = openSerial(o); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatal(err)
	}
}
