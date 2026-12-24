package transport

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
	"github.com/argentumseven/gigaputty/internal/xssh/agent"
)

// ErrSSH1Only means that the server needs protocol version 1 and the user agreed to use it.
var errUseSSH1 = errors.New("server only supports SSH-1")

// SSHClient is an authenticated SSH-2 connection.
type SSHClient struct {
	*ssh.Client
	Forwards *ForwardManager
	info     Info
}

// Info returns the negotiated parameters.
func (c *SSHClient) Info() Info { return c.info }

// Close stops all forwards and disconnects.
func (c *SSHClient) Close() error {
	c.Forwards.StopAll()
	return c.Client.Close()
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
	d, err := buildDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	return dialSSH(ctx, o, d)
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
	auth := &authenticator{o: o, ctx: ctx}
	defer auth.close()
	for {
		client, err := connectSSH(ctx, o, dial, addr, preset, auth)
		if err == nil {
			return client, nil
		}
		if ctx.Err() != nil {
			return nil, ErrCancelled
		}
		q := WeakQuestion{Host: addr}
		var neg *ssh.AlgorithmNegotiationError
		var ver *ssh.UnsupportedVersionError
		switch {
		case preset == "legacy" && !errors.As(err, &ver):
			return nil, err
		case errors.As(err, &ver):
			q.What, q.Offered = "SSH protocol version 1", []string{ver.Version}
			if d, perr := o.Prompter.Weak(ctx, q); perr != nil || d == Reject {
				return nil, err
			}
			return nil, errUseSSH1
		case errors.As(err, &neg):
			all := algorithmSet("legacy", model.AlgorithmSet{})
			known := slices.Concat(all.KeyExchanges, all.Ciphers, all.MACs, all.HostKeys)
			if !slices.ContainsFunc(neg.RequestedAlgorithms, func(a string) bool { return slices.Contains(known, a) }) {
				return nil, err
			}
			q.What, q.Offered = neg.What, neg.RequestedAlgorithms
		case strings.Contains(err.Error(), "gex p is out of range"):
			q.What, q.Offered = "key exchange", []string{"Diffie-Hellman group smaller than 2048 bits"}
		default:
			return nil, err
		}
		d, perr := o.Prompter.Weak(ctx, q)
		if perr != nil {
			return nil, perr
		}
		if d == Reject {
			return nil, err
		}
		preset = "legacy"
	}
}

