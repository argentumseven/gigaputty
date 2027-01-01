package transport

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// Failure says in plain words why a connection did not come about.
type Failure struct {
	Text string
	err  error
}

func (f Failure) Error() string { return f.Text }
func (f Failure) Unwrap() error { return f.err }

// errText is the technical text behind a failure.
func errText(err error) string {
	var f Failure
	if errors.As(err, &f) && f.err != nil {
		return f.err.Error()
	}
	return err.Error()
}

const (
	beforeSignIn = "before"
	duringSignIn = "during"
)

var errSilent = errors.New("the server stopped answering")

// isErrno compares system errors, with the numbers of Windows as well.
func isErrno(err error, unix, windows syscall.Errno) bool {
	var n syscall.Errno
	return errors.As(err, &n) && (n == unix || n == windows)
}

func refused(err error) bool { return isErrno(err, syscall.ECONNREFUSED, 10061) }
func reset(err error) bool {
	return isErrno(err, syscall.ECONNRESET, 10054) || isErrno(err, syscall.EPIPE, 10053)
}
func unreachable(err error) bool {
	return isErrno(err, syscall.EHOSTUNREACH, 10065) || isErrno(err, syscall.ENETUNREACH, 10051)
}
func noAnswer(err error) bool {
	var ne net.Error
	return isErrno(err, syscall.ETIMEDOUT, 10060) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout()
}

// reach connects to a server. The system gives up on a silent one after a time
// of its own choice, so it is tried again until our time is over. Without a time
// limit the server may also be down, as it is while it restarts.
func reach(ctx context.Context, o *Options, dial dialFunc, addr string) (net.Conn, error) {
	limit := o.timeout()
	o.Prompter.Status("Connecting to " + addr)
	dctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	for {
		c, err := dial(dctx, addr)
		if err == nil {
			return c, nil
		}
		if ctx.Err() != nil || errors.Is(err, ErrCanceled) {
			return nil, ErrCanceled
		}
		down := noAnswer(err) || limit == forever && (refused(err) || unreachable(err) || reset(err))
		if dctx.Err() != nil || !down {
			return nil, explainDial(err, addr, limit)
		}
		if limit == forever {
			o.Prompter.Status("Waiting for " + addr + " to come up")
		}
		select {
		case <-time.After(time.Second):
		case <-dctx.Done():
		}
	}
}

func explainDial(err error, addr string, limit time.Duration) error {
	host, port, _ := net.SplitHostPort(addr)
	var dns *net.DNSError
	var open *ssh.OpenChannelError
	text := ""
	switch {
	case strings.HasPrefix(err.Error(), "proxy: "):
		return err
	case errors.As(err, &open):
		text = fmt.Sprintf("The jump host could not reach %s: %s.", addr, strings.TrimSuffix(open.Message, "."))
	case errors.As(err, &dns) && dns.IsNotFound:
		text = fmt.Sprintf("The name %s is not known here. Check it, or whether the network or VPN is up.", host)
	case errors.As(err, &dns):
		text = fmt.Sprintf("The name %s could not be looked up: %s.", host, dns.Err)
	case refused(err):
		text = fmt.Sprintf("%s refuses connections on port %s. Nothing listens there, or a firewall refuses them.", host, port)
	case unreachable(err):
		text = fmt.Sprintf("There is no way to %s from here. It may be switched off, or the network or VPN is down.", host)
	case noAnswer(err):
		text = fmt.Sprintf("%s did not answer on port %s within %s. It may be switched off, or a firewall drops the connection.", host, port, limit)
	default:
		return err
	}
	return Failure{text, err}
}

// greeting remembers the first line that a server sends, which names its
// software.
type greeting struct {
	net.Conn
	head []byte
	done bool
}

func (g *greeting) Read(b []byte) (int, error) {
	n, err := g.Conn.Read(b)
	if !g.done && n > 0 {
		g.head = append(g.head, b[:n]...)
		if i := slices.Index(g.head, '\n'); i >= 0 {
			g.head, g.done = g.head[:i], true
		} else if len(g.head) > 255 {
			g.head, g.done = g.head[:255], true
		}
	}
	return n, err
}

// line is only printable text, because it comes from an unknown server.
func (g *greeting) line() string { return printable(string(g.head), 80) }

// printable makes text of a server safe to show.
func printable(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x80 && r < 0xa0 || r >= 0x200b && r <= 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
	if r := []rune(s); len(r) > most {
		s = string(r[:most]) + "…"
	}
	return strings.TrimSpace(s)
}

// explain turns an error of the SSH handshake into something to act on.
func explain(err error, addr, stage, user, server string, allowed []string) error {
	host, port, _ := net.SplitHostPort(addr)
	about := ""
	if server != "" {
		about = " The server says it is " + server + "."
	}
	var neg *ssh.AlgorithmNegotiationError
	var ver *ssh.UnsupportedVersionError
	var known Failure
	raw := err.Error()
	text := ""
	if _, message, ok := ssh.Disconnected(err); ok {
		message = strings.TrimSuffix(printable(message, 200), ".")
		where := "before the sign-in"
		if stage == duringSignIn {
			where = "during the sign-in as " + user
		}
		text = fmt.Sprintf("%s ended the connection %s", host, where)
		if message != "" {
			text += " and said: “" + message + "”"
		}
		text += "." + about
		if strings.Contains(strings.ToLower(message), "non-assigned port") {
			text += " Cisco devices answer this when the user name is empty, or when it asks for a line that they do not offer, as in name:line."
		} else if strings.Contains(strings.ToLower(message), "too many auth") {
			text += " To offer fewer keys, choose one key for this session, or none."
		}
		return Failure{text, err}
	}
	switch {
	case errors.As(err, &known):
		return known
	case errors.As(err, &ver):
		return err
	case errors.As(err, &neg):
		text = fmt.Sprintf("%s and this program have no common %s. The server offers %s.%s", host, neg.What, printable(strings.Join(neg.RequestedAlgorithms, ", "), 400), about)
	case errors.Is(err, errSilent):
		text = fmt.Sprintf("%s accepted the connection on port %s and then went silent.%s", host, port, about)
		if server == "" {
			text += " Is this an SSH port?"
		}
	// The second one comes when a server offers to ask something and then does not.
	case strings.Contains(raw, "unable to authenticate"), strings.Contains(raw, "unexpected message type 51 (expected 60)"):
		text = fmt.Sprintf("%s did not let %s in.", host, user)
		if len(allowed) > 0 && !slices.Contains(allowed, "password") && !slices.Contains(allowed, "keyboard-interactive") {
			text += fmt.Sprintf(" It does not take passwords, only: %s.", printable(strings.Join(allowed, ", "), 200))
		}
		text += about
	case strings.Contains(raw, "overflow reading version string"), server != "" && !strings.HasPrefix(server, "SSH-") && stage == beforeSignIn:
		text = fmt.Sprintf("What answers at %s on port %s is no SSH server.", host, port)
		if server != "" {
			text += " It said: “" + server + "”"
		}
	case errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, os.ErrClosed) || errors.Is(err, net.ErrClosed) || reset(err):
		if stage == duringSignIn {
			text = fmt.Sprintf("%s closed the connection during the sign-in as %s, without a reason.%s It may have waited too long, or does not allow this account.", host, user, about)
		} else {
			text = fmt.Sprintf("%s closed the connection before the sign-in, without a reason.%s It may refuse this computer, or have too many connections.", host, about)
		}
	default:
		return err
	}
	return Failure{text, err}
}
