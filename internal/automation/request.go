package automation

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

// Answer is what a web request returned.
type Answer struct {
	Status int    `json:"status"`
	Text   string `json:"text"` // like 201 Created
	Ms     int64  `json:"ms"`
	Type   string `json:"type"`
	Body   string `json:"body"`
	Cut    bool   `json:"cut,omitempty"`
}

const showBody = 1 << 20

// Send makes a web request. The first line of the answer counts as success or
// failure, but is no error.
func Send(ctx context.Context, hc *http.Client, r *http.Request) (*Answer, error) {
	c := *hc
	c.CheckRedirect = noDetour
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if r.Header.Get("User-Agent") == "" {
		r.Header.Set("User-Agent", "GigaPuTTY")
	}
	start := time.Now()
	resp, err := c.Do(r.WithContext(ctx))
	if err != nil {
		return nil, plain(r.URL.Host, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, showBody+1))
	if err != nil {
		return nil, plain(r.URL.Host, err)
	}
	a := &Answer{Status: resp.StatusCode, Text: strings.TrimSpace(resp.Status), Ms: time.Since(start).Milliseconds()}
	a.Type, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if a.Cut = len(b) > showBody; a.Cut {
		b = b[:showBody]
	}
	var pretty bytes.Buffer
	switch {
	case json.Valid(b) && json.Indent(&pretty, b, "", "  ") == nil:
		a.Body = pretty.String()
	case utf8.Valid(b) || strings.HasPrefix(a.Type, "text/"):
		a.Body = strings.ToValidUTF8(string(b), "?")
	default:
		a.Body = plural(len(b), "byte", "bytes") + " that are no text"
	}
	return a, nil
}
