package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// ErrSSH1Only means that the server needs protocol version 1 and the user agreed to use it.
var errUseSSH1 = errors.New("server only supports SSH-1")

// SmallGroups stands for Diffie-Hellman groups of less than 2048 bits, which
// have no name of their own.
const SmallGroups = "diffie-hellman groups below 2048 bits"

// SSHClient is an authenticated SSH-2 connection.
type SSHClient struct {
	*ssh.Client
	Forwards *ForwardManager
	info     Info
	route    *route // with the jump hosts, if there are any
}

// Info returns the negotiated parameters.
func (c *SSHClient) Info() Info { return c.info }

// Close stops all forwards and disconnects.
func (c *SSHClient) Close() error {
	// Remote listener Close waits for a reply. Interrupt the transport
	// first, including any outstanding forwarding requests.
	err := c.Client.Close()
	c.Forwards.StopAll()
	if c.route != nil {
		c.route.Close()
	}
	return err
}

// Run executes a command and returns its combined output.
func (c *SSHClient) Run(cmd string, stdin io.Reader) (string, error) {
	s, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer s.Close()
	s.Stdin = stdin
	out, err := s.CombinedOutput(cmd)
	return string(out), err
}

// DialSSH opens a connection without a shell.
func DialSSH(ctx context.Context, o *Options) (*SSHClient, error) {
	r, err := buildDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	c, err := dialSSH(ctx, o, r.dial)
	if err != nil {
		r.Close()
		return nil, err
	}
	if len(r.hops) > 0 {
		c.route = r
		go func() { // also when the server ends the connection
			c.Wait()
			r.Close()
		}()
	}
	return c, nil
}

func dialSSH(ctx context.Context, o *Options, dial dialFunc) (*SSHClient, error) {
	s := o.Session
	if s.Host == "" {
		return nil, errors.New("no host name configured")
	}
	addr := sessionAddr(s)
	preset := s.SSH.Algorithms
	if preset == "" && o.Settings != nil {
		preset = o.Settings.Algorithms
	}
	set := algorithmSet(preset, s.SSH.Custom)
	smallGroups := preset == "legacy"
	strict := preset == "modern" || preset == "custom" // the choice is final, nobody is asked
	if o.StrongOnly {
		preset, set, smallGroups, strict = "modern", withoutWeak(set), false, true
	}
	if !strict {
		set = join(set, named(s.SSH.Allow, set))
		smallGroups = smallGroups || slices.Contains(s.SSH.Allow, SmallGroups)
	}
	maintenance := o.Maintenance && !o.StrongOnly && preset == "modern" && s.Protocol == model.ProtoSSH && s.Proxy.Kind == "" && len(s.SSH.Jump) == 0
	auth := &authenticator{o: o, ctx: ctx, strong: preset == "modern"}
	defer auth.close()
	keys := &keyAnswers{Prompter: o.Prompter}
	for try := range 8 {
		client, err := connectSSH(ctx, o, dial, addr, preset, set, smallGroups, auth, keys)
		if err == nil {
			return client, nil
		}
		if ctx.Err() != nil || errors.Is(err, ErrCanceled) {
			return nil, ErrCanceled
		}
		if left, ok := errors.AsType[hungUp](err); ok {
			// Somebody answered in this very attempt, so it does not go on forever.
			if err = left.error; try < 7 {
				o.Prompter.Status("The server hung up meanwhile. Connecting to " + addr + " again")
				continue
			}
		}
		q := WeakQuestion{Host: addr}
		var neg *ssh.AlgorithmNegotiationError
		var ver *ssh.UnsupportedVersionError
		var allow func()
		switch {
		case errors.As(err, &ver):
			if o.SSH1Policy != nil {
				if deny := o.SSH1Policy(); deny != nil {
					return nil, deny
				}
			}
			if strict {
				return nil, Failure{addr + " only speaks SSH-1, and this session is set to use strong encryption only.", err}
			}
			q.What, q.Offered = "SSH protocol version 1", []string{printable(ver.Version, 80)}
			if d, perr := o.Prompter.Weak(ctx, q); perr != nil || d == Reject {
				return nil, err
			}
			return nil, errUseSSH1
		case errors.As(err, &neg):
			// Only what this server needs is allowed, and the best of that.
			more := lacking(neg.Peer, set)
			if q.Offered = slices.Concat(more.KeyExchanges, more.Ciphers, more.MACs, more.HostKeys); len(q.Offered) == 0 {
				return nil, err
			}
			if maintenance {
				// No credentials are sent until the server proves possession
				// of a trusted key in the regular host-key callback.
				_, known, revoked, lookupErr := o.Hosts.lookup(addr, nil)
				if lookupErr != nil {
					return nil, lookupErr
				}
				if revoked || len(known) == 0 {
					return nil, errors.New("SSH maintenance requires a previously verified host key for " + addr)
				}
			} else if strict {
				return nil, Failure{fmt.Sprintf("%s only offers obsolete encryption (%s), and this session is set to use strong encryption only.", addr, strings.Join(q.Offered, ", ")), err}
			}
			q.What = "obsolete encryption"
			allow = func() { set = join(set, more) }
		case strings.Contains(errText(err), "gex p is out of range") && !smallGroups && !strict:
			q.What, q.Offered = "key exchange", []string{SmallGroups}
			allow = func() { smallGroups = true }
		default:
			return nil, err
		}
		q.CanSave = !maintenance && keeps(s) && o.Allowed != nil
		d, perr := o.Prompter.Weak(ctx, q)
		if perr != nil {
			return nil, perr
		}
		if d == Reject || maintenance && d != Once {
			return nil, err
		}
		maintenance = false
		if d == Always && q.CanSave {
			o.Allowed(s, q.Offered)
		}
		allow()
	}
	return nil, errors.New("the server and this program cannot agree on encryption")
}

