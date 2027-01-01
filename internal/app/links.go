package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// links holds what the program knows about the tools it is connected to.
type links struct {
	http *http.Client

	mu        sync.Mutex
	open      map[string]*link
	health    map[string]Health
	tried     map[string]time.Time // last refresh by itself
	schedules bool                 // this process only. A portable profile can move between networks.
	logins    map[string]fetchedLogin

	trust   sync.Mutex // one question about a certificate at a time
	trusted map[string]time.Time

	toolsMu sync.Mutex
	tools   map[string]toolClient
	moreMu  sync.Mutex
	more    []toolClient   // for servers that limit what runs on one connection
	leaving sync.WaitGroup // what is still to end in a cluster
	looking sync.Map
	got     sync.Map

	plans  map[string]*automation.Configurations // independent of authenticated links
	runsMu sync.Mutex
	runs   []*keptRun // the latest first

	logMu sync.Mutex
	api   localAPI
}

func (a *App) startLinks() {
	l := &a.links
	l.plans = map[string]*automation.Configurations{}
	a.recoverPlans()
	l.open, l.health, l.logins = map[string]*link{}, map[string]Health{}, map[string]fetchedLogin{}
	l.tried, l.trusted, l.tools = map[string]time.Time{}, map[string]time.Time{}, map[string]toolClient{}
	l.http = &http.Client{Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, DialTLSContext: a.dialTLS, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute, ResponseHeaderTimeout: 90 * time.Second,
	}}
	a.startAPI()
	go func() {
		wait := time.NewTimer(10 * time.Second)
		defer wait.Stop()
		for {
			select {
			case <-a.ctx.Done():
				return
			case <-wait.C:
				a.refreshDue()
				wait.Reset(time.Minute)
			}
		}
	}()
}

func (a *App) stopLinks() {
	left := make(chan struct{})
	go func() { a.links.leaving.Wait(); close(left) }()
	select {
	case <-left:
	case <-time.After(3 * time.Second): // a cluster that does not answer
	}
	a.stopAPI()
	a.links.toolsMu.Lock()
	defer a.links.toolsMu.Unlock()
	for _, c := range a.links.tools {
		c.client.Close()
	}
	clear(a.links.tools)
	a.links.moreMu.Lock()
	defer a.links.moreMu.Unlock()
	for _, c := range a.links.more {
		c.client.Close()
	}
	a.links.more = nil
	a.links.http.CloseIdleConnections()
}

type quietKey struct{}

// quietly marks work that nobody waits for. It must not ask questions.
func quietly(ctx context.Context) context.Context { return context.WithValue(ctx, quietKey{}, true) }
func quiet(ctx context.Context) bool              { return ctx.Value(quietKey{}) != nil }

// dialTLS trusts an unknown certificate the way SSH trusts host keys: after
// the user has seen it once.
func (a *App) dialTLS(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(port)
	nc, err := (&net.Dialer{Timeout: 15 * time.Second}).DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	o := &transport.Options{Session: &model.Session{Protocol: model.ProtoRaw, Host: host, Port: n}, Prompter: &certificates{prompter{a: a}}, Hosts: a.hosts}
	return transport.TLSClient(ctx, o, nc)
}

type certificates struct{ prompter }

func (c *certificates) HostKey(ctx context.Context, q transport.HostKeyQuestion) (transport.Decision, error) {
	if quiet(ctx) {
		return transport.Reject, errors.New("the certificate of " + q.Host + " is not trusted yet")
	}
	l, key := &c.a.links, q.Host+" "+q.SHA256
	l.trust.Lock()
	defer l.trust.Unlock()
	switch t, ok := l.trusted[key]; {
	case ok && t.IsZero():
		return transport.Once, nil
	case ok && time.Since(t) < 5*time.Second: // the same question of a request beside it
		return transport.Reject, nil
	}
	d, err := c.prompter.HostKey(ctx, q)
	if err != nil || d == transport.Reject {
		l.trusted[key] = time.Now()
	} else {
		l.trusted[key] = time.Time{}
	}
	return d, err
}

func secretKey(connection string) string { return "connection:" + connection + ":secret" }

