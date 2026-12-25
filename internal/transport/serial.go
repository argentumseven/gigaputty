package transport

import (
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"go.bug.st/serial"
	"go.bug.st/serial/enumerator"
)

// SerialPort describes an available port.
type SerialPort struct {
	Name    string `json:"name"`
	Product string `json:"product,omitempty"`
	USB     string `json:"usb,omitempty"`
}

// SerialPorts lists the ports of this computer.
func SerialPorts() ([]SerialPort, error) {
	out := []SerialPort{}
	if list, err := enumerator.GetDetailedPortsList(); err == nil {
		for _, p := range list {
			sp := SerialPort{Name: p.Name, Product: p.Product}
			if p.IsUSB {
				sp.USB = p.VID + ":" + p.PID
			}
			out = append(out, sp)
		}
	} else {
		names, err := serial.GetPortsList()
		if err != nil {
			return out, err
		}
		for _, n := range names {
			out = append(out, SerialPort{Name: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

type serialConn struct {
	serial.Port
	info    Info
	xonxoff bool
	mu      sync.Mutex
	cond    *sync.Cond
	stopped bool
	closed  bool
}

func openSerial(o *Options) (Conn, error) {
	s := o.Session.Serial
	if s.Device == "" {
		return nil, errors.New("no serial port selected")
	}
	mode := &serial.Mode{BaudRate: s.Baud, DataBits: s.DataBits, InitialStatusBits: &serial.ModemOutputBits{DTR: !s.NoDTR, RTS: !s.NoRTS}}
	if mode.BaudRate == 0 {
		mode.BaudRate = 9600
	}
	if mode.DataBits == 0 {
		mode.DataBits = 8
	}
	switch s.Parity {
	case "", "none":
		mode.Parity = serial.NoParity
	case "odd":
		mode.Parity = serial.OddParity
	case "even":
		mode.Parity = serial.EvenParity
	case "mark":
		mode.Parity = serial.MarkParity
	case "space":
		mode.Parity = serial.SpaceParity
	default:
		return nil, fmt.Errorf("unknown parity %q", s.Parity)
	}
	switch s.StopBits {
	case "", "1":
		mode.StopBits = serial.OneStopBit
	case "1.5":
		mode.StopBits = serial.OnePointFiveStopBits
	case "2":
		mode.StopBits = serial.TwoStopBits
	default:
		return nil, fmt.Errorf("unknown stop bits %q", s.StopBits)
	}
	p, err := serial.Open(s.Device, mode)
	if e := (*serial.PortError)(nil); errors.As(err, &e) && e.Code() == serial.InvalidSerialPort {
		// A virtual line, such as the console of a virtual machine, can be without
		// the wires that say who is ready.
		mode.InitialStatusBits = nil
		if v, again := serial.Open(s.Device, mode); again == nil {
			p, err = v, nil
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.Device, err)
	}
	parity := map[string]string{"": "N", "none": "N", "odd": "O", "even": "E", "mark": "M", "space": "S"}[s.Parity]
	stop := s.StopBits
	if stop == "" {
		stop = "1"
	}
	c := &serialConn{Port: p, xonxoff: s.Flow == "xonxoff", info: Info{
		Protocol: "serial", Remote: fmt.Sprintf("%s %d %d%s%s", s.Device, mode.BaudRate, mode.DataBits, parity, stop),
	}}
	c.cond = sync.NewCond(&c.mu)
	return c, nil
}

func (c *serialConn) Info() Info            { return c.info }
func (c *serialConn) Resize(int, int) error { return nil }
func (c *serialConn) SendBreak() error      { return c.Port.Break(300 * time.Millisecond) }

func (c *serialConn) Read(p []byte) (int, error) {
	for {
		n, err := c.Port.Read(p)
		if err != nil {
			return n, err
		}
		if c.xonxoff {
			n = c.filterFlow(p[:n])
		}
		if n > 0 {
			return n, nil
		}
		c.mu.Lock()
		closed := c.closed
		c.mu.Unlock()
		if closed {
			return 0, errors.New("port closed")
		}
	}
}

func (c *serialConn) filterFlow(p []byte) int {
	n := 0
	for _, b := range p {
		if b == 0x11 || b == 0x13 {
			c.mu.Lock()
			c.stopped = b == 0x13
			c.cond.Broadcast()
			c.mu.Unlock()
			continue
		}
		p[n] = b
		n++
	}
	return n
}

func (c *serialConn) Write(p []byte) (int, error) {
	if !c.xonxoff {
		return c.Port.Write(p)
	}
	total := 0
	for len(p) > 0 {
		c.mu.Lock()
		for c.stopped && !c.closed {
			c.cond.Wait()
		}
		closed := c.closed
		c.mu.Unlock()
		if closed {
			return total, errors.New("port closed")
		}
		n, err := c.Port.Write(p[:min(len(p), 16)])
		total += n
		if err != nil {
			return total, err
		}
		p = p[n:]
	}
	return total, nil
}

func (c *serialConn) Close() error {
	c.mu.Lock()
	c.closed = true
	c.cond.Broadcast()
	c.mu.Unlock()
	return c.Port.Close()
}