func connectSSH(ctx context.Context, o *Options, dial dialFunc, addr, preset string, set model.AlgorithmSet, smallGroups bool, auth *authenticator, keys *keyAnswers) (*SSHClient, error) {
	raw, err := reach(ctx, o, dial, addr)
	if err != nil {
		return nil, err
	}
	nc := &greeting{Conn: raw}
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()

	info := Info{Protocol: "ssh", Remote: addr, Peer: nc.RemoteAddr().String(), Encrypted: true}
	if o.Session.SSH.Algorithms != "custom" {
		set.HostKeys = o.Hosts.preferKnown(o.Settings, addr, set.HostKeys)
	}
	stage := beforeSignIn
	trust := *o
	trust.Prompter, keys.asked = keys, false
	cfg := &ssh.ClientConfig{
		User:              o.Session.Username,
		UserCallback:      auth.user,
		AuthCallback:      auth.next,
		HostKeyAlgorithms: set.HostKeys,
		ClientVersion:     "SSH-2.0-GigaPuTTY",
		BannerCallback: func(msg string) error {
			info.Banner += msg
			return nil
		},
	}
	cfg.KeyExchanges, cfg.Ciphers, cfg.MACs = set.KeyExchanges, set.Ciphers, set.MACs
	if smallGroups {
		cfg.GexMinBits = ssh.GexLegacyMinBits
	}
	// Bound the handshake, but not the time the user needs to answer prompts.
	timer := time.AfterFunc(o.handshakeTimeout(), func() { nc.Close() })
	auth.network = timer
	cfg.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
		if stage == duringSignIn { // rekey: x/crypto calls back again, the key was checked already
			if info.HostKeySHA256 != fingerprintSHA256(key.Marshal()) {
				return errors.New("the server changed its host key while connected")
			}
			return nil
		}
		defer auth.interacting()()
		if err := o.Hosts.checkIdentity(ctx, &trust, addr, key, &info.SSHHost); err != nil {
			return err
		}
		stage = duringSignIn
		info.HostKeySHA256 = fingerprintSHA256(key.Marshal())
		o.Prompter.Status("Signing in to " + addr)
		return nil
	}
	auth.begin()
	conn, chans, reqs, err := ssh.NewClientConn(nc, addr, cfg)
	timedOut := !timer.Stop()
	auth.network = nil
	if timedOut || ctx.Err() != nil {
		nc.Close()
		if ctx.Err() != nil {
			return nil, ErrCanceled
		}
		err = errSilent
	}
	if err != nil {
		nc.Close()
		if auth.canceled || errors.Is(err, ErrCanceled) {
			return nil, ErrCanceled
		}
		err = explain(err, addr, stage, o.Session.Username, nc.line(), auth.allowed)
		if keys.asked && stage == duringSignIn && auth.allowed == nil {
			return nil, hungUp{err} // before it has heard who signs in
		}
		return nil, err
	}
	auth.succeeded()
	client := &SSHClient{Client: ssh.NewClient(conn, chans, reqs)}
	client.Forwards = newForwardManager(client.Client)
	info.ServerVersion = string(conn.ServerVersion())
	if la := nc.LocalAddr(); la != nil {
		info.Local = la.String()
	}
	if m, ok := conn.(ssh.AlgorithmsConnMetadata); ok {
		a := m.Algorithms()
		info.KeyExchange, info.HostKeyAlgo = a.KeyExchange, a.HostKey
		info.CipherIn, info.CipherOut = a.Read.Cipher, a.Write.Cipher
		info.MACIn, info.MACOut = a.Read.MAC, a.Write.MAC
		info.Weak = weakAlgorithms(a)
		info.PostQuantum = isPQ(a.KeyExchange)
	}
	client.info = info
	return client, nil
}