// link is a connection that is ready to use.
type link struct {
	model.Connection
	secret    string
	inventory automation.Inventory
	ansible   automation.Ansible
	terraform automation.Terraform
	vault     *automation.SecretStore

	mu    sync.Mutex
	hosts []automation.Host // for the editor of filters
	at    time.Time
}

// kindNames are for messages.
var kindNames = map[string]string{
	model.ConnAnsible: "Ansible", model.ConnTerraform: "Terraform", model.ConnNetBox: "NetBox", model.ConnAWS: "AWS", model.ConnProxmox: "Proxmox", model.ConnKubernetes: "Kubernetes", model.ConnVault: "Vault",
}

func (a *App) connection(id string) (model.Connection, error) {
	v, err := a.store.Automation()
	if err != nil {
		return model.Connection{}, err
	}
	for _, c := range v.Connections {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Connection{}, errors.New("this connection does not exist any more")
}

// needsSecret tells whether a connection signs in somewhere by itself.
func needsSecret(c *model.Connection) bool {
	return c.URL != "" || c.Kind == model.ConnAWS && c.Username != ""
}

// link prepares a connection and asks for its token if that is not stored.
func (a *App) link(ctx context.Context, id string) (*link, error) {
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	if err := a.allowed("automation"); err != nil {
		return nil, err
	}
	locks := a.locks.Load()
	c, err := a.connection(id)
	if err != nil {
		return nil, err
	}
	name := or(c.Name, kindNames[c.Kind])
	secret := ""
	if needsSecret(&c) {
		ok := false
		if quiet(ctx) {
			secret, ok, err = a.vault.Lookup(secretKey(id))
			if err != nil {
				return nil, err
			}
		} else {
			secret, ok = secrets{a.vault, a, "", nil}.Get(secretKey(id))
		}
		// Reading it can wait for a passphrase. A token that was saved along
		// with another address meanwhile is not for the one from before.
		if now, err := a.connection(id); err != nil {
			return nil, err
		} else if !same(now, c) {
			return nil, errors.New(name + " was changed meanwhile. Try again to use the new settings")
		}
		if !ok {
			if quiet(ctx) {
				return nil, errors.New("the token is not stored")
			}
			ask := "Token"
			if c.Username != "" && c.Kind != model.ConnProxmox {
				ask = "Password for " + c.Username
			}
			v, save, err := (&prompter{a: a}).Secret(ctx, transport.SecretQuestion{Title: name, Prompt: ask, CanSave: true})
			if err != nil {
				return nil, err
			}
			if secret = v; save {
				if err := a.keep(ctx, "", secretKey(id), v); err != nil {
					return nil, err
				}
			} else {
				a.vault.Remember(secretKey(id), v)
			}
		}
	}
	a.links.mu.Lock()
	defer a.links.mu.Unlock()
	if l := a.links.open[id]; l != nil && same(l.Connection, c) && l.secret == secret {
		return l, nil
	}
	l := &link{Connection: c, secret: secret}
	if err := a.build(l, name); err != nil {
		return nil, err
	}
	if locks == a.locks.Load() { // otherwise the token must not stay
		a.links.open[id] = l
	}
	return l, nil
}

func same(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return bytes.Equal(x, y)
}

func (a *App) build(l *link, name string) error {
	run, err := a.runner(l.On)
	if err != nil && l.URL == "" && l.Kind != model.ConnVault {
		return err
	}
	if l.URL == "" {
		switch l.Kind {
		case model.ConnAnsible:
			l.ansible = &automation.Playbooks{Run: run, Dir: l.Dir, Inventory: l.Inventory, Tool: l.Tool}
			l.inventory = l.ansible
		case model.ConnTerraform:
			c := a.links.plans[l.ID]
			if c == nil {
				c = &automation.Configurations{Run: run, Dir: l.Dir, Tool: l.Tool}
				if l.On == "" {
					c.Track = a.trackPlan(l.Dir)
				}
				a.links.plans[l.ID] = c
			}
			l.terraform = c
			l.inventory = l.terraform
		case model.ConnAWS:
			l.inventory = &automation.AWS{HTTP: a.links.http, KeyID: l.Username, Secret: l.secret, Regions: automation.Regions(l.Regions), Run: run, Tool: l.Tool, Profile: l.Profile}
		case model.ConnKubernetes:
			l.inventory = kubeOf(&l.Connection, run)
		default:
			return errors.New("enter the address of " + name)
		}
		return nil
	}
	c, err := automation.NewClient(name, l.URL, a.links.http)
	if err != nil {
		return err
	}
	switch l.Kind {
	case model.ConnAnsible:
		l.ansible = automation.NewAWX(c, l.Username, l.secret)
		l.inventory = l.ansible
	case model.ConnTerraform:
		l.terraform = automation.NewTFE(c, l.Org, l.secret)
		l.inventory = l.terraform
	case model.ConnNetBox:
		l.inventory = automation.NewNetBox(c, l.secret)
	case model.ConnProxmox:
		l.inventory = automation.NewProxmox(c, l.Username, l.secret)
	case model.ConnAWS:
		l.inventory = &automation.AWS{HTTP: a.links.http, KeyID: l.Username, Secret: l.secret, Regions: automation.Regions(l.Regions), Endpoint: strings.TrimRight(l.URL, "/")}
	case model.ConnVault:
		l.vault = automation.NewSecretStore(c, l.Namespace, l.Method, l.Username, l.secret)
	default:
		return errors.New("unknown kind of connection " + l.Kind)
	}
	return nil
}

// Health tells how a connection is doing.
type Health struct {
	State string `json:"state"` // ok, failed, unknown
	Text  string `json:"text"`
}

func (a *App) setHealth(id string, text string, err error) {
	h := Health{"ok", text}
	if errors.Is(err, transport.ErrCanceled) || errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		h = Health{"failed", err.Error()}
	}
	a.links.mu.Lock()
	if old := a.links.health[id]; err == nil && text == "" && old.State == "ok" {
		h.Text = old.Text
	}
	changed := a.links.health[id] != h
	a.links.health[id] = h
	a.links.mu.Unlock()
	if changed {
		a.changed("automation", nil)
	}
}

