// Package transport opens byte streams to remote and local shells.
package transport

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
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
	Peer          string   `json:"peer,omitempty"` // immediate network peer, possibly a proxy
	Protocol      string   `json:"protocol"`
	Remote        string   `json:"remote"`
	Local         string   `json:"local,omitempty"`
	ServerVersion string   `json:"serverVersion,omitempty"`
	KeyExchange   string   `json:"kex,omitempty"`
	HostKeyAlgo   string   `json:"hostKeyAlgo,omitempty"`
	HostKeySHA256 string   `json:"hostKeySha256,omitempty"` // exact wire identity for rekey and transfer checks
	CipherIn      string   `json:"cipherIn,omitempty"`
	CipherOut     string   `json:"cipherOut,omitempty"`
	MACIn         string   `json:"macIn,omitempty"`
	MACOut        string   `json:"macOut,omitempty"`
	Banner        string   `json:"banner,omitempty"`
	Weak          []string `json:"weak,omitempty"` // weak algorithms in use
	PostQuantum   bool     `json:"postQuantum,omitempty"`
	Encrypted     bool     `json:"encrypted"`

	// Native connection details only. Never send the public key to the development bridge.
	SSHHost SSHIdentity `json:"-"`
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
	// Named is told the user name that was typed for a session.
	Named func(s *model.Session, name string, save bool)
	// Allowed keeps the obsolete algorithms that the user accepted for good.
	Allowed func(s *model.Session, algorithms []string)
	// StrongOnly refuses obsolete encryption, whatever the session says.
	StrongOnly bool
	// Maintenance permits a single consent request on a direct SSH-2
	// terminal with a pre-existing host key. StrongOnly takes precedence.
	Maintenance bool
	// SSH1Policy applies equally to explicit and negotiated SSH-1.
	SSH1Policy func() error
	// ClearPassword is asked before a password goes over the network without
	// encryption, which only some proxies need. It may be nil.
	ClearPassword func() error
}

// forever is how long a connection is tried for that has no time limit.
const forever = 365 * 24 * time.Hour

// timeout is how long to wait for a server that does not answer.
func (o *Options) timeout() time.Duration {
	if o.Settings == nil || o.Settings.ConnectSec == 0 {
		return model.ConnectSec * time.Second
	}
	if o.Settings.ConnectSec < 0 {
		return forever
	}
	return time.Duration(o.Settings.ConnectSec) * time.Second
}

// handshakeTimeout is for a server that answered but does not go on. There is
// always a limit, because such a connection never comes back to life.
func (o *Options) handshakeTimeout() time.Duration { return min(o.timeout(), 2*time.Minute) }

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
	// Outside are those of Known in the user's own ~/.ssh/known_hosts. Saving
	// another key does not take them away.
	Outside []string `json:"outside,omitempty"`
	Weak    string   `json:"weak,omitempty"`
	// Show is a command that shows the fingerprint on the server, if it runs OpenSSH.
	Show string `json:"show,omitempty"`
	// Certificate is the X.509 certificate of the server, when it does not
	// prove enough.
	Certificate *ServerCertificate `json:"certificate,omitempty"`
}

// SecretQuestion asks for a password or passphrase.
type SecretQuestion struct {
	Title   string `json:"title"`
	Prompt  string `json:"prompt"`
	Retry   bool   `json:"retry,omitempty"`
	Wrong   string `json:"wrong,omitempty"` // says more about the retry
	CanSave bool   `json:"canSave,omitempty"`
	// Notes say why the keys of the session did not do.
	Notes []string `json:"notes,omitempty"`
}

// LoginQuestion asks who signs in. A password can be typed along with it.
type LoginQuestion struct {
	Host     string `json:"host"`
	Suggest  string `json:"suggest,omitempty"`
	Password bool   `json:"password"`          // may be typed right away
	CanSave  bool   `json:"canSave,omitempty"` // the name, in the session
}

