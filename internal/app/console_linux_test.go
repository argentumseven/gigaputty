package app

import (
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/argentumseven/gigaputty/internal/model"
)

// console is a device behind a serial line, or behind a terminal server. It
// takes characters as fast as the line brings them, has little room for them,
// and does not read while it works on a command. What does not fit is lost, as
// on a real one.
type console struct {
	line io.ReadWriter
	baud int           // 0 = as fast as they come
	room int           // characters that wait, 0 = any number
	work time.Duration // for a command
	net  bool          // it speaks telnet
	mute bool          // it does not show what it gets
	eat  int           // this character gets lost, counted from 1
	cert bool          // it is asked for a certificate, with lines up to "quit"

	mu    sync.Mutex
	got   []string // the lines that came
	lost  int
	level string
	busy  bool
}

func (c *console) prompt() string { return "sw-01" + c.level + "#" }

func (c *console) say(text string) { io.WriteString(c.line, text) }

// message is written at any time, as consoles do.
func (c *console) message() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.say("\r\n*Mar  1 00:12:01.003: %LINK-3-UPDOWN: Interface Gi1/0/3, changed state to down\r\n")
}

func (c *console) lines() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.got...)
}

func (c *console) run() {
	in := make(chan byte, max(c.room, 1))
	if c.room == 0 {
		in = make(chan byte, 1<<20)
	}
	go func() {
		defer close(in)
		b := make([]byte, 256)
		due, skip := time.Now(), 0
		for {
			n, err := c.line.Read(b)
			if err != nil {
				return
			}
			for _, x := range b[:n] {
				if skip > 0 || x == 0xff && c.net {
					if skip == 0 {
						skip = 3
					}
					skip-- // an option, which has three bytes when there is no answer
					if x >= 240 && x < 250 {
						skip = 0 // a command has two, such as the one of a keepalive
					}
					continue
				}
				if x == 0 {
					continue
				}
				if c.baud > 0 {
					due = due.Add(time.Second * 10 / time.Duration(c.baud))
					if d := time.Until(due); d > time.Millisecond {
						time.Sleep(d)
					} else if d < -20*time.Millisecond {
						due = time.Now()
					}
				}
				select {
				case in <- x:
				default:
					c.mu.Lock()
					c.lost++
					c.mu.Unlock()
				}
			}
		}
	}()
	c.say(c.prompt())
	line, n := "", 0
	for x := range in {
		if x == '\n' {
			continue
		}
		if n++; n == c.eat {
			continue
		}
		if x == 0x15 { // Ctrl+U
			c.mu.Lock()
			c.say(strings.Repeat("\b \b", len(line)))
			c.mu.Unlock()
			line = ""
			continue
		}
		if x != '\r' {
			line += string(x)
			if !c.mute {
				c.mu.Lock()
				c.say(string(x))
				c.mu.Unlock()
			}
			continue
		}
		c.mu.Lock()
		c.got = append(c.got, line)
		c.say("\r\n")
		first, rest, _ := strings.Cut(line, " ")
		switch {
		case c.cert:
			if line == "quit" {
				c.cert = false
				c.say("% The certificate was imported\r\n" + c.prompt())
			}
		case line == "crypto ca certificate chain":
			c.cert = true
			c.say("Enter the certificate, end with the word quit on a line by itself\r\n")
		default:
			switch first {
			case "conf":
				c.level = "(config)"
			case "interface":
				c.level = "(config-if)"
			case "end":
				c.level = ""
			case "long":
				for i := range 30000 {
					fmt.Fprintf(c.line, "%d %s\r\n", i, rest)
				}
			case "show":
				c.say("the answer\r\n")
			case "write": // that takes its time
				c.say("Building configuration...\r\n")
				c.mu.Unlock()
				time.Sleep(6500 * time.Millisecond)
				c.mu.Lock()
				c.say("[OK]\r\n")
			}
		}
		if !c.cert && !c.mute {
			c.say(c.prompt())
		}
		cert := c.cert
		c.mu.Unlock()
		line = ""
		if c.work > 0 && !cert {
			time.Sleep(c.work)
		} else if c.work > 0 {
			time.Sleep(c.work / 4)
		}
	}
}

// serial starts a device on a virtual serial line.
func (c *console) serial(t *testing.T) model.Session {
	t.Helper()
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { m.Close() })
	if err := unix.IoctlSetPointerInt(int(m.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	n, err := unix.IoctlGetInt(int(m.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/dev/pts/%d", n)
	// One end stays open, so that the line does not hang up between connections.
	s, err := os.OpenFile(path, os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() { s.Close() })
	tio, err := unix.IoctlGetTermios(int(s.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	tio.Lflag &^= unix.ECHO | unix.ICANON | unix.ISIG
	tio.Oflag &^= unix.OPOST
	tio.Iflag &^= unix.ICRNL
	unix.IoctlSetTermios(int(s.Fd()), unix.TCSETS, tio)
	c.line = m
	go c.run()
	return model.Session{Name: "sw-01", Protocol: model.ProtoSerial, Serial: model.SerialOptions{Device: path, Baud: 9600}}
}

// telnet starts a device behind a terminal server.
func (c *console) telnet(t *testing.T) model.Session {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		conn, err := l.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		c.line, c.net = conn, true
		c.say("\xff\xfb\x01\xff\xfb\x03") // it echoes, and sends single characters
		c.run()
	}()
	return model.Session{Name: "sw-01", Protocol: model.ProtoTelnet, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
}

// fakeCertificate is what one looks like: many lines of the same length.
func fakeCertificate(lines int) []string {
	out := []string{"-----BEGIN CERTIFICATE-----"}
	for i := range lines {
		b := make([]byte, 48)
		for k := range b {
			b[k] = byte(i*31 + k*7)
		}
		out = append(out, base64.StdEncoding.EncodeToString(b))
	}
	return append(out, "-----END CERTIFICATE-----")
}