// ConnectionView is a connection with what the window shows about it.
type ConnectionView struct {
	model.Connection
	Secret bool      `json:"secret"` // whether its token is stored
	Health Health    `json:"health"`
	Found  int       `json:"found"`
	Looked time.Time `json:"looked,omitzero"`
	// Counts is the number of sessions in the folder of each fill.
	Counts []int `json:"counts"`
}

// RequestView is a web request with what is known about it.
type RequestView struct {
	model.Request
	Secret bool `json:"secret"`
}

// AutomationView is everything the Automation window needs at the start.
type AutomationView struct {
	Schedules   bool             `json:"schedules"`
	Connections []ConnectionView `json:"connections"`
	Requests    []RequestView    `json:"requests"`
	API         APIView          `json:"api"`
	WSL         bool             `json:"wsl"`
	Problem     string           `json:"problem,omitempty"`
}

func (a *App) Automation() AutomationView {
	if a.requireOpen() != nil {
		return AutomationView{}
	}
	v, err := a.store.Automation()
	out := AutomationView{Connections: []ConnectionView{}, Requests: []RequestView{}, API: a.apiView(v.API), WSL: hasWSL()}
	if err != nil {
		out.Problem = err.Error()
	}
	found := a.store.FoundAt()
	a.links.mu.Lock()
	defer a.links.mu.Unlock()
	out.Schedules = a.links.schedules
	for _, c := range v.Connections {
		f := found[c.ID]
		x := ConnectionView{Connection: c, Secret: a.vault.Has(secretKey(c.ID)), Health: a.links.health[c.ID], Found: len(f.Sessions), Looked: f.At, Counts: make([]int, len(c.Fills))}
		for i, fill := range c.Fills {
			for _, s := range f.Sessions {
				if fillFolder(&c, &s) == strings.Trim(fill.Folder, "/") {
					x.Counts[i]++
				}
			}
		}
		if x.Health.State == "" {
			x.Health.State = "unknown"
		}
		out.Connections = append(out.Connections, x)
	}
	for _, r := range v.Requests {
		out.Requests = append(out.Requests, RequestView{r, a.vault.Has(requestKey(r.ID))})
	}
	return out
}

