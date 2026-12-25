// Package automation talks to the tools that network and server teams use next
// to a terminal: configuration management, infrastructure as code, inventories
// and secret stores, through their web interfaces or command line programs.
package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

const maxAnswer = 64 << 20

// Client calls a JSON interface.
type Client struct {
	Name   string // for messages
	Base   *url.URL
	HTTP   *http.Client
	Header http.Header // sent with each request
}

// NewClient checks an address. It may come without https://.
func NewClient(name, address string, hc *http.Client) (*Client, error) {
	address = strings.TrimSpace(address)
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" || u.User != nil {
		return nil, fmt.Errorf("%q is not a web address", address)
	}
	if !Encrypted(u) {
		return nil, fmt.Errorf("%s would send your token readable through the network. Enter an address that begins with https://", address)
	}
	u.Path, u.RawPath, u.RawQuery, u.Fragment = strings.TrimRight(u.Path, "/"), "", "", ""
	c := *hc
	c.CheckRedirect = noDetour
	return &Client{Name: name, Base: u, HTTP: &c, Header: http.Header{}}, nil
}

// Encrypted reports whether nobody on the way can read what is sent to an
// address. What stays on this computer, such as the end of a tunnel, never gets
// on a way.
func Encrypted(u *url.URL) bool {
	if u.Scheme == "https" {
		return true
	}
	host := strings.ToLower(u.Hostname())
	ip, err := netip.ParseAddr(host)
	return host == "localhost" || err == nil && ip.Unmap().IsLoopback()
}

// noDetour keeps tokens and changes on the server that was configured.
func noDetour(r *http.Request, via []*http.Request) error {
	first := via[0]
	if first.Method != http.MethodGet || r.URL.Host != first.URL.Host || r.URL.Scheme != first.URL.Scheme {
		return fmt.Errorf("the server points to another address, %s://%s%s: enter that one", r.URL.Scheme, r.URL.Host, r.URL.Path)
	}
	if len(via) > 5 {
		return errors.New("the server redirects in circles")
	}
	return nil
}

// StatusError is an answer that means failure.
type StatusError struct {
	Name   string
	Status int
	Text   string // what the server says
}

func (e *StatusError) Error() string {
	s := fmt.Sprintf("%s answers %d %s", e.Name, e.Status, http.StatusText(e.Status))
	switch e.Status {
	case http.StatusUnauthorized:
		s = e.Name + " does not accept the token or password (401)"
	case http.StatusForbidden:
		s = e.Name + " does not allow this with your token or account (403)"
	}
	if e.Text != "" {
		s += ": " + e.Text
	}
	return s
}

func isStatus(err error, codes ...int) bool {
	var s *StatusError
	if errors.As(err, &s) {
		for _, c := range codes {
			if s.Status == c {
				return true
			}
		}
	}
	return false
}

// reason finds the message in the usual forms of an error answer.
func reason(b []byte) string {
	var v map[string]any
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	var out []string
	var walk func(x any, depth int)
	walk = func(x any, depth int) {
		if len(out) >= 4 || depth > 4 {
			return
		}
		switch x := x.(type) {
		case string:
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		case []any:
			for _, y := range x {
				walk(y, depth+1)
			}
		case map[string]any:
			for _, k := range []string{"detail", "title", "message", "error", "msg"} {
				if y, ok := x[k]; ok {
					walk(y, depth+1)
					return
				}
			}
		}
	}
	for _, k := range []string{"detail", "errors", "error", "message", "msg", "__all__"} {
		walk(v[k], 0)
	}
	if len(out) == 0 { // {"field": ["what is wrong with it"]}
		for k, x := range v {
			if l, ok := x.([]any); ok && len(l) > 0 {
				if s, ok := l[0].(string); ok {
					out = append(out, k+": "+s)
				}
			}
		}
	}
	s := strings.Join(out, ", ")
	if r := []rune(s); len(r) > 400 {
		s = string(r[:400]) + "…"
	}
	return s
}

// Do sends a request to a path below the base address, or to one that starts
// with a slash or a full address of the same server. in and out are JSON.
func (c *Client) Do(ctx context.Context, method, path string, q url.Values, in, out any) error {
	b, err := c.raw(ctx, method, path, q, in)
	if err != nil || out == nil || len(b) == 0 {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		if bytes.HasPrefix(bytes.TrimSpace(b), []byte("<")) {
			return fmt.Errorf("%s answers with a web page. Is the address right?", c.Name)
		}
		return fmt.Errorf("%s sent an answer that cannot be read: %w", c.Name, err)
	}
	return nil
}

func (c *Client) raw(ctx context.Context, method, path string, q url.Values, in any) ([]byte, error) {
	u, err := c.Base.Parse(path)
	if err != nil {
		return nil, err
	}
	if u.Host != c.Base.Host {
		return nil, fmt.Errorf("%s points to another server, %s", c.Name, u.Host)
	}
	u.Scheme = c.Base.Scheme // some servers do not know that they are behind https
	if q != nil {
		u.RawQuery = q.Encode()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	r, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for k, v := range c.Header {
		r.Header[k] = v
	}
	if r.Header.Get("Accept") == "" {
		r.Header.Set("Accept", "application/json")
	}
	if in != nil && r.Header.Get("Content-Type") == "" {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return nil, plain(c.Name, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, plain(c.Name, err)
	}
	if resp.StatusCode >= 400 {
		return b, &StatusError{c.Name, resp.StatusCode, reason(b)}
	}
	return b, nil
}

// plain takes the address, which may contain a secret, out of an error.
func plain(name string, err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New(name + " does not answer in time")
	}
	return fmt.Errorf("%s: %w", name, err)
}

// path joins path elements that come from outside.
func path(parts ...string) string {
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}
