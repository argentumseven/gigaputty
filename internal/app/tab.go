package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/fault"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/termlog"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/xfer"
)

const (
	flushAfter  = 8 * time.Millisecond
	flushSize   = 64 << 10
	maxUnacked  = 2 << 20 // the window is this far behind: stop sending
	maxBuffered = 1 << 20 // and this much waits: stop reading
)

// Tab is one terminal.
type Tab struct {
	readApproval, readLogged *apiScope // protected by mu
	temporary                bool
	alike                    bool // made by beside
	private                  bool
	maintenance              bool // one interactive SSH attempt, never part of a saved session
	supplied                 sync.Map
	// accepted are the server keys that were accepted once for the connection of
	// this tab. vouched come from the tab that this one was opened from, and count
	// for its first connection.
	accepted, vouched sync.Map
	kubeconfig        *string // of a terminal there, nil = not asked yet
	ID                string
	app               *App

	emitMu          sync.Mutex
	productionCheck string // under mu, never saved

	mu        sync.Mutex
	session   model.Session // frozen connection options until the next attempt
	pending   *model.Session
	life      context.Context
	deleted   bool
	settings  model.Settings
	term      model.TerminalOptions // session options over the global ones
	state     string                // new, connecting, open, closed
	status    string
	hint      bool // the status is something for the user to do
	err       string
	block     *transport.RevokedHostKey
	conn      transport.Conn
	connInfo  transport.Info
	cancel    context.CancelFunc
	abandon   func(error) // ends the attempt and says why
	from      *origin     // what the saved sessions of the attempt were
	cols      int
	rows      int
	detected  string
	bar       string // the buttons that fit, when the rules do not tell
	log       *termlog.Log
	since     time.Time
	lastSent  time.Time
	gen       int // connection attempts, so that old goroutines keep quiet
	closed    bool
	user      string   // the name given while connecting, when the session has none
	typedIn   sync.Map // keys of the passwords that a macro has asked for
	ended     bool     // the program or the server ended it in the usual way
	port      *xfer.Port
	halt      func() // stops the transfer of port
	recorder  *recorder
	reader    *capture.Terminal // reads along while a configuration is saved
	begun     string            // typed, but not sent off with Enter
	begunAt   int               // the line where that was
	onTyped   func()            // called when somebody types meanwhile
	sending   func()            // stops a text that goes out line by line
	told      time.Time         // when the user heard that keys do not get through
	spots     []history.Spot    // where in the stream something was typed
	kept      history.Keeper    // the commands
	run       string            // what this tab is called among the saved commands
	unsaved   string            // why they are not saved
	answering bool              // a login or password reply is being typed
	veil      veil              // who sees the output now
	late      string            // keys that wait until the veil is gone

	got sync.Map // user name and passwords from a vault server

	sendMu sync.Mutex // one writer at a time
	stream textstream.Stream
	enc    encoding.Encoding // nil = UTF-8

	outMu     sync.Mutex
	outClosed bool // protected by outMu
	outCond   *sync.Cond
	out       []byte
	unacked   int
	timer     bool
}

// TabInfo describes a tab for the user interface.
type TabInfo struct {
	ProductionCheck string `json:"productionCheck,omitempty"`

	Private    bool                      `json:"private,omitempty"`
	Temporary  bool                      `json:"temporary,omitempty"`
	Generation int                       `json:"generation"`
	Pending    *model.Session            `json:"pending,omitempty"`
	Deleted    bool                      `json:"deleted,omitempty"`
	Endpoint   string                    `json:"endpoint"`
	ID         string                    `json:"id"`
	Session    model.Session             `json:"session"`
	Terminal   model.TerminalOptions     `json:"terminal"`
	State      string                    `json:"state"`
	Status     string                    `json:"status,omitempty"`
	Hint       bool                      `json:"hint,omitempty"` // the status is something to do, as touching a security key
	Error      string                    `json:"error,omitempty"`
	Block      *transport.RevokedHostKey `json:"-"`
	Info       transport.Info            `json:"info"`
	Detected   string                    `json:"detected,omitempty"`
	Bar        string                    `json:"bar,omitempty"`       // the buttons that fit, when the rules do not tell
	Logging    string                    `json:"logging,omitempty"`   // path of the log
	Since      int64                     `json:"since,omitempty"`     // ms
	Files      bool                      `json:"files"`               // has a file browser
	Recording  bool                      `json:"recording,omitempty"` // what is typed becomes a macro
	Ended      bool                      `json:"ended,omitempty"`     // closed by its own program, as with exit
	Commands   string                    `json:"commands"`            // how long the commands of a device are kept
}

func (t *Tab) info() TabInfo {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := TabInfo{ID: t.ID, ProductionCheck: t.productionCheck, Private: t.private, Temporary: t.temporary, Generation: t.gen, Pending: t.pending, Deleted: t.deleted, Endpoint: endpoint(t.session), Session: t.session, Terminal: t.term, State: t.state, Status: t.status, Hint: t.hint && t.state == "connecting", Error: t.err, Block: t.block, Info: t.connInfo, Detected: t.detected, Bar: t.bar, Recording: t.recorder != nil, Ended: t.ended, Commands: t.keeps()}
	if t.log != nil {
		i.Logging = t.log.Path()
	}
	if !t.since.IsZero() {
		i.Since = t.since.UnixMilli()
	}
	switch t.conn.(type) {
	case *transport.SSHConn, *fileConn, *kubeShell:
		i.Files = true
	}
	return i
}

// emit tells the window how the tab is. One after the other: a state that was
// read earlier must not arrive later, or the window keeps showing it.
func (t *Tab) emit() {
	t.emitMu.Lock()
	defer t.emitMu.Unlock()
	t.app.shell.Emit("tab", t.info())
}

// SetHighlight changes what colors an open connection. One that is saved keeps
// it with its session instead, see EditSessions.
func (a *App) SetHighlight(id string, h model.HighlightOptions) error {
	t, err := a.tab(id)
	if err != nil {
		return err
	}
	t.mu.Lock()
	t.session.Highlight = h
	t.mu.Unlock()
	t.emit()
	return nil
}

func (a *App) tab(id string) (*Tab, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tabs[id]; t != nil {
		return t, nil
	}
	return nil, errors.New("this tab is closed")
}

// NewTab prepares a terminal for a saved session, or for s when id is empty.
// It connects once Start is called.
func (a *App) NewTab(id string, s *model.Session) (TabInfo, error) {
	return a.prepareTab(id, s, false)
}

// RestoreTab restores a workspace without connecting from a different
// computer or network. A normal Connect action starts the session.
func (a *App) RestoreTab(id string, s *model.Session) (TabInfo, error) {
	return a.prepareTab(id, s, true)
}

func (a *App) prepareTab(id string, s *model.Session, restored bool) (TabInfo, error) {
	if id != "" {
		found, err := a.session(id)
		if err != nil {
			return TabInfo{}, err
		}
		s = found
	}
	if s == nil {
		return TabInfo{}, errors.New("no session given")
	}
	return a.makeTab(*s, nil, tabMode{restored: restored})
}

// ConnectOnce keeps entered passwords scoped to one tab, including reconnects.
func (a *App) ConnectOnce(s model.Session, p Passwords, privateTab bool) (TabInfo, error) {
	if err := checkSession(&s); err != nil {
		return TabInfo{}, err
	}
	s.ID, s.Source = "", ""
	if p.Code != nil && *p.Code != "" {
		if _, err := a.TryCode(*p.Code); err != nil {
			return TabInfo{}, err
		}
	}
	return a.newTab(s, &p, privateTab)
}

func (a *App) newTab(s model.Session, p *Passwords, private bool) (TabInfo, error) {
	return a.makeTab(s, p, tabMode{private: private})
}

type tabMode struct {
	private, restored, maintenance bool
}

// MaintenanceSSH is a local desktop action. Only the first connection can
// request an exception. Neither saved sessions nor RPC can grant one.
func MaintenanceSSH(a *App, s model.Session) (TabInfo, error) {
	if !a.security.Strict() || s.Protocol != model.ProtoSSH || strings.TrimSpace(s.Host) == "" {
		return TabInfo{}, errors.New("maintenance requires a direct SSH-2 terminal in STIG hardening")
	}
	if err := a.admin.Check("oldEncryption"); err != nil {
		return TabInfo{}, err
	}
	if err := checkSession(&s); err != nil {
		return TabInfo{}, err
	}
	s.ID, s.Source, s.CredentialID = "", "", ""
	return a.makeTab(s, &Passwords{}, tabMode{private: true, maintenance: true})
}