// fillFolder is the folder that a session was put into. Each namespace has one
// of its own inside of that.
func fillFolder(c *model.Connection, s *model.Session) string {
	if i := strings.LastIndexByte(s.Folder, '/'); c.Kind == model.ConnKubernetes {
		return s.Folder[:max(i, 0)]
	}
	return s.Folder
}

// SaveConnection stores a connection. A secret replaces the stored one, and an
// empty one removes it.
func (a *App) SaveConnection(c model.Connection, secret *string) (model.Connection, error) {
	if kindNames[c.Kind] == "" {
		return c, errors.New("unknown kind of connection " + c.Kind)
	}
	fresh := c.ID == ""
	if fresh {
		c.ID = store.NewID()
	}
	c.Name = or(strings.TrimSpace(c.Name), kindNames[c.Kind])
	if c.Kind == model.ConnKubernetes {
		if err := checkKube(&c); err != nil {
			return c, err
		}
		if fresh && len(c.Fills) == 0 { // all of it, which is what most want
			c.Fills = []model.Fill{{Folder: c.Name}}
		}
	}
	for i := range c.Fills {
		f := &c.Fills[i]
		if f.Folder = strings.Trim(strings.TrimSpace(f.Folder), "/"); f.Folder == "" {
			return c, errors.New("each row needs a folder")
		}
		if _, err := automation.ParseFilter(f.Filter); err != nil {
			return c, errors.New(f.Folder + ": " + err.Error())
		}
		if err := model.CheckCriticality(f.Criticality); err != nil {
			return c, errors.New(f.Folder + ": " + err.Error())
		}
	}
	for i := range c.Logins {
		l := &c.Logins[i]
		l.Folder, l.Path = strings.Trim(strings.TrimSpace(l.Folder), "/"), strings.Trim(strings.TrimSpace(l.Path), "/")
		if l.Path == "" {
			return c, errors.New("each rule needs a path")
		}
	}
	if c.URL = strings.TrimSpace(c.URL); c.URL != "" {
		if _, err := automation.NewClient(c.Name, c.URL, a.links.http); err != nil {
			return c, err
		}
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	old, _ := a.connection(c.ID)
	if old.Dir != c.Dir || old.On != c.On || old.URL != c.URL || old.Tool != c.Tool || old.Kind != c.Kind {
		if err := a.retirePlans(c.ID); err != nil {
			return c, err
		}
	}
	if err := a.editSecrets(map[string]*string{secretKey(c.ID): secret}, nil, func() error { return a.store.SaveConnection(c) }); err != nil {
		return c, err
	}
	a.links.mu.Lock()
	clear(a.links.logins)
	old.Fills, old.Logins, old.RefreshMin, old.Name = c.Fills, c.Logins, c.RefreshMin, c.Name
	if secret != nil || !same(old, c) {
		delete(a.links.open, c.ID)
		delete(a.links.health, c.ID)
	}
	a.links.mu.Unlock()
	if fresh {
		a.note(Activity{Source: c.Name, What: "Connection added", Target: or(c.URL, "command line")})
	}
	return c, a.changed("automation", nil)
}

// DeleteConnection removes a connection with the sessions it has found.
func (a *App) DeleteConnection(id string) error {
	c, err := a.connection(id)
	if err != nil {
		return err
	}
	a.configMu.Lock()
	defer a.configMu.Unlock()
	tree, err := a.store.Sessions()
	if err != nil {
		return err
	}
	var ids []string
	for _, s := range tree.Sessions {
		if s.Source == id {
			ids = append(ids, s.ID)
		}
	}
	if err := a.retirePlans(id); err != nil {
		return err
	}
	if err := a.removeSessions(ids, func() error { return a.store.DeleteConnection(id) }, secretKey(id)); err != nil {
		return err
	}
	a.links.mu.Lock()
	delete(a.links.open, id)
	delete(a.links.health, id)
	clear(a.links.logins)
	a.links.mu.Unlock()
	a.links.runsMu.Lock()
	a.links.runs = slices.DeleteFunc(a.links.runs, func(r *keptRun) bool { return r.link == id })
	a.links.runsMu.Unlock()
	a.note(Activity{Source: c.Name, What: "Connection deleted"})
	a.changed("sessions", nil)
	return a.changed("automation", nil)
}

// CheckConnection signs in and tells what is there. With quiet set it does
// not ask for anything.
func (a *App) CheckConnection(id string, quiet bool) (string, error) {
	ctx, cancel := context.WithTimeout(a.ctx, 3*time.Minute)
	defer cancel()
	if quiet {
		ctx = quietly(ctx)
	}
	l, err := a.link(ctx, id)
	if err != nil {
		if !quiet {
			a.setHealth(id, "", err)
		}
		return "", err
	}
	text := ""
	if l.vault != nil {
		text, err = l.vault.Check(ctx)
	} else {
		text, err = l.inventory.Check(ctx)
	}
	a.setHealth(id, text, err)
	return text, err
}

// use runs fn with a connection and notes how it went.
func use[T any](a *App, id string, fn func(ctx context.Context, l *link) (T, error)) (out T, err error) {
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	l, err := a.link(ctx, id)
	if err != nil {
		return out, err
	}
	out, err = fn(ctx, l)
	var s *automation.StatusError
	if err == nil {
		a.links.mu.Lock()
		known := a.links.health[id].State == "ok"
		a.links.mu.Unlock()
		if !known {
			a.setHealth(id, "", nil)
		}
	} else if !errors.As(err, &s) || s.Status == 401 || s.Status >= 500 {
		a.setHealth(id, "", err)
	}
	return out, err
}

// ---- inventories

// Attribute is something that filters can look at.
type Attribute struct {
	Name   string   `json:"name"`
	Values []string `json:"values"`
}

// Explored helps to write filters.
type Explored struct {
	Total      int         `json:"total"`
	Counts     []int       `json:"counts"` // of each fill, first come first served
	Samples    [][]string  `json:"samples"`
	Attributes []Attribute `json:"attributes"`
}

// Explore looks into an inventory and tells what the given fills would find.
func (a *App) Explore(id string, fills []model.Fill, fresh bool) (Explored, error) {
	return use(a, id, func(ctx context.Context, l *link) (e Explored, err error) {
		filters, err := parseFills(fills)
		if err != nil {
			return e, err
		}
		l.mu.Lock()
		defer l.mu.Unlock()
		if fresh || time.Since(l.at) > 5*time.Minute {
			var all []automation.Host
			if l.inventory == nil {
				return e, errors.New(l.Name + " has no list of devices")
			}
			// Nothing is wanted, only seen, so that no addresses are looked up.
			if _, err := l.inventory.Hosts(ctx, func(h *automation.Host) bool { all = append(all, *h); return false }); err != nil {
				return e, err
			}
			l.hosts, l.at = all, time.Now()
		}
		e.Total, e.Counts, e.Samples = len(l.hosts), make([]int, len(fills)), make([][]string, len(fills))
		values := map[string]map[string]bool{}
		for i := range l.hosts {
			h := &l.hosts[i]
			for k, vs := range h.Attrs {
				if values[k] == nil {
					values[k] = map[string]bool{}
				}
				if len(vs) > 0 && len(values[k]) < 200 {
					values[k][vs[0]] = true
					if k == "tag" || k == "group" {
						for _, v := range vs {
							values[k][v] = true
						}
					}
				}
			}
			if n := slices.IndexFunc(filters, func(f automation.Filter) bool { return f.Match(h) }); n >= 0 {
				if e.Counts[n]++; len(e.Samples[n]) < 5 {
					e.Samples[n] = append(e.Samples[n], h.Name)
				}
			}
		}
		for k, vs := range values {
			x := Attribute{Name: k}
			for v := range vs {
				x.Values = append(x.Values, v)
			}
			slices.Sort(x.Values)
			e.Attributes = append(e.Attributes, x)
		}
		slices.SortFunc(e.Attributes, func(a, b Attribute) int { return strings.Compare(a.Name, b.Name) })
		return e, nil
	})
}

func parseFills(fills []model.Fill) ([]automation.Filter, error) {
	out := make([]automation.Filter, len(fills))
	for i, f := range fills {
		var err error
		if out[i], err = automation.ParseFilter(f.Filter); err != nil {
			return nil, errors.New(or(f.Folder, "Row "+itoa(i+1)) + ": " + err.Error())
		}
	}
	return out, nil
}

// Refresh looks for sessions again and returns how many there are.
func (a *App) Refresh(id string) (int, error) { return a.look(a.ctx, id) }

func (a *App) look(ctx context.Context, id string) (int, error) {
	if _, busy := a.links.looking.LoadOrStore(id, true); busy {
		return 0, errors.New("this inventory is already refreshing")
	}
	defer a.links.looking.Delete(id)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	l, err := a.link(ctx, id)
	if err != nil {
		return 0, err
	}
	list, err := a.find(ctx, l)
	if err == nil {
		a.configMu.Lock()
		current, e := a.connection(id)
		switch {
		case ctx.Err() != nil:
			err = ctx.Err()
		case e != nil:
			err = e
		case !same(current, l.Connection):
			err = errors.New("this inventory changed during refresh. Refresh again")
		default:
			err = a.store.SetFound(id, list)
		}
		a.configMu.Unlock()
	}
	a.setHealth(id, "", err)
	e := Activity{Source: l.Name, What: "Sessions refreshed", Result: itoa(len(list)) + " found"}
	if err != nil {
		e.Failed, e.Result = true, err.Error()
	}
	if !quiet(ctx) || err != nil {
		a.note(e)
	}
	if err != nil {
		return 0, err
	}
	a.changed("sessions", nil)
	a.refresh()
	return len(list), a.changed("automation", nil)
}

func (a *App) find(ctx context.Context, l *link) ([]model.Session, error) {
	if l.inventory == nil {
		return nil, errors.New(l.Name + " has no list of devices")
	}
	filters, err := parseFills(l.Fills)
	if err != nil || len(filters) == 0 {
		return []model.Session{}, err
	}
	fill := func(h *automation.Host) int {
		return slices.IndexFunc(filters, func(f automation.Filter) bool { return f.Match(h) })
	}
	hosts, err := l.inventory.Hosts(ctx, func(h *automation.Host) bool { return fill(h) >= 0 })
	if err != nil {
		return nil, err
	}
	// What runs in a cluster counts as much as the server that leads there.
	over := model.Session{}
	if l.Kind == model.ConnKubernetes && l.On != "" {
		if s, err := a.session(l.On); err == nil {
			over = *s
		}
	}
	out := []model.Session{}
	for i := range hosts {
		if n := fill(&hosts[i]); n >= 0 {
			s := sessionOf(l, &hosts[i], &l.Fills[n])
			s.Production, s.Criticality = s.Production || over.Production, orN(s.Criticality, over.Criticality)
			out = append(out, s)
		}
	}
	return out, nil
}

// sessionOf makes a session for something that an inventory has found.
func sessionOf(l *link, h *automation.Host, f *model.Fill) model.Session {
	port, _ := strconv.Atoi(h.Addr["port"])
	s := model.Session{
		ID: l.ID + "-" + h.ID, Name: h.Name, Folder: f.Folder, Tags: h.Tags, Notes: h.Notes, Source: l.ID,
		Protocol: or(f.Protocol, model.ProtoSSH), Host: or(h.Addr[f.Address], h.Addr[""]), Port: orN(f.Port, port),
		Username: or(f.Username, h.Addr["user"]), CredentialID: f.CredentialID, ButtonBar: f.ButtonBar, Production: f.Production, Criticality: f.Criticality,
	}
	if s.Host == "" {
		s.Host = h.Name
	}
	if l.Kind == model.ConnKubernetes {
		kubeSession(l, h, f, &s)
	}
	if f.RuleSet != "" {
		s.Highlight = model.HighlightOptions{Mode: "sets", Sets: []model.RuleSet{{ID: f.RuleSet}}}
	}
	if s.Protocol == "ssm" { // a shell that the aws program opens, without an open port
		args := []string{"ssm", "start-session", "--target", h.Addr["id"], "--region", h.Addr["region"]}
		if l.Profile != "" {
			args = append(args, "--profile", l.Profile)
		}
		s.Protocol, s.Port, s.Local = model.ProtoLocal, 0, model.LocalOptions{Command: or(l.Tool, "aws"), Args: args}
	}
	return s
}

// SetInventorySchedules allows already configured intervals to run until
// the program exits. Loading a profile alone never grants that permission.
func (a *App) SetInventorySchedules(on bool) error {
	if on {
		if err := a.allowed("automation"); err != nil {
			return err
		}
	}
	a.links.mu.Lock()
	a.links.schedules = on
	a.links.mu.Unlock()
	if on {
		go a.refreshDue()
	}
	return a.changed("automation", nil)
}

// refreshDue looks again where that is due, without asking anything.
func (a *App) refreshDue() {
	a.links.mu.Lock()
	on := a.links.schedules
	a.links.mu.Unlock()
	if !on || a.requireOpen() != nil || a.allowed("automation") != nil {
		return
	}
	v, err := a.store.Automation()
	if err != nil {
		return
	}
	found := a.store.FoundAt()
	for _, c := range v.Connections {
		if c.RefreshMin <= 0 || len(c.Fills) == 0 {
			continue
		}
		every := time.Duration(c.RefreshMin) * time.Minute
		a.links.mu.Lock()
		due := a.links.schedules && time.Since(found[c.ID].At) >= every && time.Since(a.links.tried[c.ID]) >= min(every, 15*time.Minute)
		if due {
			a.links.tried[c.ID] = time.Now()
		}
		a.links.mu.Unlock()
		if !due {
			continue
		}
		a.look(quietly(a.ctx), c.ID)
	}
}

// ---- activity

// Activity is a line of the log: what was done with other tools, and by whom.
type Activity struct {
	Time   time.Time `json:"time"`
	Source string    `json:"source"` // connection, request or program
	What   string    `json:"what"`
	Target string    `json:"target,omitempty"`
	Result string    `json:"result,omitempty"`
	Failed bool      `json:"failed,omitempty"`
}

const maxLog = 2 << 20

func (a *App) logFile() string { return filepath.Join(a.store.Dir, "activity.log") }

func (a *App) note(e Activity) {
	// Source names, rendered targets and errors can contain arbitrary secrets.
	e.Time = time.Now()
	e.Target = ""
	if e.Source != "Local API" {
		e.Source = "Automation"
	}
	if e.What != "Web request" && e.What != "Sessions refreshed" || e.Failed {
		e.Result = ""
	}
	if e.Failed {
		e.Result = "Failed"
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	a.links.logMu.Lock()
	defer a.links.logMu.Unlock()
	if i, err := os.Stat(a.logFile()); err == nil && i.Size() > maxLog {
		os.Rename(a.logFile(), a.logFile()+".1")
	}
	if a.store.Profile == nil {
		var f *os.File
		f, err = os.OpenFile(a.logFile(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err == nil {
			_, err = f.Write(append(b, '\n'))
			err = errors.Join(err, f.Close())
		}
	} else {
		err = a.store.Profile.Update(a.logFile(), func(old []byte) ([]byte, error) { return append(append(old, b...), '\n'), nil })
	}
	if err != nil {
		a.shell.Emit("notice", map[string]any{"text": "Activity could not be saved: " + err.Error()})
		return
	}
	a.shell.Emit("activity", e)
}

// ActivityLog returns the latest entries, newest first.
func (a *App) ActivityLog(n int) ([]Activity, error) {
	a.links.logMu.Lock()
	defer a.links.logMu.Unlock()
	out := []Activity{}
	for _, name := range []string{a.logFile(), a.logFile() + ".1"} {
		b, err := a.store.Profile.Read(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
		for _, l := range slices.Backward(lines) {
			var e Activity
			if len(out) < n && json.Unmarshal(l, &e) == nil {
				out = append(out, e)
			}
		}
	}
	return out, nil
}
