// Package transport opens byte streams to remote and local shells.
package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Conn is an interactive byte stream.
type Conn interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
	Info() Info
}

// Breaker is implemented by connections that can signal a break.
type Breaker interface{ SendBreak() error }

// Exiter is implemented by connections that know how the program at the other
// end ended. The status is -1 while it is unknown.
type Exiter interface{ ExitStatus() int }

// NoOper is implemented by connections with a protocol level keepalive.
type NoOper interface{ NoOp() error }

// Info describes an open connection.
type Info struct {
	Protocol      string   `json:"protocol"`
	Remote        string   `json:"remote"`
	Local         string   `json:"local,omitempty"`
	ServerVersion string   `json:"serverVersion,omitempty"`
	KeyExchange   string   `json:"kex,omitempty"`
	HostKeyAlgo   string   `json:"hostKeyAlgo,omitempty"`
	HostKeySHA256 string   `json:"hostKeySha256,omitempty"`
	CipherIn      string   `json:"cipherIn,omitempty"`
	CipherOut     string   `json:"cipherOut,omitempty"`
	MACIn         string   `json:"macIn,omitempty"`
	MACOut        string   `json:"macOut,omitempty"`
	Banner        string   `json:"banner,omitempty"`
	Weak          []string `json:"weak,omitempty"` // weak algorithms in use
	PostQuantum   bool     `json:"postQuantum,omitempty"`
	Encrypted     bool     `json:"encrypted"`
}

// Options is everything needed to open a session.
type Options struct {
	Session  *model.Session
	Settings *model.Settings
	Cols     int
	Rows     int
	Prompter Prompter
	Secrets  Secrets
	Hosts    *HostStore
	// Lookup resolves a jump host reference to a session, or nil.
	Lookup func(ref string) *model.Session
	// Signers come before the keys of the session.
	Signers []ssh.Signer
	// Prepare completes the options of a jump host.
	Prepare func(ctx context.Context, o *Options) error
}

func (o *Options) timeout() time.Duration {
	if o.Settings != nil && o.Settings.ConnectSec > 0 {
		return time.Duration(o.Settings.ConnectSec) * time.Second
	}
	return 20 * time.Second
}

func (o *Options) termType() string {
	if t := o.Session.Terminal.Type; t != "" {
		return t
	}
	if o.Settings != nil && o.Settings.Terminal.Type != "" {
		return o.Settings.Terminal.Type
	}
	return "xterm-256color"
}

// HostKeyQuestion asks whether a server identity is trusted.
type HostKeyQuestion struct {
	Host    string   `json:"host"`
	KeyType string   `json:"keyType"`
	Bits    int      `json:"bits,omitempty"`
	SHA256  string   `json:"sha256"`
	MD5     string   `json:"md5"`
	Changed bool     `json:"changed"`
	Known   []string `json:"known,omitempty"` // previously trusted fingerprints
	Weak    string   `json:"weak,omitempty"`
}

// SecretQuestion asks for a password or passphrase.
type SecretQuestion struct {
	Title   string `json:"title"`
	Prompt  string `json:"prompt"`
	Retry   bool   `json:"retry,omitempty"`
	CanSave bool   `json:"canSave,omitempty"`
}

// ChallengePrompt is one keyboard-interactive question.
type ChallengePrompt struct {
	Text string `json:"text"`
	Echo bool   `json:"echo"`
}

// ChallengeQuestion is a keyboard-interactive round.
type ChallengeQuestion struct {
	Title       string            `json:"title"`
	Instruction string            `json:"instruction,omitempty"`
	Prompts     []ChallengePrompt `json:"prompts"`
}

// WeakQuestion asks for permission to use obsolete cryptography.
type WeakQuestion struct {
	Host    string   `json:"host"`
	What    string   `json:"what"`
	Offered []string `json:"offered"`
}

// Decision is the answer to a trust question.
type Decision string

const (
	Reject Decision = ""
	Once   Decision = "once"
	Always Decision = "always"
)

// ErrCancelled is returned when the user dismisses a prompt.
var ErrCancelled = errors.New("cancelled")

// Prompter asks the user questions while connecting.
type Prompter interface {
	HostKey(ctx context.Context, q HostKeyQuestion) (Decision, error)
	Secret(ctx context.Context, q SecretQuestion) (value string, save bool, err error)
	Challenge(ctx context.Context, q ChallengeQuestion) ([]string, error)
	Weak(ctx context.Context, q WeakQuestion) (Decision, error)
	Status(msg string)
}

// Secrets gives access to stored passwords.
type Secrets interface {
	Get(key string) (string, bool)
	Set(key, value string) error
	Remember(key, value string) // in memory only
	Delete(key string) error
}

// Vault keys.
func PasswordKey(s *model.Session) string {
	if s.CredentialID != "" {
		return "cred:" + s.CredentialID + ":password"
	}
	return "session:" + s.ID + ":password"
}
func EnableKey(s *model.Session) string { return "session:" + s.ID + ":enable" }
func ProxyKey(s *model.Session) string  { return "session:" + s.ID + ":proxy" }
func PassphraseKey(path string) string  { return "key:" + path }

