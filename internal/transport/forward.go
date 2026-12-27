package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"slices"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// ForwardManager runs the port forwards of one SSH connection.
type ForwardManager struct {
	client *ssh.Client
	mu     sync.Mutex
	active map[string]*forward
}

// ForwardStatus is a snapshot for the UI.
type ForwardStatus struct {
	model.PortForward
	Listening   string `json:"listening"`
	Connections int64  `json:"connections"`
	Open        int64  `json:"open"`
	BytesOut    int64  `json:"bytesOut"`
	BytesIn     int64  `json:"bytesIn"`
	LastError   string `json:"lastError,omitempty"`
}

type forward struct {
	spec             model.PortForward
	l                net.Listener
	total, open      atomic.Int64
	bytesIn, bytesUp atomic.Int64
	lastErr          atomic.Value

	mu      sync.Mutex
	conns   map[net.Conn]bool
	stopped bool
}

// hold remembers a connection until the forward is stopped. It fails when that
// has happened already.
func (f *forward) hold(c net.Conn) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stopped {
		c.Close()
		return false
	}
	if f.conns == nil {
		f.conns = map[net.Conn]bool{}
	}
	f.conns[c] = true
	return true
}

func (f *forward) release(c net.Conn) {
	f.mu.Lock()
	delete(f.conns, c)
	f.mu.Unlock()
	c.Close()
}

// stop closes the listener and everything that came through it.
func (f *forward) stop() error {
	err := f.l.Close()
	f.mu.Lock()
	f.stopped = true
	conns := slices.Collect(maps.Keys(f.conns))
	f.mu.Unlock()
	for _, c := range conns {
		c.Close()
	}
	return err
}

func newForwardManager(c *ssh.Client) *ForwardManager {
	return &ForwardManager{client: c, active: map[string]*forward{}}
}

func describeForward(f model.PortForward) string {
	bind := net.JoinHostPort(orLocalhost(f.BindHost), strconv.Itoa(f.BindPort))
	if f.Kind == "dynamic" {
		return bind + " (SOCKS)"
	}
	return bind + " -> " + net.JoinHostPort(f.DestHost, strconv.Itoa(f.DestPort))
}

func orLocalhost(h string) string {
	if h == "" {
		return "127.0.0.1"
	}
	return h
}

// Start begins listening. The spec must have a unique ID.
func (m *ForwardManager) Start(spec model.PortForward) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.active[spec.ID]; ok {
		return errors.New("already running")
	}
	if spec.Kind != "dynamic" && (spec.DestHost == "" || spec.DestPort == 0) {
		return errors.New("no destination")
	}
	bind := net.JoinHostPort(orLocalhost(spec.BindHost), strconv.Itoa(spec.BindPort))
	f := &forward{spec: spec}
	var err error
	switch spec.Kind {
	case "local", "dynamic":
		f.l, err = net.Listen("tcp", bind)
	case "remote":
		f.l, err = m.client.Listen("tcp", bind)
	default:
		err = fmt.Errorf("unknown SSH tunnel type %q", spec.Kind)
	}
	if err != nil {
		return err
	}
	m.active[spec.ID] = f
	go m.serve(f)
	return nil
}

func (m *ForwardManager) serve(f *forward) {
	for {
		c, err := f.l.Accept()
		if err != nil {
			return
		}
		go func() {
			f.total.Add(1)
			f.open.Add(1)
			defer f.open.Add(-1)
			if err := m.handle(f, c); err != nil {
				f.lastErr.Store(err.Error())
			}
		}()
	}
}

func (m *ForwardManager) handle(f *forward, c net.Conn) error {
	if !f.hold(c) {
		return nil
	}
	defer f.release(c)
	dest := net.JoinHostPort(f.spec.DestHost, strconv.Itoa(f.spec.DestPort))
	var up net.Conn
	var err error
	switch f.spec.Kind {
	case "remote":
		up, err = net.DialTimeout("tcp", dest, 15*time.Second)
	case "local":
		up, err = m.client.Dial("tcp", dest)
	case "dynamic":
		up, err = m.socks(c)
	}
	if err != nil {
		return err
	}
	if !f.hold(up) {
		return nil
	}
	defer f.release(up)
	// Out is what leaves this computer. What comes from the far end of a remote
	// forward goes in.
	out, in := &f.bytesUp, &f.bytesIn
	if f.spec.Kind == "remote" {
		out, in = in, out
	}
	countedPipe(c, up, out, in)
	return nil
}

