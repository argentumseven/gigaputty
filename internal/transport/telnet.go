package transport

import (
	"bufio"
	"bytes"
	"context"
	"net"
	"sync"

	"github.com/argentumseven/gigaputty/internal/model"
)

const (
	tnSE, tnNOP, tnBRK, tnSB     = 240, 241, 243, 250
	tnWILL, tnWONT, tnDO, tnDONT = 251, 252, 253, 254
	tnIAC                        = 255
	optBinary, optEcho, optSGA   = 0, 1, 3
	optTTYPE, optNAWS, optSpeed  = 24, 31, 32
	optEnviron                   = 39
	envIs, envVar, envValue      = 0, 0, 1
	ttypeIs, ttypeSend           = 0, 1
)

type telnetConn struct {
	net.Conn
	r     *bufio.Reader
	info  Info
	term  string
	user  string
	wmu   sync.Mutex
	mu    sync.Mutex
	local map[byte]bool // options we enabled (WILL)
	peer  map[byte]bool // options the server enabled (WILL)
	asked map[[2]byte]bool
	cols  int
	rows  int
	crNul bool
}

func openTelnet(ctx context.Context, o *Options) (Conn, error) {
	nc, err := dialTCP(ctx, o)
	if err != nil {
		return nil, err
	}
	info := Info{Protocol: o.Session.Protocol, Remote: sessionAddr(o.Session), Peer: nc.RemoteAddr().String(), Local: nc.LocalAddr().String()}
	if o.Session.Protocol == model.ProtoTelnetS {
		tc, err := tlsClient(ctx, o, nc)
		if err != nil {
			return nil, err
		}
		cs := tc.ConnectionState()
		info.Encrypted = true
		info.ServerVersion = tlsVersion(cs.Version)
		info.CipherIn = tlsSuite(cs.CipherSuite)
		info.CipherOut = info.CipherIn
		nc = tc
	}
	c := &telnetConn{
		Conn: nc, r: bufio.NewReaderSize(nc, 32<<10), info: info, term: o.termType(), user: o.Session.Username,
		local: map[byte]bool{}, peer: map[byte]bool{}, asked: map[[2]byte]bool{}, cols: o.Cols, rows: o.Rows,
	}
	if !o.Session.Telnet.Passive {
		for _, r := range [][2]byte{{tnWILL, optNAWS}, {tnWILL, optTTYPE}, {tnWILL, optSpeed}, {tnWILL, optEnviron}, {tnDO, optEcho}, {tnWILL, optSGA}, {tnDO, optSGA}} {
			c.asked[r] = true
			c.send(tnIAC, r[0], r[1])
		}
	}
	return c, nil
}

func (c *telnetConn) send(b ...byte) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.Conn.Write(b)
	return err
}

// RemoteEcho reports whether the server echoes input.
func (c *telnetConn) RemoteEcho() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.peer[optEcho]
}

func (c *telnetConn) Info() Info       { return c.info }
func (c *telnetConn) NoOp() error      { return c.send(tnIAC, tnNOP) }
func (c *telnetConn) SendBreak() error { return c.send(tnIAC, tnBRK) }

func (c *telnetConn) Resize(cols, rows int) error {
	c.mu.Lock()
	c.cols, c.rows = cols, rows
	on := c.local[optNAWS]
	c.mu.Unlock()
	if on {
		return c.sendSize()
	}
	return nil
}

func (c *telnetConn) sendSize() error {
	c.mu.Lock()
	b := []byte{byte(c.cols >> 8), byte(c.cols), byte(c.rows >> 8), byte(c.rows)}
	c.mu.Unlock()
	return c.sub(optNAWS, b)
}

func (c *telnetConn) sub(opt byte, data []byte) error {
	msg := append([]byte{tnIAC, tnSB, opt}, bytes.ReplaceAll(data, []byte{tnIAC}, []byte{tnIAC, tnIAC})...)
	return c.send(append(msg, tnIAC, tnSE)...)
}