func (a *App) makeTab(s model.Session, p *Passwords, mode tabMode) (TabInfo, error) {
	if err := a.requireOpen(); err != nil {
		return TabInfo{}, err
	}
	if a.security.Strict() {
		if err := a.mayConnect(&s); err != nil {
			return TabInfo{}, err
		}
	}
	s.NormalizeDeviceLabels()
	t := &Tab{ID: store.NewID(), app: a, session: s, temporary: p != nil, private: mode.private, maintenance: mode.maintenance, run: store.NewID(), state: "new", cols: 80, rows: 24}
	if mode.restored {
		t.state, t.status = "closed", "From last time, not connected"
	}
	if p != nil {
		for k, v := range passwordChanges(&s, *p) {
			if v != nil {
				t.supplied.Store(k, *v)
			}
		}
	}
	t.outCond = sync.NewCond(&t.outMu)
	t.stream.OnLine = t.onLine
	t.configure()
	// Register under the same lock as refresh so a concurrent edit cannot
	// miss a newly opened tab between checking and publishing it.
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	if s.ID == "" && !s.Production && s.Host != "" && s.Protocol != model.ProtoLocal {
		tree, err := a.store.Sessions()
		t.productionCheck = productionCheck(s, tree.Sessions, err)
	}
	a.mu.Lock()
	a.tabs[t.ID] = t
	a.mu.Unlock()
	return t.info(), nil
}

func (a *App) session(id string) (*model.Session, error) {
	tree, err := a.store.Sessions()
	if err != nil {
		return nil, err
	}
	for i := range tree.Sessions {
		if tree.Sessions[i].ID == id {
			return &tree.Sessions[i], nil
		}
	}
	return nil, errors.New("this session does not exist any more")
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func orN[T int | float64](a, b T) T {
	if a != 0 {
		return a
	}
	return b
}

func mergeTerminal(s, d model.TerminalOptions) model.TerminalOptions {
	return model.TerminalOptions{
		Type: or(s.Type, d.Type), Encoding: or(s.Encoding, d.Encoding), Scrollback: orN(s.Scrollback, d.Scrollback),
		FontFamily: or(s.FontFamily, d.FontFamily), FontSize: orN(s.FontSize, d.FontSize), LineHeight: orN(s.LineHeight, d.LineHeight), LetterSpacing: orN(s.LetterSpacing, d.LetterSpacing),
		Theme: or(s.Theme, d.Theme), CursorStyle: or(s.CursorStyle, d.CursorStyle), CursorBlink: or(s.CursorBlink, d.CursorBlink),
		Backspace: or(s.Backspace, d.Backspace), EnterSends: or(s.EnterSends, d.EnterSends), LocalEcho: or(s.LocalEcho, d.LocalEcho),
		ImplicitCR: or(s.ImplicitCR, d.ImplicitCR), CharDelayMs: orN(s.CharDelayMs, d.CharDelayMs), LineDelayMs: orN(s.LineDelayMs, d.LineDelayMs), Pace: or(s.Pace, d.Pace),
		PromptPattern: or(s.PromptPattern, d.PromptPattern), Timestamps: or(s.Timestamps, d.Timestamps),
		Commands: or(s.Commands, d.Commands),
	}
}

func charset(name string) encoding.Encoding {
	switch strings.ToLower(name) {
	case "", "utf-8", "utf8":
		return nil
	case "cp437", "ibm437":
		return charmap.CodePage437
	case "cp850", "ibm850":
		return charmap.CodePage850
	}
	e, err := htmlindex.Get(name)
	if err != nil {
		return nil
	}
	return e
}

// configure applies the session and global settings.
func (t *Tab) configure() {
	s := t.app.settings()
	t.mu.Lock()
	defer t.mu.Unlock()
	t.settings = s
	t.term = mergeTerminal(t.session.Terminal, s.Terminal)
	t.enc = charset(t.term.Encoding)
}

func endpoint(s model.Session) string {
	switch s.Protocol {
	case model.ProtoSerial:
		return s.Serial.Device
	case model.ProtoLocal:
		return s.Local.Command
	case model.ProtoKube:
		return s.Kube.Namespace + "/" + s.Kube.Workload
	}
	port := orN(s.Port, model.DefaultPort(or(s.Protocol, "ssh")))
	if port == 0 {
		return s.Host
	}
	return net.JoinHostPort(strings.Trim(s.Host, "[]"), itoa(port))
}

// relabel gives a live connection what the user calls its device and how it is
// marked, which needs no new connection. It must still be the same device. The
// labels of an inventory wait: it can name another device at that address.
func relabel(live, saved *model.Session) {
	if saved.Source != "" || live.Source != "" || !store.Covers(saved, live) || !same(live.SSH.Jump, saved.SSH.Jump) || !same(live.Proxy, saved.Proxy) {
		return
	}
	live.Name, live.Folder, live.Tags, live.Notes = saved.Name, saved.Folder, saved.Tags, saved.Notes
	live.Production, live.Criticality = saved.Production, saved.Criticality
}

// refresh reloads options after a change in the settings or the session.
func (a *App) refresh() {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	// Classifications also apply to tabs opened by address. Invalidate
	// old approvals, including requests pending while labels are updated.
	a.links.api.revision.Add(1)
	defer a.links.api.revision.Add(1)
	tree, err := a.store.Sessions()
	byID := make(map[string]*model.Session, len(tree.Sessions))
	for i := range tree.Sessions {
		x := &tree.Sessions[i]
		byID[x.ID] = x
	}
	settings := a.settings()
	for _, t := range a.allTabs() {
		t.mu.Lock()
		if t.state == "connecting" && t.from != nil && t.from.moved(tree.Sessions) {
			// It is on the way to a server that the session does not name any
			// more. A question of that server goes away with it.
			t.abandon(errSessionMoved)
		}
		before := t.keeps()
		if id := t.session.ID; id != "" && err == nil {
			x := byID[id]
			t.deleted = x == nil
			t.pending = nil
			if x != nil {
				if t.state == "new" {
					t.session = *x
				} else {
					// Display preferences may safely follow edits on a live terminal.
					t.session.Highlight, t.session.Color, t.session.ButtonBar = x.Highlight, x.Color, x.ButtonBar
					display := x.Terminal
					display.Encoding = t.session.Terminal.Encoding
					t.session.Terminal, t.session.Logging, t.session.KeepAlive = display, x.Logging, x.KeepAlive
					t.session.AutoReconnect = x.AutoReconnect
					relabel(&t.session, x)
					if !same(t.session, *x) {
						t.pending = x
					}
				}
			}
		}
		t.productionCheck = productionCheck(t.session, tree.Sessions, err)
		t.settings = settings
		encoding := t.term.Encoding
		t.term = mergeTerminal(t.session.Terminal, settings.Terminal)
		if t.state == "open" || t.state == "connecting" {
			t.term.Encoding = encoding
		} else {
			t.enc = charset(t.term.Encoding)
		}
		now, open := t.keeps(), t.state == "open"
		if now == keepOff {
			t.purge()
		}
		t.mu.Unlock()
		if now == keepSaved && before != keepSaved && open {
			a.memory.mu.Lock()
			a.memory.asked = false
			a.memory.mu.Unlock()
			go func() {
				t.readyToSave(a.ctx)
				t.mu.Lock()
				t.take(false)
				t.mu.Unlock()
				t.save()
			}()
		}
		t.emit()
	}
}

// Start connects a tab, or connects it again.
func (a *App) Start(tab string, cols, rows int) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	if cols > 0 && rows > 0 {
		t.mu.Lock()
		t.cols, t.rows = cols, rows
		t.stream.Resize(cols)
		t.mu.Unlock()
	}
	t.configure()
	t.mu.Lock()
	gen := t.gen
	t.mu.Unlock()
	go t.connect(0, gen)
	return nil
}

