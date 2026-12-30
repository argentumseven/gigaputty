package transport

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/fault"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

const xauthMagic = "MIT-MAGIC-COOKIE-1"

type xDisplay struct {
	network, addr string
	number        int
	cookie        []byte
}

func parseDisplay(d string) (*xDisplay, error) {
	if d == "" {
		d = os.Getenv("DISPLAY")
	}
	if d == "" && runtime.GOOS == "windows" {
		d = "localhost:0"
	}
	if d == "" {
		return nil, errors.New("no X display (DISPLAY is not set)")
	}
	i := strings.LastIndex(d, ":")
	if i < 0 {
		return nil, fmt.Errorf("invalid X display %q", d)
	}
	num, _, _ := strings.Cut(d[i+1:], ".")
	n, err := strconv.Atoi(num)
	if err != nil {
		return nil, fmt.Errorf("invalid X display %q", d)
	}
	x := &xDisplay{number: n}
	switch host := d[:i]; {
	case strings.HasPrefix(host, "/"): // XQuartz: the display name is a socket path
		x.network, x.addr = "unix", d
	case (host == "" || host == "unix") && runtime.GOOS != "windows":
		x.network, x.addr = "unix", fmt.Sprintf("/tmp/.X11-unix/X%d", n)
	default:
		if host == "" {
			host = "127.0.0.1"
		}
		x.network, x.addr = "tcp", net.JoinHostPort(host, strconv.Itoa(6000+n))
	}
	if out, err := exec.Command("xauth", "list", d).Output(); err == nil {
		for _, line := range strings.Split(string(out), "\n") {
			if f := strings.Fields(line); len(f) == 3 && f[1] == xauthMagic {
				x.cookie, _ = hex.DecodeString(f[2])
				break
			}
		}
	}
	return x, nil
}

// requestX11 enables X11 forwarding on ch. The server only ever sees a random
// cookie, which is swapped for the real one when it connects back.
func requestX11(client *ssh.Client, ch ssh.Channel, display string) error {
	x, err := parseDisplay(display)
	if err != nil {
		return err
	}
	fake := make([]byte, 16)
	if _, err := rand.Read(fake); err != nil {
		return err
	}
	chans := client.HandleChannelOpen("x11")
	if chans == nil {
		return errors.New("already active")
	}
	ok, err := ch.SendRequest("x11-req", true, ssh.Marshal(struct {
		Single        bool
		Proto, Cookie string
		Screen        uint32
	}{false, xauthMagic, hex.EncodeToString(fake), 0}))
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("refused by the server")
	}
	go func() {
		for nch := range chans {
			c, reqs, err := nch.Accept()
			if err != nil {
				continue
			}
			go ssh.DiscardRequests(reqs)
			go func() {
				local, err := net.Dial(x.network, x.addr)
				if err != nil {
					c.Close()
					return
				}
				if err := fault.Catch(func() error { return x.relaySetup(local, c, fake) }); err != nil {
					local.Close()
					c.Close()
					return
				}
				pipe(c, local)
			}()
		}
	}()
	return nil
}

// relaySetup forwards the X11 connection setup, replacing the fake cookie.
func (x *xDisplay) relaySetup(dst io.Writer, src io.Reader, fake []byte) error {
	var h [12]byte
	if _, err := io.ReadFull(src, h[:]); err != nil {
		return err
	}
	var order binary.ByteOrder = binary.BigEndian
	if h[0] == 'l' {
		order = binary.LittleEndian
	}
	pad := func(n int) int { return (n + 3) &^ 3 }
	nl, dl := int(order.Uint16(h[6:])), int(order.Uint16(h[8:]))
	rest := make([]byte, pad(nl)+pad(dl))
	if _, err := io.ReadFull(src, rest); err != nil {
		return err
	}
	name, data := string(rest[:nl]), rest[pad(nl):pad(nl)+dl]
	if name != xauthMagic || subtle.ConstantTimeCompare(data, fake) != 1 {
		return errors.New("X11 connection with a wrong cookie rejected")
	}
	var auth []byte
	if len(x.cookie) > 0 {
		order.PutUint16(h[8:], uint16(len(x.cookie)))
		auth = append(auth, rest[:pad(nl)]...)
		auth = append(auth, x.cookie...)
		auth = append(auth, make([]byte, pad(len(x.cookie))-len(x.cookie))...)
	} else {
		order.PutUint16(h[6:], 0)
		order.PutUint16(h[8:], 0)
	}
	_, err := dst.Write(append(h[:], auth...))
	return err
}
