package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func requestKey(id string) string { return "request:" + id + ":secret" }

var methods = regexp.MustCompile(`^[A-Z]{3,10}$`)

// SaveRequest stores a web request. A secret replaces the stored one, and an
// empty one removes it.
func (a *App) SaveRequest(r model.Request, secret *string) (model.Request, error) {
	if r.ID == "" {
		r.ID = store.NewID()
	}
	r.Name, r.URL = or(strings.TrimSpace(r.Name), "Web request"), strings.TrimSpace(r.URL)
	if r.Method = or(strings.ToUpper(strings.TrimSpace(r.Method)), http.MethodGet); !methods.MatchString(r.Method) {
		return r, errors.New(r.Method + " is no method")
	}
	if _, err := questions(&r); err != nil {
		return r, err
	}
	err := a.editSecrets(map[string]*string{requestKey(r.ID): secret}, nil, func() error { return a.store.SaveRequest(r) })
	return r, a.changed("automation", err)
}

func (a *App) DeleteRequest(id string) error {
	return a.changed("automation", a.editSecrets(removeSecrets(requestKey(id)), nil, func() error { return a.store.DeleteRequest(id) }))
}

// noBody tells whether the body of a request is not sent. It may still have the
// one that it had with another method.
func noBody(r *model.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// parts are the texts of a request that may contain tags.
func parts(r *model.Request) []string {
	list := []string{r.URL}
	if !noBody(r) {
		list = append(list, r.Body)
	}
	for _, h := range r.Headers {
		list = append(list, h.Value)
	}
	return list
}

func questions(r *model.Request) ([]macro.Question, error) {
	var out []macro.Question
	seen := map[string]bool{}
	for _, text := range parts(r) {
		m, err := macro.ParseTemplate(text)
		if err != nil {
			return nil, err
		}
		for _, q := range m.Questions {
			if !seen[q.Label] {
				seen[q.Label] = true
				out = append(out, q)
			}
		}
	}
	return out, nil
}

// noTab answers for the values of a session when there is none.
type noTab struct{ macro.Env }

func (noTab) Var(_ context.Context, name string) (string, error) {
	return "", errors.New("{{" + name + "}} needs an open session. Select one first")
}

func escapeURL(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

func escapeJSON(s string) string {
	b, _ := json.Marshal(s)
	return string(b[1 : len(b)-1])
}

// render fills in the values and makes the request.
func render(ctx context.Context, r *model.Request, env macro.Env, answers map[string]string, secret string) (*http.Request, string, error) {
	fill := func(text string, escape func(string) string) (string, error) {
		m, err := macro.ParseTemplate(text)
		if err != nil {
			return "", err
		}
		return m.Render(ctx, env, answers, escape)
	}
	header := http.Header{}
	for _, h := range r.Headers {
		v, err := fill(h.Value, func(s string) string { return s })
		if err != nil {
			return nil, "", err
		}
		if strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return nil, "", errors.New(h.Name + ": the value has more than one line")
		}
		if h.Name = strings.TrimSpace(h.Name); h.Name != "" {
			header.Add(h.Name, v)
		}
	}
	// A value at the very beginning is an address, others are a part of one.
	first := true
	at := strings.HasPrefix(r.URL, "{{")
	address, err := fill(r.URL, func(s string) string {
		if first && at {
			first = false
			return s
		}
		return escapeURL(s)
	})
	if err != nil {
		return nil, "", err
	}
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return nil, "", errors.New(address + " is no web address")
	}
	body := ""
	if !noBody(r) {
		start := strings.TrimSpace(r.Body)
		isJSON := strings.HasPrefix(start, "{") || strings.HasPrefix(start, "[")
		escape := func(s string) string { return s }
		if isJSON {
			escape = escapeJSON
		} else if strings.Contains(header.Get("Content-Type"), "form-urlencoded") {
			escape = url.QueryEscape
		}
		if body, err = fill(r.Body, escape); err != nil {
			return nil, "", err
		}
		if isJSON && !json.Valid([]byte(body)) {
			return nil, "", errors.New("the body is no valid JSON once the values are filled in. Texts need quotation marks around them")
		}
		if isJSON && header.Get("Content-Type") == "" {
			header.Set("Content-Type", "application/json")
		}
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u.String(), strings.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	req.Header = header
	switch secret = strings.TrimSpace(secret); r.Auth {
	case "bearer":
		header.Set("Authorization", "Bearer "+secret)
	case "basic":
		header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(r.AuthName+":"+secret)))
	case "header":
		if r.AuthName == "" {
			return nil, "", errors.New("enter the name of the header that takes the token")
		}
		header.Set(r.AuthName, secret)
	}
	return req, body, nil
}