func connectSSH(ctx context.Context, o *Options, dial dialFunc, addr, preset string, auth *authenticator) (*SSHClient, error) {
	o.Prompter.Status("Connecting to " + addr)
	dctx, cancel := context.WithTimeout(ctx, o.timeout())
	nc, err := dial(dctx, addr)
	cancel()
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { nc.Close() })
	defer stop()

	set := algorithmSet(preset, o.Session.SSH.Custom)
	info := Info{Protocol: "ssh", Remote: addr, Encrypted: true}
	if o.Session.SSH.Algorithms != "custom" {
		set.HostKeys = o.Hosts.preferKnown(addr, set.HostKeys)
	}
	cfg := &ssh.ClientConfig{
		User:              o.Session.Username,
		Auth:              auth.methods(),
		HostKeyAlgorithms: set.HostKeys,
		ClientVersion:     "SSH-2.0-GigaPuTTY",
		BannerCallback: func(msg string) error {
			info.Banner += msg
			return nil
		},
	}
	cfg.KeyExchanges, cfg.Ciphers, cfg.MACs = set.KeyExchanges, set.Ciphers, set.MACs
	if preset == "legacy" {
		cfg.GexMinBits = ssh.GexLegacyMinBits
	}
	// Bound the handshake, but not the time the user needs to answer prompts.
	var timedOut atomic.Bool
	timer := time.AfterFunc(o.timeout(), func() { timedOut.Store(true); nc.Close() })
	defer timer.Stop()
	first := true
	cfg.HostKeyCallback = func(_ string, _ net.Addr, key ssh.PublicKey) error {
		timer.Stop()
		if !first { // rekey: x/crypto calls back again, the key was checked already
			if info.HostKeySHA256 != fingerprintSHA256(key.Marshal()) {
				return errors.New("the server changed its host key while connected")
			}
			return nil
		}
		if err := o.Hosts.check(ctx, o, addr, key); err != nil {
			return err
		}
		first = false
		info.HostKeySHA256 = fingerprintSHA256(key.Marshal())
		o.Prompter.Status("Authenticating as " + o.Session.Username)
		return nil
	}
	conn, chans, reqs, err := ssh.NewClientConn(nc, addr, cfg)
	if err != nil {
		nc.Close()
		if timedOut.Load() {
			return nil, fmt.Errorf("%s did not complete the SSH handshake in time", addr)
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

var passwordPrompt = regexp.MustCompile(`(?i)pass(word|code|phrase)?\s*(for .*)?:?\s*$`)

type authenticator struct {
	o        *Options
	ctx      context.Context
	tries    int
	password string
	save     bool
	typed    bool
	closers  []io.Closer
}

func (a *authenticator) close() {
	for _, c := range a.closers {
		c.Close()
	}
}

func (a *authenticator) methods() []ssh.AuthMethod {
	a.tries = 0
	s := a.o.Session
	pw := []ssh.AuthMethod{
		ssh.RetryableAuthMethod(ssh.KeyboardInteractive(a.challenge), 3),
		ssh.RetryableAuthMethod(ssh.PasswordCallback(a.nextPassword), 3),
	}
	keys := ssh.PublicKeysCallback(a.signers)
	if len(a.o.Signers) > 0 {
		return append([]ssh.AuthMethod{keys}, pw...)
	}
	if s.SSH.NoPublicKey {
		return pw
	}
	// Many network devices drop the connection after three failures, so do not
	// waste them on agent keys when a password is stored.
	if _, stored := a.o.Secrets.Get(PasswordKey(s)); stored && len(s.SSH.IdentityFiles) == 0 {
		return append(pw, keys)
	}
	return append([]ssh.AuthMethod{keys}, pw...)
}

func (a *authenticator) signers() ([]ssh.Signer, error) {
	out := slices.Clone(a.o.Signers)
	s := a.o.Session
	if s.SSH.NoPublicKey {
		return out, nil
	}
	files := s.SSH.IdentityFiles
	if len(files) == 0 {
		if !s.SSH.NoAgent {
			if conn, err := dialAgent(); err == nil {
				a.closers = append(a.closers, conn)
				if keys, err := agent.NewClient(conn).Signers(); err == nil {
					out = append(out, keys...)
				}
			}
		}
		if home, err := os.UserHomeDir(); err == nil {
			for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
				p := filepath.Join(home, ".ssh", n)
				if _, err := os.Stat(p); err == nil {
					files = append(files, p)
				}
			}
		}
	}
	for _, f := range files {
		signer, err := LoadIdentity(f, a.passphrase(f))
		if err != nil {
			a.o.Prompter.Status(fmt.Sprintf("Key %s: %v", f, err))
			continue
		}
		out = append(out, signer)
	}
	return out, nil
}

func (a *authenticator) passphrase(file string) func(retry bool) (string, error) {
	return func(retry bool) (string, error) {
		key := PassphraseKey(file)
		if !retry {
			if v, ok := a.o.Secrets.Get(key); ok {
				return v, nil
			}
		}
		v, save, err := a.o.Prompter.Secret(a.ctx, SecretQuestion{
			Title: "Unlock private key", Prompt: "Passphrase for " + file, Retry: retry, CanSave: true,
		})
		if err != nil {
			return "", err
		}
		if save {
			a.o.Secrets.Set(key, v)
		} else {
			a.o.Secrets.Remember(key, v)
		}
		return v, nil
	}
}

func (a *authenticator) nextPassword() (string, error) {
	a.tries++
	if a.tries == 1 {
		if v, ok := a.o.Secrets.Get(PasswordKey(a.o.Session)); ok {
			a.password = v
			return v, nil
		}
	}
	s := a.o.Session
	v, save, err := a.o.Prompter.Secret(a.ctx, SecretQuestion{
		Title: "Sign in to " + s.Host, Prompt: "Password for " + s.Username, Retry: a.tries > 1, CanSave: true,
	})
	if err != nil {
		return "", err
	}
	a.password, a.save, a.typed = v, save, true
	return v, nil
}

func (a *authenticator) challenge(name, instruction string, questions []string, echos []bool) ([]string, error) {
	if len(questions) == 0 {
		return nil, nil
	}
	if len(questions) == 1 && !echos[0] && passwordPrompt.MatchString(strings.TrimSpace(questions[0])) {
		v, err := a.nextPassword()
		return []string{v}, err
	}
	q := ChallengeQuestion{Title: name, Instruction: instruction}
	if q.Title == "" {
		q.Title = "Sign in to " + a.o.Session.Host
	}
	for i, t := range questions {
		q.Prompts = append(q.Prompts, ChallengePrompt{Text: t, Echo: echos[i]})
	}
	return a.o.Prompter.Challenge(a.ctx, q)
}

// succeeded keeps a typed password for reconnects, and stores it if asked to.
func (a *authenticator) succeeded() {
	if !a.typed {
		return
	}
	key := PasswordKey(a.o.Session)
	if a.save {
		if err := a.o.Secrets.Set(key, a.password); err != nil {
			a.o.Prompter.Status("Password not saved: " + err.Error())
		}
		return
	}
	a.o.Secrets.Remember(key, a.password)
}

// SSHConn is a shell on an SSH-2 connection.
type SSHConn struct {
	Client *SSHClient
	ch     ssh.Channel
	exit   atomic.Int32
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
	c, err := openShell(client, o)
	if err != nil {
		client.Close()
		return nil, err
	}
	for _, f := range o.Session.SSH.Forwards {
		if !f.Manual {
			if err := client.Forwards.Start(f); err != nil {
				o.Prompter.Status(fmt.Sprintf("Port forward %s: %v", describeForward(f), err))
			}
		}
	}
	return c, nil
}

func openShell(client *SSHClient, o *Options) (*SSHConn, error) {
	s := o.Session.SSH
	ch, reqs, err := client.OpenChannel("session", nil)
	if err != nil {
		return nil, err
	}
	c := &SSHConn{Client: client, ch: ch}
	c.exit.Store(-1)
	go func() {
		for r := range reqs {
			if r.Type == "exit-status" && len(r.Payload) >= 4 {
				c.exit.Store(int32(binary.BigEndian.Uint32(r.Payload)))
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

func (c *SSHConn) Read(b []byte) (int, error)  { return c.ch.Read(b) }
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
		c.ch.Close()
		err = c.Client.Close()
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
