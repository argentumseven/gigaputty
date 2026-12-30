package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/textstream"
)

// The local interface lets programs on this computer, such as playbooks and
// scripts, use the terminals. It is off until the user switches it on, listens
// on the loopback address only and wants a token. Web pages cannot use it.

const defaultAPIPort = 47822

type localAPI struct {
	mu       sync.Mutex
	server   *http.Server
	listener net.Listener
	address  string
	problem  string

	saving   sync.Mutex
	asking   sync.Mutex
	revision atomic.Uint64 // invalidate grants when sessions or the API token change
}

// APIView is the state of the local interface.
type APIView struct {
	model.LocalAPI
	Token   bool   `json:"token"` // whether there is one
	Address string `json:"address"`
	Problem string `json:"problem,omitempty"`
}

func (a *App) apiView(v model.LocalAPI) APIView {
	l := &a.links.api
	l.mu.Lock()
	defer l.mu.Unlock()
	out := APIView{LocalAPI: v, Token: v.Hash != "", Address: l.address, Problem: l.problem}
	out.Hash, out.Port = "", orN(v.Port, defaultAPIPort)
	return out
}

// APIChange switches parts of the local interface. What is missing stays.
type APIChange struct {
	On    *bool `json:"on,omitempty"`
	Port  *int  `json:"port,omitempty"`
	Open  *bool `json:"open,omitempty"`
	Read  *bool `json:"read,omitempty"`
	Send  *bool `json:"send,omitempty"`
	Files *bool `json:"files,omitempty"`
}

// SetLocalAPI changes what programs on this computer may do.
func (a *App) SetLocalAPI(c APIChange) error {
	if err := a.allowed("localAPI"); err != nil && c.On != nil && *c.On {
		return err
	}
	return a.changeAPI(func(v *model.LocalAPI) error {
		for _, x := range []struct{ to, from *bool }{{&v.On, c.On}, {&v.Open, c.Open}, {&v.Read, c.Read}, {&v.Send, c.Send}, {&v.Files, c.Files}} {
			if x.from != nil {
				*x.to = *x.from
			}
		}
		if c.Port != nil {
			if v.Port = *c.Port; v.Port < 1024 || v.Port > 65535 {
				return errors.New("the port has to be between 1024 and 65535")
			}
		}
		if v.On && v.Hash == "" {
			return errors.New("make a token first")
		}
		return nil
	})
}

// changeAPI makes one change after the other and starts the server anew.
func (a *App) changeAPI(change func(v *model.LocalAPI) error) error {
	a.links.api.saving.Lock()
	defer a.links.api.saving.Unlock()
	v, err := a.store.Automation()
	if err != nil {
		return err
	}
	was := v.API.On
	if err := change(&v.API); err != nil {
		return err
	}
	if err := a.store.SaveLocalAPI(v.API); err != nil {
		return err
	}
	if v.API.On != was {
		a.note(Activity{Source: "Local API", What: map[bool]string{true: "Switched on", false: "Switched off"}[v.API.On]})
	}
	a.startAPI()
	return a.changed("automation", nil)
}

// NewAPIToken makes a token, which is shown only once. The one before it is
// not valid any more.
func (a *App) NewAPIToken() (string, error) {
	b := make([]byte, 32)
	rand.Read(b)
	token := "gp_" + hex.EncodeToString(b)
	h := sha256.Sum256([]byte(token))
	err := a.changeAPI(func(v *model.LocalAPI) error { v.Hash = hex.EncodeToString(h[:]); return nil })
	if err != nil {
		return "", err
	}
	a.note(Activity{Source: "Local API", What: "New token"})
	return token, nil
}

func (a *App) stopAPI() {
	l := &a.links.api
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.server != nil {
		l.server.Close()
		l.listener.Close() // Serve may not have it yet
	}
	l.server, l.address, l.problem = nil, "", ""
}