// SSHConn is a shell on an SSH-2 connection.
type SSHConn struct {
	Client *SSHClient
	ch     ssh.Channel
	exit   atomic.Int32
	over   chan struct{} // closed when the server has closed the channel
	once   sync.Once
	missed atomic.Int32
}

func openSSH(ctx context.Context, o *Options) (Conn, error) {
	client, err := DialSSH(ctx, o)
	if errors.Is(err, errUseSSH1) {
		return openSSH1(ctx, o)
	}
	if err != nil {
		return nil, err
	}
	// Authentication has completed but the session channel, PTY, shell and
	// initial remote listeners all still require network round trips.
	interrupt := func() { client.Client.Close() }
	stop := context.AfterFunc(ctx, interrupt)
	timer := time.AfterFunc(o.handshakeTimeout(), interrupt)
	c, err := openShell(client, o)
	if err == nil {
		for _, f := range o.Session.SSH.Forwards {
			if !f.Manual {
				if err := client.Forwards.Start(f); err != nil {
					o.Prompter.Status(fmt.Sprintf("SSH tunnel %s: %v", describeForward(f), err))
				}
			}
		}
	}
	if !timer.Stop() {
		err = errSilent
	}
	if !stop() || ctx.Err() != nil {
		err = ErrCanceled
	}
	if err != nil {
		client.Close()
		return nil, err
	}
	return c, nil
}

func openShell(client *SSHClient, o *Options) (*SSHConn, error) {
	s := o.Session.SSH
	ch, reqs, err := client.OpenChannel("session", nil)
	if err != nil {
		return nil, err
	}
	c := &SSHConn{Client: client, ch: ch, over: make(chan struct{})}
	c.exit.Store(-1)
	go func() {
		defer close(c.over)
		for r := range reqs {
			if r.Type == "exit-status" && len(r.Payload) >= 4 {
				c.exit.Store(int32(binary.BigEndian.Uint32(r.Payload) & math.MaxInt32))
			}
			if r.WantReply {
				r.Reply(false, nil)
			}
		}
	}()
	if s.ForwardAgent {
		if conn, err := dialAgent(); err != nil {
			o.Prompter.Status("Agent forwarding: " + err.Error())
		} else {
			conn.Close()
			if err := forwardAgent(client.Client); err == nil {
				ch.SendRequest("auth-agent-req@openssh.com", false, nil)
			}
		}
	}
	if s.ForwardX11 {
		if err := requestX11(client.Client, ch, s.X11Display); err != nil {
			o.Prompter.Status("X11 forwarding: " + err.Error())
		}
	}
	for _, kv := range s.Env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			ch.SendRequest("env", false, ssh.Marshal(struct{ Name, Value string }{k, v}))
		}
	}
	if !s.NoPTY {
		modes := []byte{}
		for _, m := range []struct {
			op byte
			v  uint32
		}{{53, 1}, {128, 38400}, {129, 38400}} { // ECHO, input speed, output speed
			modes = binary.BigEndian.AppendUint32(append(modes, m.op), m.v)
		}
		erase := uint32(0x7f)
		bs := o.Session.Terminal.Backspace
		if bs == "" && o.Settings != nil {
			bs = o.Settings.Terminal.Backspace
		}
		if bs == "bs" {
			erase = 8
		}
		modes = binary.BigEndian.AppendUint32(append(modes, 3), erase) // VERASE
		modes = append(modes, 0)
		ok, err := ch.SendRequest("pty-req", true, ssh.Marshal(struct {
			Term                   string
			Cols, Rows, Width, Hgt uint32
			Modes                  string
		}{o.termType(), uint32(o.Cols), uint32(o.Rows), 0, 0, string(modes)}))
		if err != nil {
			return nil, err
		}
		if !ok {
			o.Prompter.Status("The server refused to allocate a terminal")
		}
	}
	kind, payload := "shell", []byte(nil)
	if s.Command != "" {
		kind, payload = "exec", ssh.Marshal(struct{ Command string }{s.Command})
	}
	ok, err := ch.SendRequest(kind, true, payload)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("the server refused to start a %s", map[string]string{"shell": "shell", "exec": "command"}[kind])
	}
	if s.NoPTY {
		c.mergeStderr()
	}
	return c, nil
}