// socks serves one SOCKS4, SOCKS4a or SOCKS5 CONNECT request.
func (m *ForwardManager) socks(c net.Conn) (net.Conn, error) {
	c.SetDeadline(time.Now().Add(20 * time.Second))
	defer c.SetDeadline(time.Time{})
	var ver [1]byte
	if _, err := io.ReadFull(c, ver[:]); err != nil {
		return nil, err
	}
	switch ver[0] {
	case 4:
		var h [7]byte
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return nil, err
		}
		port := binary.BigEndian.Uint16(h[1:])
		host := net.IP(h[3:7]).String()
		if _, err := readCString(c); err != nil {
			return nil, err
		}
		if h[3] == 0 && h[4] == 0 && h[5] == 0 && h[6] != 0 {
			name, err := readCString(c)
			if err != nil {
				return nil, err
			}
			host = name
		}
		if h[0] != 1 {
			c.Write([]byte{0, 0x5b, 0, 0, 0, 0, 0, 0})
			return nil, errors.New("SOCKS: only CONNECT is supported")
		}
		up, err := m.client.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
		if err != nil {
			c.Write([]byte{0, 0x5b, 0, 0, 0, 0, 0, 0})
			return nil, err
		}
		_, err = c.Write([]byte{0, 0x5a, 0, 0, 0, 0, 0, 0})
		return up, err
	case 5:
		var n [1]byte
		if _, err := io.ReadFull(c, n[:]); err != nil {
			return nil, err
		}
		if _, err := io.CopyN(io.Discard, c, int64(n[0])); err != nil {
			return nil, err
		}
		if _, err := c.Write([]byte{5, 0}); err != nil {
			return nil, err
		}
		var h [4]byte
		if _, err := io.ReadFull(c, h[:]); err != nil {
			return nil, err
		}
		var host string
		switch h[3] {
		case 1, 4:
			ip := make(net.IP, map[byte]int{1: 4, 4: 16}[h[3]])
			if _, err := io.ReadFull(c, ip); err != nil {
				return nil, err
			}
			host = ip.String()
		case 3:
			if _, err := io.ReadFull(c, n[:]); err != nil {
				return nil, err
			}
			b := make([]byte, n[0])
			if _, err := io.ReadFull(c, b); err != nil {
				return nil, err
			}
			host = string(b)
		default:
			return nil, errors.New("SOCKS: bad address type")
		}
		var p [2]byte
		if _, err := io.ReadFull(c, p[:]); err != nil {
			return nil, err
		}
		reply := func(code byte) error {
			_, err := c.Write([]byte{5, code, 0, 1, 0, 0, 0, 0, 0, 0})
			return err
		}
		if h[1] != 1 {
			reply(7)
			return nil, errors.New("SOCKS: only CONNECT is supported")
		}
		up, err := m.client.Dial("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(p[:])))))
		if err != nil {
			reply(5)
			return nil, err
		}
		return up, reply(0)
	}
	return nil, fmt.Errorf("SOCKS: unknown version %d", ver[0])
}

func readCString(r io.Reader) (string, error) {
	var out []byte
	var b [1]byte
	for len(out) < 256 {
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return "", err
		}
		if b[0] == 0 {
			return string(out), nil
		}
		out = append(out, b[0])
	}
	return "", errors.New("SOCKS: name too long")
}

// Stop ends one forward and the connections through it.
func (m *ForwardManager) Stop(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.active[id]
	if !ok {
		return errors.New("not running")
	}
	delete(m.active, id)
	return f.stop()
}

// StopAll ends all forwards.
func (m *ForwardManager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, f := range m.active {
		f.stop()
		delete(m.active, id)
	}
}

// List returns the running forwards.
func (m *ForwardManager) List() []ForwardStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []ForwardStatus{}
	for _, f := range m.active {
		s := ForwardStatus{
			PortForward: f.spec, Connections: f.total.Load(), Open: f.open.Load(),
			BytesOut: f.bytesUp.Load(), BytesIn: f.bytesIn.Load(),
		}
		if a := f.l.Addr(); a != nil {
			s.Listening = a.String()
		}
		s.LastError, _ = f.lastErr.Load().(string)
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