func (a *App) startAPI() {
	a.stopAPI()
	a.links.api.revision.Add(1)
	v, err := a.store.Automation()
	if err != nil || a.allowed("localAPI") != nil || !v.API.On || v.API.Hash == "" {
		return
	}
	l := &a.links.api
	l.mu.Lock()
	defer l.mu.Unlock()
	port := orN(v.API.Port, defaultAPIPort)
	var ln net.Listener
	for try := range 60 { // a program that was just started may hold the port for a moment
		if ln, err = net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port))); err == nil {
			break
		}
		time.Sleep(time.Duration(min(try, 10)) * time.Millisecond)
	}
	if err != nil {
		l.problem = fmt.Sprintf("port %d is used by another program", port)
		return
	}
	s := &http.Server{Handler: a.apiHandler(v.API, port), ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 1 << 16}
	l.server, l.listener, l.address = s, ln, "http://"+ln.Addr().String()+"/v1"
	go s.Serve(ln)
}

type apiError struct {
	status int
	text   string
}

func (e *apiError) Error() string { return e.text }

var errRefused = refuse(http.StatusForbidden, "the user did not allow it")

func refuse(status int, text string) error { return &apiError{status, text} }

// A grant must never survive a reconnect, reclassification or token change.
type apiScope struct {
	gen      int
	revision uint64
}

type apiCall struct {
	a   *App
	r   *http.Request
	may model.LocalAPI
	apiScope
	log Activity
}

func (a *App) apiHandler(may model.LocalAPI, port int) http.Handler {
	hosts := []string{"127.0.0.1:" + strconv.Itoa(port), "localhost:" + strconv.Itoa(port)}
	want, _ := hex.DecodeString(may.Hash)
	mux := http.NewServeMux()
	handle := func(pattern string, allowed bool, what string, fn func(c *apiCall) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			c := &apiCall{a: a, r: r, may: may, log: Activity{Source: "Local API", What: what}}
			var out any
			err := refuse(http.StatusForbidden, "this is switched off: "+what)
			if allowed {
				out, err = fn(c)
			}
			if what != "" {
				if err != nil {
					c.log.Failed = !errors.Is(err, errRefused)
					c.log.Result = "Failed"
				}
				a.note(c.log)
			}
			status := http.StatusOK
			if err != nil {
				var e *apiError
				status = http.StatusBadRequest
				if errors.As(err, &e) {
					status = e.status
				}
				out = map[string]string{"error": err.Error()}
			}
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(out)
		})
	}
	handle("GET /v1/{$}", true, "", func(*apiCall) (any, error) {
		return map[string]any{"program": "GigaPuTTY", "version": Version, "open": may.Open, "read": may.Read, "send": may.Send, "files": may.Files}, nil
	})
	handle("GET /v1/sessions", may.Open, "", (*apiCall).sessions)
	handle("GET /v1/tabs", may.Open || may.Read || may.Send, "", (*apiCall).tabs)
	handle("POST /v1/tabs", may.Open, "Open a session", (*apiCall).open)
	handle("DELETE /v1/tabs/{tab}", may.Open, "Close a session", (*apiCall).close)
	handle("GET /v1/tabs/{tab}/output", may.Read, "", (*apiCall).output)
	handle("POST /v1/tabs/{tab}/send", may.Send, "Send text", (*apiCall).send)
	handle("POST /v1/tabs/{tab}/run", may.Send && may.Read, "Run a command", (*apiCall).run)
	handle("POST /v1/tabs/{tab}/upload", may.Files, "Upload files", func(c *apiCall) (any, error) { return c.copy(true) })
	handle("POST /v1/tabs/{tab}/download", may.Files, "Download files", func(c *apiCall) (any, error) { return c.copy(false) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		io.WriteString(w, `{"error":"there is nothing here"}`)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		// A web page could reach this address, by its number or by a name of its own.
		if r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" || r.Host != hosts[0] && r.Host != hosts[1] {
			http.Error(w, `{"error":"not for web pages"}`, http.StatusForbidden)
			return
		}
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if h := sha256.Sum256([]byte(strings.TrimSpace(token))); subtle.ConstantTimeCompare(h[:], want) != 1 {
			time.Sleep(200 * time.Millisecond)
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, `{"error":"the token is missing or wrong"}`, http.StatusUnauthorized)
			return
		}
		if a.vault.Profile.ScreenLocked() {
			http.Error(w, `{"error":"GigaPuTTY is locked"}`, http.StatusLocked)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		mux.ServeHTTP(w, r)
	})
}