// secretHeader are names of headers that sign in, and secretValue the values that
// come from the sign-in of a session or are typed hidden.
var (
	secretHeader = regexp.MustCompile(`(?i)auth|token|key|secret|cookie|pass|session|credential`)
	secretValue  = regexp.MustCompile(`\{\{\s*(password|enable|\?!)`)
	secretField  = regexp.MustCompile(`(?i)\b\w*(password|passwd|passphrase|token|secret|api_?key)\w*["']?\s*[:=]`)
)

// hasSecret reports whether a request signs in with something.
func hasSecret(r *model.Request) bool {
	if r.Auth != "" || secretField.MatchString(r.Body) || secretField.MatchString(r.URL) {
		return true
	}
	for _, h := range r.Headers {
		if secretHeader.MatchString(h.Name) {
			return true
		}
	}
	return slices.ContainsFunc(parts(r), secretValue.MatchString)
}

// Answered is an event with the answer to a web request.
type Answered struct {
	Request string             `json:"request"`
	Name    string             `json:"name"`
	Answer  *automation.Answer `json:"answer"`
	Error   string             `json:"error,omitempty"`
}

// SendRequest sends a stored web request with the values of a tab, which may
// be empty. The answer comes back and as an "answer" event for the window.
func (a *App) SendRequest(id, tab string) (*automation.Answer, error) {
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	if err := a.allowed("automation"); err != nil {
		return nil, err
	}
	v, err := a.store.Automation()
	if err != nil {
		return nil, err
	}
	for i := range v.Requests {
		if v.Requests[i].ID == id {
			return a.send(&v.Requests[i], tab)
		}
	}
	return nil, errors.New("this web request does not exist any more")
}

// sameRequest tells whether a request is still saved as it was read.
func (a *App) sameRequest(r *model.Request) error {
	v, err := a.store.Automation()
	if err != nil {
		return err
	}
	for i := range v.Requests {
		if v.Requests[i].ID == r.ID && !same(&v.Requests[i], r) {
			return errors.New(r.Name + " was changed meanwhile. Send it again to use the new settings")
		}
	}
	return nil
}

func (a *App) send(r *model.Request, tab string) (*automation.Answer, error) {
	qs, err := questions(r)
	if err != nil {
		return nil, err
	}
	var env macro.Env = noTab{}
	where, production := "", false
	if tab != "" {
		t, err := a.tab(tab)
		if err != nil {
			return nil, err
		}
		info := t.info()
		env, where, production = &macroEnv{t: t, web: true}, " for "+info.Session.Name, info.Guarded()
	}
	answers := map[string]string{}
	if len(qs) > 0 {
		if err := a.ask(a.ctx, tab, "macro", qs, &answers); err != nil {
			return nil, transport.ErrCanceled
		}
	}
	secret := ""
	if r.Auth != "" {
		ok := false
		secret, ok = (secrets{a.vault, a, tab, nil}).Get(requestKey(r.ID))
		// The questions above can stay open for long. A token that was saved
		// along with another address meanwhile is not for the one from before.
		if err := a.sameRequest(r); err != nil {
			return nil, err
		}
		if !ok {
			var save bool
			if secret, save, err = (&prompter{a: a, tab: tab}).Secret(a.ctx, transport.SecretQuestion{Title: r.Name, Prompt: "Token or password", CanSave: r.ID != ""}); err != nil {
				return nil, err
			}
			if save {
				if err := a.keep(a.ctx, tab, requestKey(r.ID), secret); err != nil {
					return nil, err
				}
			}
		}
	}
	req, body, err := render(a.ctx, r, env, answers, secret)
	if err != nil {
		return nil, err
	}
	if !automation.Encrypted(req.URL) {
		if hasSecret(r) {
			return nil, errors.New("this request holds a token or password, which http:// would send readable through the network. Use an address that begins with https://")
		}
		if err := a.allowed("insecureProtocols"); err != nil {
			return nil, err
		}
	}
	if r.Confirm || production {
		ok := false
		text := r.Method + " " + req.URL.String()
		if err := a.ask(a.ctx, tab, "confirm", map[string]any{"title": "Send " + r.Name + where + "?", "text": text, "code": body, "ok": "Send", "danger": production}, &ok); err != nil || !ok {
			return nil, transport.ErrCanceled
		}
	}
	answer, err := automation.Send(a.ctx, a.links.http, req)
	e := Activity{What: "Web request"}
	x := Answered{Request: r.ID, Name: r.Name, Answer: answer}
	if err != nil {
		e.Failed, e.Result, x.Error = true, err.Error(), err.Error()
	} else {
		e.Failed, e.Result = answer.Status >= 400, itoa(answer.Status)+" "+http.StatusText(answer.Status)
	}
	a.note(e)
	a.shell.Emit("answer", x)
	return answer, err
}
