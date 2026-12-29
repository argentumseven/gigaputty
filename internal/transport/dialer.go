package transport

import (
	"context"
	"crypto/tls"
	"net"
)

// Dialer opens further connections the way the session itself does, through
// its proxy and jump hosts.
type Dialer struct{ route *route }

// NewDialer connects the jump hosts of a session.
func NewDialer(ctx context.Context, o *Options) (*Dialer, error) {
	r, err := buildDialer(ctx, o)
	if err != nil {
		return nil, err
	}
	return &Dialer{route: r}, nil
}

// Dial connects to addr. Closing one connection does not end the others.
func (d *Dialer) Dial(ctx context.Context, addr string) (net.Conn, error) {
	return d.route.dial(ctx, addr)
}

// Close ends the jump host connections.
func (d *Dialer) Close() {
	d.route.Close()
}

// TLSConfig accepts servers with a valid certificate or one the user trusts.
func TLSConfig(ctx context.Context, o *Options) *tls.Config {
	var suites []uint16 // nil = the good ones
	oldest := uint16(tls.VersionTLS12)
	if !o.StrongOnly && o.Session.Telnet.LegacyTLS {
		oldest = tls.VersionTLS10
		for _, s := range append(tls.CipherSuites(), tls.InsecureCipherSuites()...) {
			suites = append(suites, s.ID)
		}
	}
	return &tls.Config{
		ServerName:         o.Session.Host,
		InsecureSkipVerify: true, // verified below, with a prompt as fallback
		MinVersion:         oldest,
		CipherSuites:       suites,
		ClientSessionCache: tls.NewLRUClientSessionCache(8),
		VerifyConnection: func(cs tls.ConnectionState) error {
			if o.Session.Telnet.NoTLSAuth && !o.StrongOnly {
				return nil
			}
			return o.Hosts.checkCertificate(ctx, o, cs)
		},
	}
}

// Address is host:port of a session.
func (o *Options) Address() string { return sessionAddr(o.Session) }