func (c *apiCall) body(v any) error {
	d := json.NewDecoder(c.r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return refuse(http.StatusBadRequest, "the body cannot be read: "+err.Error())
	}
	return nil
}

func (c *apiCall) tab() (*Tab, *model.Session, error) {
	t, err := c.a.tab(c.r.PathValue("tab"))
	if err != nil {
		return nil, nil, refuse(http.StatusNotFound, "there is no such tab")
	}
	if t.private {
		return nil, nil, refuse(http.StatusNotFound, "there is no such tab")
	}
	t.mu.Lock()
	s, life := t.session, t.life
	c.apiScope = t.apiScope()
	t.mu.Unlock()
	c.r = c.r.WithContext(bindAttempt(c.r.Context(), t, life))
	c.log.Target = or(s.Name, s.Host)
	return t, &s, nil
}

// Caller holds t.mu.
func (t *Tab) apiScope() apiScope {
	return apiScope{t.gen, t.app.links.api.revision.Load()}
}

// production also knows a device that was opened by its address.
func (a *App) production(s *model.Session) bool {
	return s.Production || a.markedProduction(s)
}

// markedProduction looks for a saved session that marks this device. What
// cannot be read counts as marked.
func (a *App) markedProduction(s *model.Session) bool {
	tree, err := a.store.Sessions()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(tree.Sessions, func(x model.Session) bool {
		return x.Production && (x.ID == s.ID && x.ID != "" || x.Host != "" && strings.EqualFold(x.Host, s.Host))
	})
}

// allow asks the user before something is done with a production session.
func (c *apiCall) allow(tab string, s *model.Session, what, code string) error {
	if !c.a.production(s) {
		return nil
	}
	return c.confirm(tab, s, what, code)
}

func (c *apiCall) confirm(tab string, s *model.Session, what, code string) error {
	c.a.links.api.asking.Lock()
	defer c.a.links.api.asking.Unlock()
	ok := false
	err := c.a.ask(c.r.Context(), tab, "confirm", map[string]any{
		"title": "Let a program " + what + "?", "text": or(s.Name, s.Host) + " is a production session. A program on this computer asks for this with the token of the local API.", "code": code, "ok": "Allow", "danger": true,
	}, &ok)
	if err != nil || !ok {
		return errRefused
	}
	return nil
}

func (c *apiCall) sessions() (any, error) {
	tree, err := c.a.store.Sessions()
	out := []map[string]any{}
	for _, x := range tree.Sessions {
		out = append(out, map[string]any{"id": x.ID, "name": x.Name, "folder": x.Folder, "host": x.Host, "port": x.Port, "protocol": x.Protocol, "tags": x.Tags, "production": x.Production, "criticality": x.Criticality})
	}
	return out, err
}

func describe(t *Tab) map[string]any {
	i := t.info()
	return map[string]any{"id": t.ID, "name": i.Session.Name, "session": i.Session.ID, "host": i.Session.Host, "protocol": i.Session.Protocol, "state": i.State, "error": i.Error, "production": i.Session.Production, "criticality": i.Session.Criticality}
}

func (c *apiCall) tabs() (any, error) {
	c.a.mu.Lock()
	list := make([]*Tab, 0, len(c.a.tabs))
	for _, t := range c.a.tabs {
		list = append(list, t)
	}
	c.a.mu.Unlock()
	out := []map[string]any{}
	for _, t := range list {
		if !t.private {
			out = append(out, describe(t))
		}
	}
	return out, nil
}