func (t *Tab) options(ctx context.Context) *transport.Options {
	t.mu.Lock()
	s, g, cols, rows, abandon, alike := t.session, t.settings, t.cols, t.rows, t.abandon, t.alike
	t.mu.Unlock()
	o, from := t.app.options(&s, &g, t.prompter(), &t.got, abandon)
	o.Cols, o.Rows = cols, rows
	if t.temporary {
		saved := o.Secrets
		if o.Secrets = t.tabSecrets(); alike {
			o.Secrets = besideSecrets{o.Secrets, saved}
		}
		o.Named = func(*model.Session, string, bool) {}
		o.Allowed = func(*model.Session, []string) {}
		o.Prepare = func(context.Context, *transport.Options) error { return nil }
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.life == ctx {
		t.from = from
	}
	s.Username = or(s.Username, t.user)
	named := o.Named
	o.Named = func(x *model.Session, name string, save bool) {
		if x == o.Session {
			t.mu.Lock()
			t.user = name
			if t.session.ID == "" {
				t.session.Username = name
			}
			t.mu.Unlock()
		}
		named(x, name, save)
	}
	return o
}

// options is what a connection of a session needs. got receives the passwords
// that a vault server provides. stop ends the connection when a saved session
// that it uses is for another server by now.
func (a *App) options(s *model.Session, g *model.Settings, p *prompter, got *sync.Map, stop func(error)) (*transport.Options, *origin) {
	from := a.origin(stop, s)
	a.credential(s)
	if a.security.Strict() {
		s.SSH.Algorithms, s.SSH.Allow = "modern", nil
		s.SSH.SendCodes, s.SSH.NoAgent = false, true
	}
	return &transport.Options{
		Session: s, Settings: g, Cols: 80, Rows: 24, Prompter: p, Secrets: boundSecrets{secrets{a.vault, a, p.tab, got}, from}, Hosts: a.hosts, StrongOnly: a.allowed("oldEncryption") != nil,
		ClearPassword: func() error { return a.allowed("insecureProtocols") },
		SSH1Policy:    func() error { return a.allowed("insecureProtocols") },
		Lookup: func(ref string) *model.Session {
			hop, err := a.session(ref)
			if err != nil {
				return nil
			}
			from.add(hop)
			if a.security.Strict() {
				if a.mayConnect(hop) != nil {
					return nil
				}
				hop.SSH.Algorithms, hop.SSH.Allow = "modern", nil
			}
			a.credential(hop)
			return hop
		},
		Prepare: func(ctx context.Context, o *transport.Options) error {
			return a.fetchLogin(ctx, o, got, o.Session == s)
		},
		Named: func(s *model.Session, name string, save bool) {
			a.names.Store(strings.ToLower(s.Host), name)
			a.names.Store("", name)
			if save {
				p.note(a.EditSessions([]string{s.ID}, SessionPatch{Username: &name}))
			}
		},
		Allowed: func(s *model.Session, algorithms []string) {
			err := a.store.EditSessions([]string{s.ID}, func(s *model.Session) {
				for _, x := range algorithms {
					if !slices.Contains(s.SSH.Allow, x) {
						s.SSH.Allow = append(s.SSH.Allow, x)
					}
				}
			})
			a.changed("sessions", err)
			a.refresh()
			p.note(err)
		},
	}, from
}

// note reports that something was not kept.
func (p *prompter) note(err error) {
	if err != nil {
		p.a.shell.Emit("notice", map[string]any{"tab": p.tab, "text": err.Error()})
	}
}

// suggest names the account that was used for a server last, or failing that
// for any server.
func (a *App) suggest(host string) string {
	host = strings.ToLower(host)
	if v, ok := a.names.Load(host); ok {
		return v.(string)
	}
	if tree, err := a.store.Sessions(); err == nil {
		for _, s := range tree.Sessions {
			if strings.ToLower(s.Host) == host && s.Username != "" {
				return s.Username
			}
		}
	}
	v, _ := a.names.Load("")
	name, _ := v.(string)
	return name
}

// credential fills in the login that a session shares with others.
func (a *App) credential(s *model.Session) {
	if s.CredentialID == "" {
		return
	}
	cs, _ := a.store.Credentials()
	for _, c := range cs {
		if c.ID == s.CredentialID {
			s.Username = or(c.Username, s.Username)
			if c.IdentityFile != "" {
				s.SSH.IdentityFiles = append([]string{c.IdentityFile}, s.SSH.IdentityFiles...)
			}
			s.SSH.StoreKey = or(s.SSH.StoreKey, c.StoreKey)
		}
	}
}

// connect opens the connection and serves it until it ends. tries counts
// automatic reconnects.
func (t *Tab) connect(tries, expected int) {
	t.mu.Lock()
	if t.closed || t.gen != expected || t.app.ctx.Err() != nil || t.state == "connecting" || t.state == "open" {
		t.mu.Unlock()
		return
	}
	t.block = nil
	if t.deleted || (tries > 0 && t.pending != nil) {
		t.state, t.status, t.err = "closed", "", "Session changed or removed. Review its settings before connecting."
		t.mu.Unlock()
		t.emit()
		return
	}
	if t.pending != nil {
		t.session = *t.pending
		t.pending = nil
		t.user = ""
		t.got.Clear()
	}
	t.term = mergeTerminal(t.session.Terminal, t.settings.Terminal)
	t.enc = charset(t.term.Encoding)
	t.connInfo = transport.Info{}
	t.since = time.Time{}
	ctx, abandon := context.WithCancelCause(t.app.ctx)
	cancel := func() { abandon(nil) }
	t.life, t.abandon, t.from = ctx, abandon, nil
	maintenance := t.maintenance && t.gen == 0 && tries == 0
	t.maintenance = false
	t.gen++
	gen := t.gen
	t.state, t.status, t.err, t.ended, t.cancel = "connecting", "", "", false, cancel
	t.mu.Unlock()
	t.emit()

	var conn transport.Conn
	t.accepted.Clear() // they were for the connection before
	o := t.options(ctx)
	err := t.app.mayConnect(o.Session)
	if err == nil && maintenance && t.app.security.Strict() && o.Session.Protocol == model.ProtoSSH {
		// Machine policy remains authoritative. Still start with modern
		// algorithms and require a separate decision for this specific peer.
		err = t.app.admin.Check("oldEncryption")
		if err == nil {
			o.Maintenance, o.StrongOnly, o.Allowed = true, false, nil
		}
	}
	if err == nil {
		err = fault.Catch(func() (err error) {
			if err = o.Prepare(ctx, o); err != nil {
				return err
			}
			switch {
			case model.FilesOnly(o.Session.Protocol):
				conn, err = openFiles(ctx, o)
			case o.Session.Protocol == model.ProtoKube:
				conn, err = t.app.openKube(ctx, o)
			default:
				conn, err = transport.Open(ctx, o)
			}
			return err
		})
	}
	t.mu.Lock()
	if t.gen != gen || t.closed {
		t.mu.Unlock()
		cancel()
		if err == nil {
			conn.Close()
		}
		return
	}
	// Whatever the attempt came to, this is why it ends.
	abandoned := ctx.Err() != nil && !errors.Is(context.Cause(ctx), context.Canceled)
	if abandoned {
		if err == nil {
			conn.Close()
		}
		err = context.Cause(ctx)
	}
	if err != nil {
		t.state, t.status, t.err = "closed", "", err.Error()
		stopped := !abandoned && (errors.Is(err, transport.ErrCanceled) || ctx.Err() != nil)
		if stopped {
			// That was a decision and no fault.
			t.status, t.err = "Canceled", ""
		} else {
			errors.As(err, &t.block)
		}
		_, crashed := errors.AsType[*fault.Error](err)
		again := !crashed && t.block == nil && !t.app.security.Strict() && t.app.requireOpen() == nil && t.session.AutoReconnect && tries > 0 && !stopped && !abandoned
		t.mu.Unlock()
		cancel()
		t.emit()
		if again {
			t.retry(tries, gen)
		}
		return
	}
	t.conn, t.connInfo, t.state, t.status, t.since, t.lastSent = conn, conn.Info(), "open", "", time.Now(), time.Now()
	t.begun = ""
	t.detected, t.bar = t.known()
	t.veil, t.answering, t.late = seen, false, ""
	cols, rows, logging := t.cols, t.rows, !t.app.security.Strict() && !t.private && or(t.session.Logging.Auto, t.settings.Logging.Auto) == "on" && t.log == nil
	steps, made := t.session.LoginSteps, t.session
	t.mu.Unlock()
	conn.Resize(cols, rows)
	if !t.app.security.Strict() && !t.temporary && t.app.store.Touch(&made) == nil {
		t.app.changed("recent", nil)
	}
	if logging && !model.FilesOnly(made.Protocol) {
		if _, err := t.startLog(LogStart{}); err != nil {
			t.app.shell.Emit("notice", map[string]any{"tab": t.ID, "text": "Logging could not start: " + err.Error()})
		}
	}
	t.emit()
	pos := t.stream.Mark()
	if !t.app.security.Strict() && len(steps) > 0 && !model.FilesOnly(made.Protocol) {
		t.app.start(ctx, t.ID, "login", "Sign-in steps", func(ctx context.Context, _ *job) error { return t.login(ctx, pos, steps) })
	}
	// A network keepalive macro would be interactive input on this computer,
	// including in a private administrator shell.
	if made.Protocol != model.ProtoLocal {
		t.beside(func() { t.keepAlive(ctx, conn) })
	}
	t.beside(func() { t.readyToSave(ctx) })
	if _, ok := conn.(*fileConn); !ok {
		t.beside(func() { t.detect(ctx) })
	}

	err = fault.Catch(func() error { return t.read(ctx, conn) })
	stopped := ctx.Err() != nil
	conn.Close()
	t.mu.Lock()
	if t.reader != nil {
		t.reader.Close(nil)
	}
	t.mu.Unlock()
	cancel()
	left := false
	if e := fault.Catch(func() error {
		t.stream.Flush()
		left = leaves(t.stream.Tail(40))
		t.harvest(true)
		t.save()
		return nil
	}); e != nil {
		err = e
	}
	t.flush()
	t.mu.Lock()
	if t.gen != gen {
		t.mu.Unlock()
		return
	}
	t.conn, t.state = nil, "closed"
	if err != nil && !errors.Is(err, io.EOF) && !t.closed {
		t.err = err.Error()
	}
	if t.log != nil {
		t.log.Note("connection closed")
	}
	lasted := time.Since(t.since)
	_, crashed := errors.AsType[*fault.Error](err)
	left = left && !crashed
	if left { // some devices then reset the connection
		t.err = ""
	}
	lost := t.err != ""
	c, quits := conn.(transport.Exiter)
	switch {
	case left:
	case quits:
		lost = lost || c.ExitStatus() < 0 // the server went away without ending the shell
	case !model.FilesOnly(made.Protocol):
		// Telnet has no word for the end. A login prompt that gives up closes
		// the connection soon, and is not to come back forever.
		lost = lost || lasted > time.Minute
	}
	// What ends right after its start has a message that must stay to be read.
	t.ended = !lost && (quits || left) && !t.closed && !stopped && lasted > 2*time.Second
	again := !crashed && !t.app.security.Strict() && t.app.requireOpen() == nil && t.session.AutoReconnect && lost && !stopped && !t.closed && t.app.ctx.Err() == nil
	if made.Protocol == model.ProtoKube && !made.Kube.View() && !stopped && saysNoShell.MatchString(t.stream.Tail(5)) {
		t.err, t.ended = NoShell, false
	}
	t.mu.Unlock()
	t.emit()
	if again {
		if lasted > time.Minute {
			tries = 0
		}
		t.retry(tries, gen)
	}
}

var (
	exits       = regexp.MustCompile(`(?i)[#>$%\]]\s*/?(ex|exi|exit|logo|logou|logout|logoff|quit|bye)\s*$`)
	goodbye     = regexp.MustCompile(`(?i)^\s*(exit|logout|logoff|(good)?bye)\W*$`)
	promptAgain = regexp.MustCompile(`^[^\s#>$%]*\s?[#>$%]`)
)

// leaves tells whether the last lines of a device show that somebody signed
// out. After leaving a mode only, or a shell in a shell, there is a prompt again.
func leaves(text string) bool {
	lines := strings.Split(text, "\n")
	for n := 0; len(lines) > 0 && n < 8; lines = lines[:len(lines)-1] {
		s := lines[len(lines)-1]
		if strings.TrimSpace(s) == "" {
			continue
		}
		if exits.MatchString(s) || goodbye.MatchString(s) {
			return true
		}
		if promptAgain.MatchString(s) {
			return false
		}
		n++
	}
	return false
}

// retry connects again after a growing pause.
func (t *Tab) retry(tries, gen int) {
	wait := []time.Duration{2, 5, 10, 20, 30}[min(tries, 4)] * time.Second
	t.mu.Lock()
	if t.gen != gen || t.closed {
		t.mu.Unlock()
		return
	}
	t.status = fmt.Sprintf("Reconnecting in %d seconds", int(wait.Seconds()))
	t.mu.Unlock()
	t.emit()
	select {
	case <-time.After(wait):
	case <-t.app.ctx.Done():
		return
	}
	t.mu.Lock()
	same := t.gen == gen && t.state == "closed" && !t.closed
	t.mu.Unlock()
	if same {
		t.connect(tries+1, gen)
	}
}

// beside runs work that belongs to a connection. If it fails the connection goes
// on without it.
func (t *Tab) beside(fn func()) {
	fault.Go(fn, func(err error) {
		t.app.shell.Emit("notice", map[string]any{"tab": t.ID, "text": err.Error()})
	})
}

func (t *Tab) read(ctx context.Context, conn transport.Conn) error {
	buf := make([]byte, 32<<10)
	var dec *encoding.Decoder
	var left []byte
	t.mu.Lock()
	if t.enc != nil {
		dec = t.enc.NewDecoder()
	}
	t.mu.Unlock()
	var zm xfer.Detector
	for {
		n, err := conn.Read(buf)
		if n > 0 {
			b := buf[:n]
			t.mu.Lock()
			port := t.port
			t.mu.Unlock()
			if port != nil && port.Feed(b) {
				continue
			}
			var rest []byte
			// Do not interpret remote output as a transfer request in
			// a hardened session, including a serial console.
			var mode string
			var end int
			if !t.app.security.Strict() {
				mode, end = zm.Find(b)
			}
			if mode != "" {
				rest = append(xfer.Intro(mode), b[end:]...)
				b = bytes.TrimSuffix(b[:end], xfer.Intro(mode))
			}
			raw, text := b, b
			if dec != nil {
				// Keep an incomplete multi-byte character for the next round.
				src := append(left, b...)
				dst := make([]byte, 4*len(src)+16)
				nd, ns, _ := dec.Transform(dst, src, false)
				left = append([]byte(nil), src[ns:]...)
				text = dst[:nd]
			}
			t.output(raw, text)
			if mode != "" {
				t.zmodem(ctx, mode, rest)
			}
		}
		if err != nil {
			return err
		}
	}
}

// output passes text to the log, the line stream and the window.
func (t *Tab) output(raw, text []byte) {
	if t.covered(text) {
		return
	}
	t.mu.Lock()
	log, reader := t.log, t.reader
	t.mu.Unlock()
	if reader != nil {
		reader.Write(text)
	}
	if log != nil {
		if err := log.Write(raw, text); err != nil {
			t.stopLog()
			t.app.shell.Emit("notice", map[string]any{"tab": t.ID, "text": "Logging stopped: " + err.Error()})
		}
	}
	t.show(text)
	t.stream.Write(text)
	t.harvest(false)
}

// show queues text for the window.
func (t *Tab) show(text []byte) {
	t.outMu.Lock()
	for len(t.out) > maxBuffered && !t.outClosed {
		t.outCond.Wait()
	}
	if t.outClosed {
		t.outMu.Unlock()
		return
	}
	t.out = append(t.out, text...)
	if len(t.out) >= flushSize {
		t.flushLocked()
	} else if !t.timer && len(t.out) > 0 {
		t.timer = true
		time.AfterFunc(flushAfter, func() {
			t.outMu.Lock()
			t.timer = false
			t.flushLocked()
			t.outMu.Unlock()
		})
	}
	t.outMu.Unlock()
}

func (t *Tab) flush() {
	t.outMu.Lock()
	t.flushLocked()
	t.outMu.Unlock()
}

func (t *Tab) flushLocked() {
	if len(t.out) == 0 || t.outClosed || t.unacked >= maxUnacked {
		return
	}
	n := min(len(t.out), maxUnacked-t.unacked)
	// A native window owns the bytes until Ack. The development bridge
	// still needs a JSON representation of arbitrary terminal output.
	if window, ok := t.app.shell.(interface{ Output(string, []byte) }); ok {
		window.Output(t.ID, bytes.Clone(t.out[:n]))
	} else {
		t.app.shell.Emit("out", map[string]any{"tab": t.ID, "n": n, "data": base64.StdEncoding.EncodeToString(t.out[:n])})
	}
	t.unacked += n
	if n < len(t.out) {
		t.out = t.out[n:]
	} else if cap(t.out) > 4*maxBuffered {
		t.out = nil
	} else {
		t.out = t.out[:0]
	}
	t.outCond.Broadcast()
}

// Ack reports that the window has drawn n bytes.
func (a *App) Ack(tab string, n int) {
	t, err := a.tab(tab)
	if err != nil {
		return
	}
	t.outMu.Lock()
	if n > 0 {
		t.unacked = max(0, t.unacked-n)
	}
	if !t.timer {
		t.flushLocked()
	}
	t.outMu.Unlock()
}

// Resize tells the server about a new window size.
func (a *App) Resize(tab string, cols, rows int) {
	t, err := a.tab(tab)
	if err != nil || cols < 1 || rows < 1 {
		return
	}
	t.mu.Lock()
	same := t.cols == cols && t.rows == rows
	t.cols, t.rows = cols, rows
	t.stream.Resize(cols)
	conn, log := t.conn, t.log
	t.mu.Unlock()
	if same {
		return
	}
	if log != nil {
		log.Resize(cols, rows)
	}
	if conn != nil {
		conn.Resize(cols, rows)
	}
}

// Disconnect ends the connection and keeps the tab.
func (a *App) Disconnect(tab string) {
	if t, err := a.tab(tab); err == nil {
		t.disconnect()
	}
}

func (t *Tab) disconnect() {
	t.mu.Lock()
	conn, cancel := t.conn, t.cancel
	if t.state != "open" { // also stops a pending reconnect
		t.gen++
		t.state, t.status = "closed", ""
	}
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn != nil {
		conn.Close()
	}
	t.emit()
}

// CloseTab disconnects and removes a tab.
func (a *App) CloseTab(tab string) {
	t, err := a.tab(tab)
	if err != nil {
		return
	}
	a.closeTab(t, nil)
}

func (a *App) closeTab(t *Tab, scope *apiScope) bool {
	if !t.closeIf(scope) {
		return false
	}
	tab := t.ID
	a.mu.Lock()
	delete(a.tabs, tab)
	triggers := a.triggers
	a.mu.Unlock()
	for _, tr := range triggers {
		tr.mu.Lock()
		delete(tr.last, tab)
		tr.mu.Unlock()
	}
	a.shell.Emit("closed", tab)
	return true
}

func (t *Tab) close() { t.closeIf(nil) }

// The approval check and closing flag share the reconnect lock.
func (t *Tab) closeIf(scope *apiScope) bool {
	t.mu.Lock()
	if t.closed || scope != nil && *scope != t.apiScope() {
		t.mu.Unlock()
		return false
	}
	t.closed = true
	conn, cancel := t.conn, t.cancel
	t.mu.Unlock()
	t.outMu.Lock()
	t.outClosed = true
	t.out = nil
	t.outCond.Broadcast()
	t.outMu.Unlock()
	if cancel != nil {
		cancel()
	}
	if conn != nil {
		conn.Close()
	}
	t.stopLog()
	t.harvest(true)
	t.save()
	t.mu.Lock()
	t.kept.Close()
	t.supplied.Clear()
	t.accepted.Clear()
	t.vouched.Clear()
	t.got.Clear()
	t.typedIn.Clear()
	t.spots, t.begun = nil, ""
	t.stream.Drop()
	t.mu.Unlock()
	t.app.scrubSoon()
	return true
}

var errNotConnected = errors.New("not connected")

// write encodes and sends text to the server.
func (t *Tab) write(text string) error { return t.writeContext(t.app.ctx, text) }

// bindAttempt keeps the original attempt through questions and writer queues.
// Context cancellation alone can arrive after a replacement socket opens.
type attemptKey struct{ tab *Tab }

func bindAttempt(ctx context.Context, t *Tab, life context.Context) context.Context {
	if life == nil || ctx.Value(attemptKey{t}) != nil {
		return ctx
	}
	return context.WithValue(ctx, attemptKey{t}, life)
}

func (t *Tab) writeContext(ctx context.Context, text string) error {
	if err := t.app.requireOpen(); err != nil {
		return err
	}
	t.mu.Lock()
	expected, _ := ctx.Value(attemptKey{t}).(context.Context)
	if expected != nil && expected != t.life || ctx.Err() != nil || t.closed || (t.life != nil && t.life.Err() != nil) || t.conn == nil {
		t.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errNotConnected
	}
	if t.port != nil {
		t.mu.Unlock()
		return errTransfer
	}
	conn, enc, enter := t.conn, t.enc, t.term.EnterSends
	echo := !t.app.security.Strict() && t.term.LocalEcho == "on"
	if !t.app.security.Strict() && (t.term.LocalEcho == "auto" || t.term.LocalEcho == "") {
		if e, ok := conn.(transport.Echoer); ok {
			echo = !e.RemoteEcho()
		}
	}
	if t.veil == blocked {
		t.mu.Unlock()
		return errHistoryBlocked
	}
	echo = echo && t.veil == seen
	secret := ctx.Value(unseen{}) != nil
	if secret {
		echo = false
	}
	t.lastSent = time.Now()
	t.trackInput(text, secret)
	t.mu.Unlock()
	if conn == nil {
		return errNotConnected
	}
	if echo {
		t.show([]byte(strings.NewReplacer("\r", "\r\n", "\x7f", "\b \b").Replace(text)))
	}
	switch enter {
	case "lf":
		text = strings.ReplaceAll(text, "\r", "\n")
	case "crlf":
		text = strings.ReplaceAll(text, "\r", "\r\n")
	}
	b := []byte(text)
	if enc != nil {
		if x, err := encoding.ReplaceUnsupported(enc.NewEncoder()).Bytes(b); err == nil {
			b = x
		}
	}
	if err := t.app.requireOpen(); err != nil {
		return err
	}
	n, err := conn.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}

// Input sends what the user typed.
func (a *App) Input(tab, data string) error { return a.InputAt(tab, 0, data) }

// InputAt rejects keystrokes queued for an earlier connection.
func (a *App) InputAt(tab string, generation int, data string) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	t.mu.Lock()
	if generation != 0 && t.gen != generation {
		t.mu.Unlock()
		return errNotConnected
	}
	life := t.life
	rec, typed := t.recorder, t.onTyped
	if t.veil == hidden { // it goes out when the device has answered
		t.late += reports.ReplaceAllString(data, "")
		t.mu.Unlock()
		return nil
	}
	if t.port != nil {
		t.meanwhile(data, "A file", t.halt)
		data = ""
	} else if t.sending != nil {
		data = t.meanwhile(data, "A text", t.sending)
	}
	t.mu.Unlock()
	if data == "" {
		return nil
	}
	if typed != nil && reports.ReplaceAllString(data, "") != "" {
		typed()
	}
	if rec != nil {
		rec.typed(data, t.stream.Current())
	}
	if life == nil {
		return errNotConnected
	}
	return t.writeContext(bindAttempt(life, t, life), data)
}