func (c *telnetConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	binary := c.local[optBinary]
	c.mu.Unlock()
	out := make([]byte, 0, len(p)+8)
	for i, b := range p {
		out = append(out, b)
		switch {
		case b == tnIAC:
			out = append(out, tnIAC)
		case b == '\r' && !binary && (i+1 == len(p) || p[i+1] != '\n'):
			out = append(out, 0)
		}
	}
	if err := c.send(out...); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *telnetConn) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		if n > 0 && c.r.Buffered() == 0 {
			break
		}
		b, err := c.r.ReadByte()
		if err != nil {
			if n > 0 {
				return n, nil
			}
			return 0, err
		}
		if b == tnIAC {
			lit, err := c.command()
			if err != nil {
				return n, err
			}
			if !lit {
				continue
			}
		} else if b == 0 && c.crNul {
			c.crNul = false
			continue
		}
		c.crNul = b == '\r'
		p[n] = b
		n++
	}
	return n, nil
}

// command handles the bytes after an IAC. It reports true for an escaped 0xff.
func (c *telnetConn) command() (bool, error) {
	cmd, err := c.r.ReadByte()
	if err != nil {
		return false, err
	}
	switch cmd {
	case tnIAC:
		return true, nil
	case tnWILL, tnWONT, tnDO, tnDONT:
		opt, err := c.r.ReadByte()
		if err != nil {
			return false, err
		}
		return false, c.negotiate(cmd, opt)
	case tnSB:
		var data []byte
		for {
			b, err := c.r.ReadByte()
			if err != nil {
				return false, err
			}
			if b == tnIAC {
				if b, err = c.r.ReadByte(); err != nil {
					return false, err
				}
				if b == tnSE {
					break
				}
			}
			if len(data) < 4096 {
				data = append(data, b)
			}
		}
		return false, c.subnegotiate(data)
	}
	return false, nil
}

func (c *telnetConn) negotiate(cmd, opt byte) error {
	c.mu.Lock()
	reply := byte(0)
	started := false
	switch cmd {
	case tnDO:
		ok := opt == optNAWS || opt == optTTYPE || opt == optSpeed || opt == optEnviron || opt == optSGA || opt == optBinary
		switch {
		case !ok:
			reply = tnWONT
		case !c.local[opt]:
			c.local[opt], started = true, true
			if !c.asked[[2]byte{tnWILL, opt}] {
				reply = tnWILL
			}
		}
	case tnDONT:
		if c.local[opt] {
			c.local[opt] = false
			reply = tnWONT
		}
	case tnWILL:
		ok := opt == optEcho || opt == optSGA || opt == optBinary
		switch {
		case !ok:
			reply = tnDONT
		case !c.peer[opt]:
			c.peer[opt] = true
			if !c.asked[[2]byte{tnDO, opt}] {
				reply = tnDO
			}
		}
	case tnWONT:
		if c.peer[opt] {
			c.peer[opt] = false
			reply = tnDONT
		}
	}
	// An answered request must not suppress the reply to a later one.
	delete(c.asked, [2]byte{map[byte]byte{tnDO: tnWILL, tnDONT: tnWILL, tnWILL: tnDO, tnWONT: tnDO}[cmd], opt})
	c.mu.Unlock()
	if reply != 0 {
		if err := c.send(tnIAC, reply, opt); err != nil {
			return err
		}
	}
	if started && opt == optNAWS {
		return c.sendSize()
	}
	return nil
}

func (c *telnetConn) subnegotiate(d []byte) error {
	if len(d) < 2 || d[1] != ttypeSend {
		return nil
	}
	switch d[0] {
	case optTTYPE:
		return c.sub(optTTYPE, append([]byte{ttypeIs}, c.term...))
	case optSpeed:
		return c.sub(optSpeed, append([]byte{ttypeIs}, "38400,38400"...))
	case optEnviron:
		msg := []byte{envIs}
		if c.user != "" {
			msg = append(append(append(append(msg, envVar), "USER"...), envValue), c.user...)
		}
		return c.sub(optEnviron, msg)
	}
	return nil
}