// parseAddress reads ssh://user@host:port. Only protocols of the network are
// possible, nothing that runs a program here.
func parseAddress(text string) (*model.Session, error) {
	if !strings.Contains(text, "://") {
		text = "ssh://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("expected an address like ssh://user@host:22")
	}
	if _, ok := u.User.Password(); ok || strings.ContainsAny(u.User.Username(), ":\n\r") {
		return nil, errors.New("do not put a password in an address")
	}
	switch u.Scheme {
	case model.ProtoSSH, model.ProtoTelnet, model.ProtoTelnetS, model.ProtoRaw, model.ProtoRlogin, model.ProtoSFTP, model.ProtoSCP:
	default:
		return nil, errors.New("the protocol " + u.Scheme + " is not possible here")
	}
	port, err := strconv.Atoi(u.Port())
	if strings.HasSuffix(u.Host, ":") || u.Port() != "" && (err != nil || port < 1 || port > 65535) {
		return nil, errors.New("port must be between 1 and 65535")
	}
	return &model.Session{Name: u.Hostname(), Protocol: u.Scheme, Host: u.Hostname(), Port: port, Username: u.User.Username()}, nil
}

func (c *apiCall) open() (any, error) {
	var in struct {
		Session string  `json:"session"`
		Address string  `json:"address"`
		Timeout float64 `json:"timeout"`
	}
	if err := c.body(&in); err != nil {
		return nil, err
	}
	var s *model.Session
	var err error
	if in.Session != "" {
		if s, err = c.a.sessionByName(in.Session); err != nil {
			return nil, refuse(http.StatusNotFound, err.Error())
		}
	} else if s, err = parseAddress(in.Address); err != nil {
		return nil, err
	}
	c.log.Target = or(s.Name, s.Host)
	if err := c.allow("", s, "open "+c.log.Target, ""); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(c.r.Context(), msOr(in.Timeout, time.Minute))
	defer cancel()
	t, err := c.a.openTab(ctx, s)
	if t == nil {
		return nil, err
	}
	return describe(t), err
}

func (c *apiCall) close() (any, error) {
	t, s, err := c.tab()
	if err != nil {
		return nil, err
	}
	if err := c.allow(t.ID, s, "close "+c.log.Target, ""); err != nil {
		return nil, err
	}
	if !c.a.closeTab(t, &c.apiScope) {
		return nil, errNotConnected
	}
	return map[string]bool{"ok": true}, nil
}

func (c *apiCall) output() (any, error) {
	t, s, err := c.tab()
	if err != nil {
		return nil, err
	}
	q := c.r.URL.Query()
	var pos textstream.Pos
	if q.Has("since") {
		line, col, ok := strings.Cut(q.Get("since"), ":")
		var e1, e2 error
		pos.Line, e1 = strconv.Atoi(line)
		pos.Col, e2 = strconv.Atoi(col)
		if !ok || e1 != nil || e2 != nil || pos.Line < 0 || pos.Col < 0 {
			return nil, refuse(http.StatusBadRequest, "since must be a nonnegative line:column pair")
		}
	}
	t.mu.Lock()
	approved := t.readApproval != nil && *t.readApproval == c.apiScope
	t.mu.Unlock()
	needsApproval := !approved && c.a.production(s)
	if needsApproval {
		if err := c.confirm(t.ID, s, "read the output of "+c.log.Target, ""); err != nil {
			return nil, err
		}
	}
	mark := t.stream.Mark()
	text := ""
	if q.Has("since") {
		text = t.stream.Since(pos)
	} else {
		n, _ := strconv.Atoi(q.Get("lines"))
		text = t.stream.Tail(orN(max(n, 0), 200))
	}
	t.mu.Lock()
	if t.closed || t.apiScope() != c.apiScope {
		t.mu.Unlock()
		return nil, errNotConnected
	}
	// Keep logging separate. An ordinary read never authorizes a later one.
	if needsApproval {
		scope := c.apiScope
		t.readApproval = &scope
	}
	logRead := needsApproval || t.readLogged == nil || *t.readLogged != c.apiScope
	if logRead {
		scope := c.apiScope
		t.readLogged = &scope
	}
	state := t.state
	t.mu.Unlock()
	if logRead {
		c.log.What = "Read the output"
		c.a.note(c.log)
	}
	return map[string]any{"text": text, "next": fmt.Sprintf("%d:%d", mark.Line, mark.Col), "state": state}, nil
}