// InputAll types into several tabs at once.
func (a *App) InputAll(tabs []string, data string) {
	if a.security.Strict() {
		return
	}
	for _, id := range tabs {
		a.Input(id, data)
	}
}

// send writes text at the configured pace, waiting for the prompt between
// lines when a pattern is set.
func (t *Tab) send(ctx context.Context, text string) error {
	t.mu.Lock()
	life := t.life
	ctx = bindAttempt(ctx, t, life)
	t.mu.Unlock()
	t.sendMu.Lock()
	defer t.sendMu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if life != nil && life.Err() != nil {
		return errNotConnected
	}
	t.mu.Lock()
	o := t.term
	t.mu.Unlock()
	how := t.pace(text)
	if p, _ := ctx.Value(pasting{}).(*pasting); p != nil && p.pace != "" {
		how = p.pace
	}
	if how == paceEcho || how == paceStrict {
		if how == paceStrict {
			text = strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(text)
		}
		return t.careful(ctx, text, how == paceStrict)
	}
	// The computer takes a text for a serial line at once and sends it slowly, so
	// a pause has to begin when that is through.
	wire := t.wire()
	pause := func(ms, sent int) error {
		return wait(ctx, time.Duration(ms)*time.Millisecond+time.Duration(sent)*wire)
	}
	if how == paceFixed && o.CharDelayMs <= 0 && o.LineDelayMs <= 0 && o.PromptPattern == "" {
		o.LineDelayMs = 100
	}
	if how == paceFast {
		// Large pastes go out in pieces so that they can be stopped.
		for len(text) > 0 {
			n := min(len(text), 4096)
			for n < len(text) && text[n]&0xc0 == 0x80 {
				n++
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := t.writeContext(ctx, text[:n]); err != nil {
				return err
			}
			text = text[n:]
		}
		return nil
	}
	p, _ := ctx.Value(pasting{}).(*pasting)
	n := strings.Count(strings.TrimSuffix(text, "\r"), "\r") + 1
	parent := ctx
	if o.PromptPattern == "" { // otherwise a question may come that has to be answered
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		defer cancel()
		defer t.hold(cancel)()
	}
	err := t.slowly(ctx, text, o, pause, func(done int) {
		if p != nil {
			if !strings.HasPrefix(text, "\x1b[200~") {
				t.app.mu.Lock()
				p.j.Submitted = done
				t.app.mu.Unlock()
			}
			t.app.progress(p.j, "", int64(done), int64(n))
		}
	})
	if err != nil && ctx.Err() != nil && parent.Err() == nil {
		err = transport.ErrCanceled
		if p != nil {
			t.app.mu.Lock()
			done := p.j.Submitted
			t.app.mu.Unlock()
			t.tell(fmt.Sprintf("Stopped after %d of %d lines", done, n))
		}
	}
	return err
}

// hold keeps keys away while a text goes out, and lets Ctrl+C stop that. The
// function that it returns ends this.
func (t *Tab) hold(cancel func()) func() {
	t.mu.Lock()
	t.sending = cancel
	t.mu.Unlock()
	return func() {
		t.mu.Lock()
		t.sending = nil
		t.mu.Unlock()
	}
}

// slowly writes with fixed pauses, and tells how many lines are through.
func (t *Tab) slowly(ctx context.Context, text string, o model.TerminalOptions, pause func(ms, sent int) error, through func(int)) error {
	through(0)
	lines := strings.SplitAfter(text, "\r")
	for i, l := range lines {
		if l == "" {
			continue
		}
		pos := t.stream.Mark()
		if o.CharDelayMs > 0 {
			for _, c := range l {
				if err := t.writeContext(ctx, string(c)); err != nil {
					return err
				}
				if err := pause(o.CharDelayMs, len(string(c))); err != nil {
					return err
				}
			}
		} else if err := t.writeContext(ctx, l); err != nil {
			return err
		}
		if strings.HasSuffix(l, "\r") {
			through(i + 1)
		}
		if i == len(lines)-1 || !strings.HasSuffix(l, "\r") {
			break
		}
		if o.PromptPattern != "" {
			if err := t.waitPrompt(ctx, pos, o.PromptPattern); err != nil {
				return err
			}
		}
		if o.LineDelayMs > 0 {
			sent := len(l)
			if o.CharDelayMs > 0 {
				sent = 0
			}
			if err := pause(o.LineDelayMs, sent); err != nil {
				return err
			}
		}
	}
	return nil
}

var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|[\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\)?|[ -/]*[0-~])?`)

// plainText takes escape sequences and control characters out of a text from
// the clipboard. A page can hide them there, to end a marked paste early or to
// press keys such as Ctrl+C.
func plainText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && r != '\r' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, escapes.ReplaceAllString(s, ""))
}

// Paste sends text from the clipboard. bracketed is set when the application
// asked for marked pastes, and pace when this text is not sent as others are.
func (a *App) Paste(tab, text string, bracketed bool, pace string) error {
	return a.PasteAt(tab, 0, text, bracketed, pace, "")
}

type pasteOperation struct{}

// PasteAt keeps an operation on the socket that the user reviewed.
func (a *App) PasteAt(tab string, generation int, text string, bracketed bool, pace, operation string) error {
	return a.PasteInputAt(tab, generation, text, bracketed, false, pace, operation)
}

// A clipboard line break belongs inside the paste. Only a separately requested
// Enter goes after the bracketed paste, in the same write job and generation.
func pasteInput(text string, bracketed, enter bool) string {
	text = strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(plainText(text))
	if enter {
		text = strings.TrimRight(text, "\r")
		enter = strings.TrimSpace(text) != ""
	}
	if bracketed {
		text = "\x1b[200~" + text + "\x1b[201~"
	}
	if enter {
		text += "\r"
	}
	return text
}

// PasteInputAt sends terminal clipboard input with an explicit final key.
func (a *App) PasteInputAt(tab string, generation int, text string, bracketed, enter bool, pace, operation string) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	if enter && a.security.Strict() {
		return errors.New("STIG hardening disables automatic Enter after paste")
	}
	switch pace {
	case "", paceStrict, paceFast, paceEcho, paceFixed:
	default:
		return errors.New("unknown paste mode")
	}
	if bracketed && (pace == paceStrict || pace == "" && t.pace(text) == paceStrict) {
		return errors.New("strict verification cannot use bracketed paste. Select fixed delays or best effort")
	}
	text = pasteInput(text, bracketed, enter)
	t.mu.Lock()
	life, gen, state := t.life, t.gen, t.state
	t.mu.Unlock()
	if state != "open" || life == nil || life.Err() != nil || generation != 0 && generation != gen {
		return errNotConnected
	}
	if len(operation) > 80 {
		return errors.New("invalid operation identifier")
	}
	ctx := context.WithValue(bindAttempt(life, t, life), pasteOperation{}, operation)
	t.app.start(ctx, t.ID, "paste", "Paste", func(ctx context.Context, j *job) error {
		err := t.send(context.WithValue(ctx, pasting{}, &pasting{j: j, pace: pace}), text)
		a.mu.Lock()
		if j.Delivery == "" {
			j.Delivery = "unverified"
			if err == nil && !bracketed {
				j.Submitted = strings.Count(text, "\r")
			}
		}
		a.mu.Unlock()
		return err
	})
	return nil
}

// SendBreak signals a break.
func (a *App) SendBreak(tab string) error {
	return a.SendBreakAt(tab, 0)
}

// SendBreakAt sends the signal only to the reviewed connection.
func (a *App) SendBreakAt(tab string, generation int) error {
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	return t.sendBreak(a.ctx, generation)
}

func (t *Tab) sendBreak(ctx context.Context, generation int) error {
	t.mu.Lock()
	expected, _ := ctx.Value(attemptKey{t}).(context.Context)
	conn := t.conn
	valid := !t.closed && t.state == "open" && t.life != nil && t.life.Err() == nil &&
		(expected == nil || expected == t.life) && (generation == 0 || generation == t.gen)
	t.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if !valid {
		return errNotConnected
	}
	if b, ok := conn.(transport.Breaker); ok {
		return b.SendBreak()
	}
	return errors.New("this connection cannot send a break")
}

func (t *Tab) keepAlive(ctx context.Context, conn transport.Conn) {
	for {
		t.mu.Lock()
		k := t.session.KeepAlive
		if k.Seconds == 0 {
			k = t.settings.KeepAlive
		}
		idle := time.Since(t.lastSent)
		t.mu.Unlock()
		every := time.Duration(k.Seconds) * time.Second
		if k.Seconds <= 0 { // off; look again later in case it is switched on
			every, idle = time.Minute, 0
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(max(every-idle, time.Second)):
		}
		t.mu.Lock()
		due := k.Seconds > 0 && time.Since(t.lastSent) >= every
		if due {
			t.lastSent = time.Now()
		}
		t.mu.Unlock()
		if !due {
			continue
		}
		if _, files := conn.(*fileConn); !files && k.Send != "" && !t.app.security.Strict() {
			t.runMacro(ctx, k.Send, &macroEnv{quiet: true})
		} else if n, ok := conn.(transport.NoOper); ok {
			if n.NoOp() != nil {
				return
			}
		}
	}
}

// detect picks the rules and the buttons from the first output. What a device
// says about itself counts more than the name of its SSH server: many devices
// use the same one as Linux does.
func (t *Tab) detect(ctx context.Context) {
	t.mu.Lock()
	version, key, private := t.connInfo.ServerVersion, t.connInfo.HostKeySHA256, t.private
	fixed := t.session.Protocol == model.ProtoLocal || t.session.Protocol == model.ProtoKube
	t.mu.Unlock()
	if fixed {
		return
	}
	set := func(id, bar string) {
		t.mu.Lock()
		if ctx.Err() != nil {
			t.mu.Unlock()
			return
		}
		if bar == "" && t.detected == id {
			bar = t.bar // it said more before
		}
		changed := t.detected != id || t.bar != bar
		t.detected, t.bar = id, bar
		t.mu.Unlock()
		if key != "" && !private {
			t.app.systems.Store(key, system{id, bar})
		}
		if changed {
			t.emit()
		}
	}
	defer t.learn(ctx, version, set)
	guess := t.app.rules.Detect(version, "")
	shell := guess == "linux-admin"
	began, first := time.Now(), time.Time{}
	for time.Since(began) < 20*time.Second {
		line, _, more := t.stream.Next()
		tail := t.stream.Tail(200)
		if first.IsZero() && strings.TrimSpace(tail) != "" {
			first = time.Now()
		}
		said := func(d time.Duration) bool { return !first.IsZero() && time.Since(first) >= d }
		if shell && notShell.MatchString(tail) {
			shell, guess = false, "network-generic" // firewalls run the same server
		}
		if id := t.app.rules.Detect("", tail); id != "" {
			bar := barOf(id, version, tail)
			set(id, bar)
			if id != "cisco-ios" || bar != "" {
				return
			}
		} else if shell && strings.TrimSpace(line) == "" && !said(300*time.Millisecond) {
			// The lines before the first prompt may tell more.
		} else if guess != "" {
			set(guess, barOf(guess, version, tail))
		} else if said(700*time.Millisecond) || atPrompt.MatchString(line) {
			set("network-generic", "")
		}
		select {
		case <-ctx.Done():
			return
		case <-more:
			// Look again soon at the start, and seldom at what comes later.
			pause := 25 * time.Millisecond
			if said(2 * time.Second) {
				pause = 500 * time.Millisecond
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(pause):
			}
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// system is what a host key belongs to. It is kept in memory only.
type system struct{ rules, bar string }

// known returns the system of a session that needs no output to tell, so that
// its colors and buttons are there from the first line on. t.mu must be held.
func (t *Tab) known() (rules, bar string) {
	if t.session.Protocol == model.ProtoKube { // no container starts services
		return "linux-admin", "linux-other"
	}
	if t.session.Protocol == model.ProtoLocal {
		command := strings.ToLower(t.session.Local.Command)
		if runtime.GOOS == "windows" && !strings.Contains(command, "wsl") && !strings.Contains(command, "bash") {
			return "windows-admin", ""
		}
		return "linux-admin", localBar()
	}
	if last, ok := t.app.systems.Load(t.connInfo.HostKeySHA256); ok && t.connInfo.HostKeySHA256 != "" {
		return last.(system).rules, last.(system).bar
	}
	return "", ""
}

// learn looks at what a device answers when the user asks it for its version.
// Other output is no evidence: a list of neighbors names other devices.
func (t *Tab) learn(ctx context.Context, version string, set func(id, bar string)) {
	var seen textstream.Pos
	for ctx.Err() == nil {
		if now := t.stream.Mark(); now != seen {
			seen = now
			if text := aboutItself(t.stream.Tail(200)); text != "" {
				t.mu.Lock()
				id := t.detected
				t.mu.Unlock()
				if x := t.app.rules.Detect("", text); x != "" {
					id = x
				}
				if bar := barOf(id, version, text); bar != "" || !strings.HasPrefix(id, "cisco-") && id != "juniper-junos" {
					set(id, bar)
				}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
}

// aboutItself returns the answer to the latest question for the version.
func aboutItself(text string) string {
	all := askVersion.FindAllStringSubmatchIndex(text, -1)
	if all == nil {
		return ""
	}
	last := all[len(all)-1]
	prompt, answer := text[last[2]:last[3]], text[last[1]:]
	if i := strings.Index(answer, "\n"+prompt); i >= 0 {
		answer = answer[:i]
	}
	return answer
}

var (
	nexus    = regexp.MustCompile(`(?i)NX-?OS|Cisco Nexus`)
	xr       = regexp.MustCompile(`(?im)IOS[- ]XR|^RP/\d+/\w+/CPU\d:`)
	xeRouter = regexp.MustCompile(`X86_64_LINUX_IOSD|\b(?:ISR|ASR1000|C(?:19|29|39)00) Software`)
	xeAir    = regexp.MustCompile(`\bC9800[\w-]* Software`)
	ftd      = regexp.MustCompile(`Threat Defense|Cisco Fire Linux OS`)
	// The releases with X44 to X49 are of this family alone, and only it has nodes.
	srx      = regexp.MustCompile(`(?m)^Model: v?srx|JUNOS 1[0-9]\.[0-9]X4[4-9]|\{(?:primary|secondary)[\w-]*:node\d\}`)
	vrp      = regexp.MustCompile(`(?i)Huawei`)
	comware  = regexp.MustCompile(`(?i)Comware|H3C`)
	arubaCX  = regexp.MustCompile(`\b(?:Aruba|A)OS-CX\b`)
	arubaSw  = regexp.MustCompile(`ProCurve|\b(?:HPE?|Aruba) J[A-Z]?\d{3,4}\w? .*[Ss]witch|Software revision [A-Z]{1,2}\.\d`)
	arubaAir = regexp.MustCompile(`(?m)ArubaOS \(MODEL|^\([\w.-]+\) \^?\*?\[(?:mynode|mm|md|cluster)\b`)
	exos     = regexp.MustCompile(`EXOS|ExtremeXOS|Switch Engine`)
	voss     = regexp.MustCompile(`\bVOSS\b|Fabric Engine`)
	os10     = regexp.MustCompile(`\bOS10\b|SmartFabric`)
	sonic    = regexp.MustCompile(`SONiC|admin@sonic`)

	// What a user types to ask a device what it is.
	askVersion = regexp.MustCompile(`(?m)^(.*[#>$%\])]) ?(?:(?:tmsh )?sh(?:ow?)?|dis\w*|get) (?:(?:/?sys|system) )?(?:ver\w*|info\w*|status)\b.*$`)
	// Prompts that no shell of Linux has by itself, but firewalls do.
	notShell = regexp.MustCompile(`(?m)^(?:[\w.-]+@[\w.-]+(?:\([\w-]+\))?>|[\w.-]+ (?:\([\w.-]+\) )?[#$]) ?\z`)

	atPrompt = regexp.MustCompile(`[\w)\]] ?[>#$%:] ?$`) // a prompt, also one for a name

	debian  = regexp.MustCompile(`\b(?:Ubuntu|Debian|Raspbian|Linux Mint)\b`)
	redhat  = regexp.MustCompile(`\b(?:Red Hat Enterprise Linux|Rocky Linux|AlmaLinux|CentOS|Oracle Linux|Fedora)\b|enable --now cockpit\.socket`)
	noUnits = regexp.MustCompile(`\b(?:Alpine|Devuan|Gentoo|Void Linux|OpenWrt|BusyBox)\b`)
	bsd     = regexp.MustCompile(`\b(?:Free|Net|Open)BSD\b`)
)

// barOf names the buttons of systems that share their rules with others but not
// their commands. It goes by what the system says of its own accord, and is
// empty as long as that tells nothing.
func barOf(id, version, output string) string {
	has := func(re *regexp.Regexp) bool { return re.MatchString(output) }
	switch {
	case id == "cisco-ios":
		switch {
		case strings.Contains(version, "-Cisco-2.") || has(xr):
			return "cisco-iosxr"
		case has(nexus):
			return "cisco-nxos"
		case has(xeAir):
			return "cisco-ios-wireless"
		case has(xeRouter):
			return "cisco-ios-router"
		}
	case id == "cisco-asa" && has(ftd):
		return "cisco-ftd"
	case id == "juniper-junos" && has(srx):
		return "juniper-srx"
	case id == "huawei-comware":
		switch {
		case comware.MatchString(version) || has(comware):
			return "comware"
		case vrp.MatchString(version) || has(vrp):
			return "huawei"
		}
	case id == "aruba-hpe":
		switch {
		case has(arubaCX):
			return "aruba-cx"
		case has(arubaAir):
			return "aruba-wireless"
		case has(arubaSw):
			return "aruba-sw"
		}
	case id == "extreme-networks":
		switch {
		case has(voss):
			return "extreme-voss"
		case has(exos):
			return "extreme-exos"
		}
	case id == "dell-sonic":
		switch {
		case has(sonic):
			return "sonic"
		case has(os10):
			return "dell-os10"
		}
	case id == "vyos-frr":
		switch {
		case strings.Contains(version+output, "VyOS") || strings.Contains(output, "vyos@"):
			return "vyos"
		case strings.Contains(output, "FRRouting"):
			return "frr"
		}
	case id == "linux-admin":
		switch {
		case bsd.MatchString(version): // it has none of these commands
			return "general"
		case noUnits.MatchString(output) || strings.Contains(version, "dropbear"):
			return "linux-other"
		case debian.MatchString(version):
			return "linux-debian"
		case redhat.MatchString(output):
			return "linux-redhat"
		case debian.MatchString(output):
			return "linux-debian"
		}
	}
	return ""
}

// localBar names the buttons for a shell of this computer, which can be asked.
func localBar() string {
	if runtime.GOOS == "windows" {
		return "" // a shell of WSL
	}
	if runtime.GOOS != "linux" {
		return "general"
	}
	if _, err := os.Stat("/run/systemd/system"); err != nil {
		return "linux-other"
	}
	b, _ := os.ReadFile("/etc/os-release")
	return releaseBar(string(b))
}

// releaseBar goes by the family that a release file names.
func releaseBar(text string) string {
	for line := range strings.Lines(text) {
		k, v, _ := strings.Cut(strings.TrimSpace(line), "=")
		if k != "ID" && k != "ID_LIKE" {
			continue
		}
		for _, id := range strings.Fields(strings.Trim(v, `"'`)) {
			switch id {
			case "debian", "ubuntu":
				return "linux-debian"
			case "rhel", "fedora", "centos":
				return "linux-redhat"
			}
		}
	}
	return ""
}

// LogStart is how a log begins. What is empty comes from the session, then from
// the settings.
type LogStart struct {
	Path       string `json:"path"`
	Format     string `json:"format"`
	Timestamps string `json:"timestamps"` // on, off
	Exists     string `json:"exists"`     // when the file is there: add, replace
}

// logStart fills in what is not chosen.
func (t *Tab) logStart(c LogStart) LogStart {
	o, g := t.session.Logging, t.settings.Logging
	if c.Path = strings.TrimSpace(c.Path); c.Path == "" {
		c.Path = or(o.Path, g.Path)
	}
	c.Path = termlog.Expand(c.Path, &t.session, time.Now())
	if !filepath.IsAbs(c.Path) {
		c.Path = filepath.Join(t.app.logFolder(), c.Path)
	}
	c.Format = or(c.Format, or(o.Format, or(g.Format, termlog.Clean)))
	c.Timestamps = or(c.Timestamps, or(o.Timestamps, or(g.Timestamps, "off")))
	if c.Exists == "" {
		c.Exists = "add"
		if or(o.Overwrite, g.Overwrite) == "on" {
			c.Exists = "replace"
		}
	}
	return c
}

func (t *Tab) startLog(c LogStart) (string, error) {
	if t.app.security.Strict() {
		return "", errors.New("session logging is disabled by STIG hardening")
	}
	if t.private {
		return "", errors.New("logging is disabled in a private tab")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.log != nil {
		return t.log.Path(), nil
	}
	c = t.logStart(c)
	name := t.session.Name
	l, err := termlog.Open(termlog.Options{
		Profile: t.app.store.Profile,
		Path:    c.Path, Format: c.Format, Timestamps: c.Timestamps == "on", Overwrite: c.Exists == "replace", Cols: t.cols, Rows: t.rows, Title: name,
		Moved: func(path string) {
			go func() { // the terminal does not wait for it
				t.app.store.AddLogFile(path, name)
				t.emit()
			}()
		},
	})
	if err != nil {
		return "", err
	}
	t.log = l
	t.app.store.AddLogFile(l.Path(), name)
	return l.Path(), nil
}

func (t *Tab) stopLog() {
	t.mu.Lock()
	l := t.log
	t.log = nil
	t.mu.Unlock()
	if l != nil {
		l.Close()
	}
}

// StartLog begins logging and returns the file.
func (a *App) StartLog(tab string, c LogStart) (string, error) {
	t, err := a.tab(tab)
	if err != nil {
		return "", err
	}
	path, err := t.startLog(c)
	if err != nil {
		return "", err
	}
	t.emit()
	return path, nil
}

// LogPlan tells how a log would begin now, to change it.
func (a *App) LogPlan(tab string) (LogStart, error) {
	t, err := a.tab(tab)
	if err != nil {
		return LogStart{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.logStart(LogStart{}), nil
}

// StopLog ends logging.
func (a *App) StopLog(tab string) {
	if t, err := a.tab(tab); err == nil {
		t.stopLog()
		t.emit()
	}
}

// OpenRecording opens a managed recording after authenticating it.
func OpenRecording(a *App, path string) (*termlog.Player, error) {
	if a.store.Profile == nil {
		return termlog.OpenCast(path)
	}
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() || info.Size() > 128<<20 {
		return nil, errors.New("choose a recording up to 128 MiB")
	}
	b, err := a.store.Profile.ReadSelected(path)
	if err != nil {
		return nil, err
	}
	return termlog.OpenData(b)
}

// ReadRecording loads an asciicast file for playback.
func (a *App) ReadRecording(path string) (*termlog.Recording, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if i, err := f.Stat(); err != nil {
		return nil, err
	} else if i.Size() > 32<<20 {
		return nil, errors.New("this recording is too large to be shown here")
	}
	if a.store.Profile != nil {
		b, err := a.store.Profile.ReadSelected(path)
		if err != nil {
			return nil, err
		}
		return termlog.ReadCast(bytes.NewReader(b))
	}
	return termlog.ReadCast(f)
}

// prompter asks the questions of a connection. Without a tab they belong to
// the window.
type prompter struct {
	a      *App
	of     *Tab // nil without one
	tab    string
	status func(msg string, hint bool)
}

func (t *Tab) prompter() *prompter {
	return &prompter{t.app, t, t.ID, func(msg string, hint bool) {
		t.mu.Lock()
		t.status, t.hint = msg, hint
		t.mu.Unlock()
		t.emit()
	}}
}

func (p *prompter) HostKey(ctx context.Context, q transport.HostKeyQuestion) (d transport.Decision, err error) {
	if p.a.security.Strict() {
		if q.Changed {
			return d, errors.New("the host key is not the trusted one, and STIG hardening does not let you accept another. Find out why it changed first")
		}
		return d, errors.New("STIG hardening connects only to devices with a trusted host key. Verify the key, then add it to .ssh/known_hosts in your home folder or trust its authority in Settings, Known hosts")
	}
	id := q.Host + " " + q.SHA256
	if p.of != nil {
		if _, ok := p.of.vouched.LoadAndDelete(id); ok {
			p.of.accepted.Store(id, true)
			return transport.Once, nil
		}
	}
	var x KeyAnswer
	if err = p.a.ask(ctx, p.tab, "hostkey", q, &x); err != nil {
		return d, err
	}
	if q.Changed && (x.Decision == transport.Always || x.Decision == transport.Once) && x.Fingerprint != q.SHA256 {
		return d, errors.New("the new key was not confirmed, so it is not trusted")
	}
	if p.of != nil && x.Decision == transport.Once {
		p.of.accepted.Store(id, true)
	}
	return x.Decision, nil
}

// KeyAnswer is the answer about the key of a server. For a key that replaces a
// trusted one it names the key that was confirmed, so that a stray click or an
// answer to another question trusts nothing. Any other needs only the decision.
type KeyAnswer struct {
	Decision    transport.Decision `json:"decision"`
	Fingerprint string             `json:"fingerprint,omitempty"`
}

func (k *KeyAnswer) UnmarshalJSON(b []byte) error {
	*k = KeyAnswer{}
	if len(b) > 0 && b[0] == '"' {
		return json.Unmarshal(b, &k.Decision)
	}
	type plain KeyAnswer
	return json.Unmarshal(b, (*plain)(k))
}

func (p *prompter) Weak(ctx context.Context, q transport.WeakQuestion) (d transport.Decision, err error) {
	err = p.a.ask(ctx, p.tab, "weak", q, &d)
	return d, err
}

func (p *prompter) Secret(ctx context.Context, q transport.SecretQuestion) (string, bool, error) {
	var x struct {
		Value string `json:"value"`
		Save  bool   `json:"save"`
	}
	if t, err := p.a.tab(p.tab); err == nil && t.temporary {
		q.CanSave = false
	}
	q.CanSave = q.CanSave && p.a.allowed("savedPasswords") == nil
	err := p.a.ask(ctx, p.tab, "secret", q, &x)
	return x.Value, x.Save, err
}

func (p *prompter) Challenge(ctx context.Context, q transport.ChallengeQuestion) (answers []string, err error) {
	err = p.a.ask(ctx, p.tab, "challenge", q, &answers)
	return answers, err
}

func (p *prompter) Login(ctx context.Context, q transport.LoginQuestion) (x transport.LoginAnswer, err error) {
	host, _, _ := net.SplitHostPort(q.Host)
	if t, err := p.a.tab(p.tab); err == nil && t.temporary {
		q.CanSave = false
	}
	q.CanSave = q.CanSave && p.a.allowed("savedPasswords") == nil
	q.Suggest = p.a.suggest(host)
	err = p.a.ask(ctx, p.tab, "login", q, &x)
	if !q.CanSave {
		x.SaveName, x.SavePassword = false, false
	}
	return x, err
}

func (p *prompter) Status(msg string) {
	if p.status != nil {
		p.status(msg, false)
	}
}

// Hint is a Status that waits for the user.
func (p *prompter) Hint(msg string) {
	if p.status != nil {
		p.status(msg, true)
	}
}