func (c *SSHConn) mergeStderr() {
	pr, pw := io.Pipe()
	var wg sync.WaitGroup
	for _, r := range []io.Reader{c.ch, c.ch.Stderr()} {
		wg.Add(1)
		go func() { defer wg.Done(); io.Copy(pw, r) }()
	}
	go func() { wg.Wait(); pw.Close() }()
	c.ch = mergedChannel{c.ch, pr}
}

type mergedChannel struct {
	ssh.Channel
	r io.Reader
}

func (m mergedChannel) Read(b []byte) (int, error) { return m.r.Read(b) }

// Read waits a moment at the end of the output, because the exit code comes after
// it. Without the code a shell that has ended looks like a lost connection.
func (c *SSHConn) Read(b []byte) (int, error) {
	n, err := c.ch.Read(b)
	if err == io.EOF {
		select {
		case <-c.over:
		case <-time.After(2 * time.Second):
		}
	}
	return n, err
}

func (c *SSHConn) Write(b []byte) (int, error) { return c.ch.Write(b) }
func (c *SSHConn) Info() Info                  { return c.Client.info }

// ExitStatus is the remote exit code, or -1 when unknown.
func (c *SSHConn) ExitStatus() int { return int(c.exit.Load()) }

func (c *SSHConn) Resize(cols, rows int) error {
	_, err := c.ch.SendRequest("window-change", false, ssh.Marshal(struct{ Cols, Rows, W, H uint32 }{uint32(cols), uint32(rows), 0, 0}))
	return err
}

func (c *SSHConn) SendBreak() error {
	ok, err := c.ch.SendRequest("break", true, ssh.Marshal(struct{ Ms uint32 }{500}))
	if err == nil && !ok {
		err = errors.New("the server does not support break")
	}
	return err
}

// NoOp sends a keepalive and drops the connection after three unanswered ones.
func (c *SSHConn) NoOp() error {
	if c.missed.Add(1) > 3 {
		c.Close()
		return errors.New("the server stopped responding")
	}
	go func() {
		if _, _, err := c.Client.SendRequest("keepalive@openssh.com", true, nil); err == nil {
			c.missed.Store(0)
		}
	}()
	return nil
}

func (c *SSHConn) Close() (err error) {
	c.once.Do(func() {
		err = c.Client.Close() // interrupts channel writes as well as reads
	})
	return err
}

func forwardAgent(client *ssh.Client) error {
	chans := client.HandleChannelOpen("auth-agent@openssh.com")
	if chans == nil {
		return errors.New("agent forwarding is already active")
	}
	go func() {
		for nch := range chans {
			local, err := dialAgent()
			if err != nil {
				nch.Reject(ssh.ConnectionFailed, "agent not available")
				continue
			}
			ch, reqs, err := nch.Accept()
			if err != nil {
				local.Close()
				continue
			}
			go ssh.DiscardRequests(reqs)
			go pipe(ch, local)
		}
	}()
	return nil
}

func pipe(a, b io.ReadWriteCloser) { countedPipe(a, b, nil, nil) }

type counter struct {
	io.Writer
	n *atomic.Int64
}

func (c counter) Write(b []byte) (int, error) {
	n, err := c.Writer.Write(b)
	c.n.Add(int64(n))
	return n, err
}

// countedPipe adds the bytes to the counters as they pass.
func countedPipe(a, b io.ReadWriteCloser, toB, toA *atomic.Int64) {
	var wg sync.WaitGroup
	wg.Add(2)
	cp := func(dst, src io.ReadWriteCloser, n *atomic.Int64) {
		defer wg.Done()
		if n == nil {
			io.Copy(dst, src)
		} else {
			io.Copy(counter{dst, n}, src)
		}
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			cw.CloseWrite()
		} else {
			dst.Close()
		}
	}
	go cp(b, a, toB)
	go cp(a, b, toA)
	wg.Wait()
	a.Close()
	b.Close()
}
