package transport

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

type dialFunc func(ctx context.Context, addr string) (net.Conn, error)

func directDial(ctx context.Context, addr string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "tcp", addr)
}

// route is the way to a server. It owns the connections to the jump hosts, so
// that one attempt that fails does not end them for the next. Whoever has it
// closes it, after what was dialed with it.
type route struct {
	dial dialFunc
	hops []*SSHClient
	once sync.Once
}

func (r *route) Close() {
	r.once.Do(func() {
		for _, c := range slices.Backward(r.hops) {
			c.Close()
		}
	})
}

// buildDialer chains the proxy and all jump hosts of a session.
func buildDialer(ctx context.Context, o *Options) (*route, error) {
	d := dialFunc(directDial)
	via := o.Session
	if j := o.Session.SSH.Jump; via.Proxy.Kind == "" && len(j) > 0 && strings.TrimSpace(j[0]) != "" {
		via = o.resolveJump(strings.TrimSpace(j[0])) // the way to the first jump host is its own
	}
	if p := via.Proxy; p.Kind != "" {
		if p.Username != "" && (p.Kind == "http" || p.Kind == "socks5") && o.ClearPassword != nil {
			if err := o.ClearPassword(); err != nil {
				return nil, Failure{fmt.Sprintf("The proxy %s would get the password without encryption: %s. Use a proxy of the kind HTTPS.", p.Host, strings.TrimSuffix(err.Error(), ".")), err}
			}
		}
		secure := func(c net.Conn) (net.Conn, error) { return secureProxy(ctx, o, p, c) }
		pw, known := o.Secrets.Get(ProxyKey(via))
		if known || p.Username == "" || p.Kind == "socks4" {
			d = proxyDialer(p, pw, d, secure)
		} else {
			pw, save, err := o.Prompter.Secret(ctx, SecretQuestion{Title: "Sign in to the proxy " + p.Host, Prompt: "Password for " + p.Username, CanSave: true})
			if err != nil {
				return nil, err
			}
			through := proxyDialer(p, pw, d, secure)
			d = func(ctx context.Context, addr string) (net.Conn, error) {
				c, err := through(ctx, addr)
				if err == nil && save {
					if err := o.Secrets.Set(ProxyKey(via), pw); err != nil {
						c.Close()
						return nil, err
					}
				} else if err == nil {
					o.Secrets.Remember(ProxyKey(via), pw)
				}
				return c, err
			}
		}
	}
	r := &route{}
	done := false
	defer func() {
		if !done {
			r.Close()
		}
	}()
	for _, ref := range o.Session.SSH.Jump {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			continue
		}
		hop := o.resolveJump(ref)
		if hop.ID != "" && hop.ID == o.Session.ID {
			return nil, errors.New("a session cannot be its own jump host")
		}
		h := *hop
		h.SSH.Jump = nil // hops are listed explicitly
		h.Proxy = model.ProxyOptions{}
		ho := *o
		ho.Session, ho.Signers = &h, nil
		if o.Prepare != nil {
			if err := o.Prepare(ctx, &ho); err != nil {
				return nil, err
			}
		}
		client, err := dialSSH(ctx, &ho, d)
		if err != nil {
			return nil, fmt.Errorf("jump host %s: %w", ref, err)
		}
		r.hops = append(r.hops, client)
		d = func(ctx context.Context, addr string) (net.Conn, error) { return client.DialContext(ctx, "tcp", addr) }
	}
	r.dial, done = d, true
	return r, nil
}

// routedConn closes the jump hosts together with the only tunnel through them.
type routedConn struct {
	net.Conn
	route *route
}

func (c *routedConn) Close() error {
	err := c.Conn.Close()
	c.route.Close()
	return err
}

func (o *Options) resolveJump(ref string) *model.Session {
	if o.Lookup != nil {
		if s := o.Lookup(ref); s != nil {
			return s
		}
	}
	s := &model.Session{ID: "jump:" + ref, Name: ref, Protocol: model.ProtoSSH, Username: o.Session.Username}
	if i := strings.LastIndex(ref, "@"); i >= 0 {
		s.Username, ref = ref[:i], ref[i+1:]
	}
	s.Host = ref
	if h, p, err := net.SplitHostPort(ref); err == nil {
		s.Host = h
		s.Port, _ = strconv.Atoi(p)
	}
	return s
}

func proxyPort(p model.ProxyOptions) int {
	switch {
	case p.Port != 0:
		return p.Port
	case p.Kind == "http":
		return 8080
	case p.Kind == "https":
		return 443
	}
	return 1080
}

// secureProxy encrypts the way to a proxy. Its certificate is checked like the
// one of a server, and nothing obsolete is used.
func secureProxy(ctx context.Context, o *Options, p model.ProxyOptions, c net.Conn) (net.Conn, error) {
	to := *o
	to.Session = &model.Session{Protocol: model.ProtoRaw, Host: p.Host, Port: proxyPort(p)}
	to.Prepare, to.Signers = nil, nil
	c.SetDeadline(time.Time{}) // somebody may have to look at the certificate
	s, err := TLSClient(ctx, &to, c)
	if err != nil {
		return nil, err
	}
	s.SetDeadline(time.Now().Add(o.handshakeTimeout()))
	return s, nil
}