// LoginAnswer is the answer to it. Without a password it is asked for when the
// server wants one.
type LoginAnswer struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	SaveName     bool   `json:"saveName"`
	SavePassword bool   `json:"savePassword"`
}

// ChallengePrompt is one keyboard-interactive question.
type ChallengePrompt struct {
	Text string `json:"text"`
	Echo bool   `json:"echo"`
	// Value is a one-time code that fits, and Until its end in Unix seconds.
	Value string `json:"value,omitempty"`
	Until int64  `json:"until,omitempty"`
	// Stored means that an empty answer stands for the saved password.
	Stored bool `json:"stored,omitempty"`
}

// ChallengeQuestion is a keyboard-interactive round.
type ChallengeQuestion struct {
	Title       string            `json:"title"`
	Instruction string            `json:"instruction,omitempty"`
	Prompts     []ChallengePrompt `json:"prompts"`
	Notes       []string          `json:"notes,omitempty"`
}

// WeakQuestion asks for permission to use obsolete cryptography.
type WeakQuestion struct {
	Host    string   `json:"host"`
	What    string   `json:"what"`
	Offered []string `json:"offered"`
	CanSave bool     `json:"canSave,omitempty"`
}

// Decision is the answer to a trust question.
type Decision string

const (
	Reject Decision = ""
	Once   Decision = "once"
	Always Decision = "always"
	Revoke Decision = "revoke" // block the presented key and refuse this connection
)

// ErrCanceled is returned when the user dismisses a prompt.
var ErrCanceled = errors.New("canceled")

// Prompter asks the user questions while connecting.
type Prompter interface {
	HostKey(ctx context.Context, q HostKeyQuestion) (Decision, error)
	Login(ctx context.Context, q LoginQuestion) (LoginAnswer, error)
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
	if s.ID == "" {
		return owner(s) + s.Username + ":password"
	}
	return owner(s) + ":password"
}
func EnableKey(s *model.Session) string { return owner(s) + ":enable" }
func ProxyKey(s *model.Session) string  { return owner(s) + ":proxy" }

// keeps reports whether changes to a session can be saved.
func keeps(s *model.Session) bool {
	return s.ID != "" && s.Source == "" && !strings.HasPrefix(s.ID, "jump:")
}

// CodeKey is the secret for one-time codes.
func CodeKey(s *model.Session) string {
	return strings.TrimSuffix(PasswordKey(s), ":password") + ":totp"
}
func PassphraseKey(path string) string { return "key:" + path }

// owner tells sessions apart. One that is not saved is known by its server, so
// that a password never goes to another one.
func owner(s *model.Session) string {
	if s.ID != "" {
		return "session:" + s.ID
	}
	return "server:" + s.Protocol + "://" + strings.ToLower(sessionAddr(s)) + "/"
}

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
	r, err := buildDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	o.Prompter.Status("Connecting to " + addr)
	nc, err := reach(ctx, o, r.dial, addr)
	if err != nil {
		r.Close()
		return nil, err
	}
	if tc, ok := nc.(*net.TCPConn); ok {
		tc.SetNoDelay(true)
		tc.SetKeepAlive(true)
		tc.SetKeepAlivePeriod(30 * time.Second)
	}
	if len(r.hops) > 0 {
		return &routedConn{Conn: nc, route: r}, nil
	}
	return nc, nil
}

type rawConn struct{ net.Conn }

func (c *rawConn) Resize(int, int) error { return nil }
func (c *rawConn) Info() Info {
	return Info{Protocol: "raw", Remote: c.RemoteAddr().String(), Local: c.LocalAddr().String()}
}

func openRlogin(ctx context.Context, o *Options) (Conn, error) {
	// The name is the first thing that is sent.
	if _, err := o.login(ctx, false); err != nil {
		return nil, err
	}
	nc, err := dialTCP(ctx, o)
	if err != nil {
		return nil, err
	}
	user := o.Session.Username
	nc.SetDeadline(time.Now().Add(o.handshakeTimeout()))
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