// Open connects a session.
func Open(ctx context.Context, o *Options) (Conn, error) {
	switch o.Session.Protocol {
	case model.ProtoSSH, "":
		return openSSH(ctx, o)
	case model.ProtoSSH1:
		return openSSH1(ctx, o)
	case model.ProtoTelnet, model.ProtoTelnetS:
		return openTelnet(ctx, o)
	case model.ProtoRlogin:
		return openRlogin(ctx, o)
	case model.ProtoRaw:
		nc, err := dialTCP(ctx, o)
		if err != nil {
			return nil, err
		}
		return &rawConn{Conn: nc}, nil
	case model.ProtoSerial:
		return openSerial(o)
	case model.ProtoLocal:
		return openLocal(o)
	}
	return nil, errors.New("unknown protocol " + o.Session.Protocol)
}

func sessionAddr(s *model.Session) string {
	port := s.Port
	if port == 0 {
		port = model.DefaultPort(s.Protocol)
	}
	return net.JoinHostPort(s.Host, strconv.Itoa(port))
}

// dialTCP connects to the session's host through its jump hosts and proxy.
func dialTCP(ctx context.Context, o *Options) (net.Conn, error) {
	if o.Session.Host == "" {
		return nil, errors.New("no host name configured")
	}
	addr := sessionAddr(o.Session)
	d, err := buildDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	o.Prompter.Status("Connecting to " + addr)
	cctx, cancel := context.WithTimeout(ctx, o.timeout())
	defer cancel()
	nc, err := d(cctx, addr)
	if err != nil {
		return nil, err
	}
	if tc, ok := nc.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(30 * time.Second)
	}
	return nc, nil
}

type rawConn struct{ net.Conn }

func (c *rawConn) Resize(int, int) error { return nil }
func (c *rawConn) Info() Info {
	return Info{Protocol: "raw", Remote: c.RemoteAddr().String(), Local: c.LocalAddr().String()}
}

func openRlogin(ctx context.Context, o *Options) (Conn, error) {
	nc, err := dialTCP(ctx, o)
	if err != nil {
		return nil, err
	}
	user := o.Session.Username
	nc.SetDeadline(time.Now().Add(o.timeout()))
	if _, err := nc.Write([]byte("\x00" + user + "\x00" + user + "\x00" + o.termType() + "/38400\x00")); err != nil {
		nc.Close()
		return nil, err
	}
	var ack [1]byte
	if _, err := io.ReadFull(nc, ack[:]); err != nil {
		nc.Close()
		return nil, err
	}
	nc.SetDeadline(time.Time{})
	c := &rloginConn{Conn: nc}
	c.Resize(o.Cols, o.Rows)
	return c, nil
}

type rloginConn struct{ net.Conn }

func (c *rloginConn) Resize(cols, rows int) error {
	_, err := c.Write([]byte{0xff, 0xff, 's', 's', byte(rows >> 8), byte(rows), byte(cols >> 8), byte(cols), 0, 0, 0, 0})
	return err
}
func (c *rloginConn) Info() Info {
	return Info{Protocol: "rlogin", Remote: c.RemoteAddr().String(), Local: c.LocalAddr().String()}
}

// tlsClient wraps nc, trusting unknown certificates the way SSH trusts host keys.
func tlsClient(ctx context.Context, o *Options, nc net.Conn) (*tls.Conn, error) {
	return handshake(ctx, nc, TLSConfig(ctx, o))
}

// TLSClient is for web interfaces. The trust is the same, but obsolete
// versions are not used.
func TLSClient(ctx context.Context, o *Options, nc net.Conn) (*tls.Conn, error) {
	cfg := TLSConfig(ctx, o)
	cfg.MinVersion, cfg.CipherSuites, cfg.NextProtos = tls.VersionTLS12, nil, []string{"http/1.1"}
	return handshake(ctx, nc, cfg)
}

func handshake(ctx context.Context, nc net.Conn, cfg *tls.Config) (*tls.Conn, error) {
	c := tls.Client(nc, cfg)
	hctx, cancel := context.WithTimeout(ctx, 2*time.Minute) // includes the trust prompt
	defer cancel()
	if err := c.HandshakeContext(hctx); err != nil {
		nc.Close()
		return nil, err
	}
	return c, nil
}

func tlsVersion(v uint16) string { return tls.VersionName(v) }
func tlsSuite(id uint16) string  { return tls.CipherSuiteName(id) }

// LocalShell is a shell installed on this computer.
type LocalShell struct {
	Name    string   `json:"name"`
	Command string   `json:"command"`
	Args    []string `json:"args,omitempty"`
}

// Echoer is implemented by connections that know whether the server echoes.
type Echoer interface{ RemoteEcho() bool }