func (c *apiCall) send() (any, error) {
	t, s, err := c.tab()
	if err != nil {
		return nil, err
	}
	var in struct {
		Text  string `json:"text"`
		Enter *bool  `json:"enter"`
	}
	if err := c.body(&in); err != nil {
		return nil, err
	}
	if t.info().State != "open" {
		return nil, refuse(http.StatusConflict, "this session is not connected")
	}

	if err := c.allow(t.ID, s, "send this to "+c.log.Target, in.Text); err != nil {
		return nil, err
	}
	text := strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(in.Text)
	if in.Enter == nil || *in.Enter {
		text = strings.TrimSuffix(text, "\r") + "\r"
	}
	return map[string]bool{"ok": true}, t.send(c.r.Context(), text)
}

var asksSecret = regexp.MustCompile(`(?i)(passwor[dt]|passphrase|passcode|secret|kennwort|contrase|\bpin|token|\bkey)[^:]{0,60}[:?>]?\s*$`)

func (c *apiCall) run() (any, error) {
	t, s, err := c.tab()
	if err != nil {
		return nil, err
	}
	var in struct {
		Command string  `json:"command"`
		Prompt  string  `json:"prompt"` // pattern of the prompt that ends it
		Timeout float64 `json:"timeout"`
	}
	if err := c.body(&in); err != nil {
		return nil, err
	}
	if t.info().State != "open" {
		return nil, refuse(http.StatusConflict, "this session is not connected")
	}

	if err := c.allow(t.ID, s, "run this on "+c.log.Target, in.Command); err != nil {
		return nil, err
	}
	pats := []pattern{}
	if in.Prompt != "" {
		pats = append(pats, pattern{Text: in.Prompt})
	}
	var raw []json.RawMessage
	for _, v := range []any{in.Command, pats, in.Timeout} {
		b, _ := json.Marshal(v)
		raw = append(raw, b)
	}
	out, err := (&scriptAPI{a: c.a, t: t}).call(c.r.Context(), "term.run", raw)
	return map[string]any{"output": out}, err
}

func (c *apiCall) copy(up bool) (any, error) {
	t, s, err := c.tab()
	if err != nil {
		return nil, err
	}
	var in struct {
		Files  []string `json:"files"`
		Folder string   `json:"folder"`
		Exists string   `json:"exists"` // rename, overwrite, skip
	}
	if err := c.body(&in); err != nil {
		return nil, err
	}
	if len(in.Files) == 0 || in.Folder == "" {
		return nil, refuse(http.StatusBadRequest, `files and folder are needed, like {"files": ["/tmp/a"], "folder": "/home/ops"}`)
	}
	what := "download files from "
	if up {
		what = "upload files to "
	}

	if err := c.allow(t.ID, s, what+c.log.Target, strings.Join(in.Files, "\n")+"\n→ "+in.Folder); err != nil {
		return nil, err
	}
	j, err := c.a.copyFiles(t.ID, up, in.Files, in.Folder, in.Exists, c.gen)
	if err != nil {
		return nil, err
	}
	select {
	case <-j.ended:
	case <-c.r.Context().Done():
		j.cancel()
		<-j.ended
	}
	if j.State != "done" {
		return nil, errors.New(or(j.Error, "stopped"))
	}
	return map[string]bool{"ok": true}, nil
}