func proxyDialer(p model.ProxyOptions, password string, base dialFunc, secure func(net.Conn) (net.Conn, error)) dialFunc {
	return func(ctx context.Context, addr string) (net.Conn, error) {
		c, err := base(ctx, net.JoinHostPort(p.Host, strconv.Itoa(proxyPort(p))))
		if err != nil {
			return nil, fmt.Errorf("proxy: %w", err)
		}
		if dl, ok := ctx.Deadline(); ok {
			c.SetDeadline(dl)
		}
		out := c
		switch p.Kind {
		case "socks5":
			err = socks5Connect(c, addr, p.Username, password)
		case "socks4":
			err = socks4Connect(c, addr, p.Username)
		case "http":
			out, err = httpConnect(c, addr, p.Username, password)
		case "https":
			if out, err = secure(c); err == nil {
				out, err = httpConnect(out, addr, p.Username, password)
			}
		default:
			err = fmt.Errorf("unknown proxy type %q", p.Kind)
		}
		if err != nil {
			c.Close()
			if errors.Is(err, ErrCanceled) {
				return nil, err
			}
			return nil, fmt.Errorf("proxy: %w", err)
		}
		c.SetDeadline(time.Time{})
		return out, nil
	}
}

func splitAddr(addr string) (string, uint16, error) {
	h, p, err := net.SplitHostPort(addr)
	if err != nil {
		return "", 0, err
	}
	n, err := strconv.ParseUint(p, 10, 16)
	return h, uint16(n), err
}

func socks5Connect(c net.Conn, addr, user, pass string) error {
	host, port, err := splitAddr(addr)
	if err != nil {
		return err
	}
	if len(host) > 255 || len(user) > 255 || len(pass) > 255 {
		return errors.New("name too long for SOCKS")
	}
	methods := []byte{5, 1, 0}
	if user != "" {
		methods = []byte{5, 2, 0, 2}
	}
	if _, err := c.Write(methods); err != nil {
		return err
	}
	var r [4]byte
	if _, err := io.ReadFull(c, r[:2]); err != nil {
		return err
	}
	switch r[1] {
	case 0:
	case 2:
		msg := append([]byte{1, byte(len(user))}, user...)
		msg = append(append(msg, byte(len(pass))), pass...)
		if _, err := c.Write(msg); err != nil {
			return err
		}
		if _, err := io.ReadFull(c, r[:2]); err != nil {
			return err
		}
		if r[1] != 0 {
			return errors.New("SOCKS login rejected")
		}
	default:
		return errors.New("SOCKS server wants an unsupported login method")
	}
	req := []byte{5, 1, 0}
	if ip := net.ParseIP(host); ip == nil {
		req = append(append(req, 3, byte(len(host))), host...)
	} else if v4 := ip.To4(); v4 != nil {
		req = append(append(req, 1), v4...)
	} else {
		req = append(append(req, 4), ip.To16()...)
	}
	if _, err := c.Write(binary.BigEndian.AppendUint16(req, port)); err != nil {
		return err
	}
	if _, err := io.ReadFull(c, r[:4]); err != nil {
		return err
	}
	if r[1] != 0 {
		reasons := []string{"", "general failure", "not allowed", "network unreachable", "host unreachable", "connection refused", "TTL expired", "command not supported", "address type not supported"}
		if int(r[1]) < len(reasons) {
			return errors.New(reasons[r[1]])
		}
		return fmt.Errorf("SOCKS error %d", r[1])
	}
	n := 0
	switch r[3] {
	case 1:
		n = 4
	case 4:
		n = 16
	case 3:
		if _, err := io.ReadFull(c, r[:1]); err != nil {
			return err
		}
		n = int(r[0])
	}
	_, err = io.CopyN(io.Discard, c, int64(n+2))
	return err
}

func socks4Connect(c net.Conn, addr, user string) error {
	host, port, err := splitAddr(addr)
	if err != nil {
		return err
	}
	req := binary.BigEndian.AppendUint16([]byte{4, 1}, port)
	ip := net.ParseIP(host).To4()
	if ip == nil {
		req = append(req, 0, 0, 0, 1) // SOCKS4a: name follows
	} else {
		req = append(req, ip...)
	}
	req = append(append(req, user...), 0)
	if ip == nil {
		req = append(append(req, host...), 0)
	}
	if _, err := c.Write(req); err != nil {
		return err
	}
	var r [8]byte
	if _, err := io.ReadFull(c, r[:]); err != nil {
		return err
	}
	if r[1] != 0x5a {
		return fmt.Errorf("SOCKS4 request rejected (0x%02x)", r[1])
	}
	return nil
}

type bufferedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *bufferedConn) Read(b []byte) (int, error) { return c.r.Read(b) }

func httpConnect(c net.Conn, addr, user, pass string) (net.Conn, error) {
	req := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if user != "" {
		req += "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)) + "\r\n"
	}
	if _, err := io.WriteString(c, req+"\r\n"); err != nil {
		return nil, err
	}
	br := bufio.NewReader(c)
	resp, err := http.ReadResponse(br, &http.Request{Method: "CONNECT"})
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return nil, errors.New(resp.Status)
	}
	return &bufferedConn{Conn: c, r: br}, nil
}
