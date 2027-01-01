// Package app is the program behind the window. Every exported method of App
// can be called by the user interface; events flow back through Shell.
package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/fault"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/serve"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Version is set at build time.
var Version = "dev"

// Shell is the window around the application.
type Shell interface {
	Emit(event string, data any)
	OpenFiles(title string, multiple bool) ([]string, error)
	OpenDir(title string) (string, error)
	SaveFile(title, name string) (string, error)
	OpenURL(url string)
	Clipboard() (string, error)
}

// App holds the state shared by all tabs.
type App struct {
	idle     idleEnd
	ctx      context.Context
	stop     context.CancelFunc
	shell    Shell
	crash    string // about the last run, not told yet
	libs     libraries
	security Security
	purge    sync.Mutex
	purged   uint64
	shutdown sync.Once
	admin    policy.Policy // what the administrator of the computer decided

	store    *store.Store
	vault    *vault.Vault
	vaultAsk sync.Mutex   // one question at a time
	noUnlock atomic.Bool  // the user does not want to unlock it
	active   atomic.Int64 // when the user last did something, in seconds
	locks    atomic.Int64 // how often the vault was locked
	names    sync.Map     // last user name by server, "" for any
	systems  sync.Map     // what the owner of a host key was recognized as
	rules    *keywords.Library
	hosts    *transport.HostStore

	exchange  exchangeState
	configMu  sync.Mutex // serializes related configuration and credential mutations
	refreshMu sync.Mutex
	mu        sync.Mutex
	tabs      map[string]*Tab
	asks      map[string]chan json.RawMessage
	stopKey   context.CancelFunc // ends the making of a key on a security key
	jobs      map[string]*job
	triggers  []*trigger
	sftps     map[*transport.SSHClient]*openingSFTP

	serverMu    sync.Mutex // serializes start against other starts and shutdown
	servers     map[string]*serve.Server
	serverStart map[string]time.Time
	serverLog   []serve.Event

	links  links
	memory memory
}

// Options configure New.
type Options struct {
	Profile *vault.Profile
	Dir     string         // configuration directory
	Keyring vault.Keyring  // nil = the system's
	Policy  *policy.Policy // nil = the one of this computer
}

// New opens the configuration.
func New(shell Shell, o Options) (*App, error) {
	st, err := store.OpenProfile(o.Dir, o.Profile)
	if err != nil {
		return nil, err
	}
	rules, err := keywords.NewLibrary(filepath.Join(o.Dir, "highlight"))
	if err != nil {
		return nil, err
	}
	a := &App{
		shell: shell, store: st, rules: rules,
		vault: vault.Open(filepath.Join(o.Dir, "vault.json"), o.Keyring),
		hosts: &transport.HostStore{Path: filepath.Join(o.Dir, "known_hosts"), Authorities: filepath.Join(o.Dir, "authorities")},
		tabs:  map[string]*Tab{}, asks: map[string]chan json.RawMessage{}, jobs: map[string]*job{},
		sftps: map[*transport.SSHClient]*openingSFTP{}, servers: map[string]*serve.Server{}, serverStart: map[string]time.Time{},
	}
	a.hosts.Profile = o.Profile
	a.hosts.OnTrustChange = func() { a.shell.Emit("changed", "hosts") }
	a.vault.Profile = o.Profile
	a.rules.Profile = o.Profile
	a.memory.saved.Dir = filepath.Join(o.Dir, "commands")
	if home, err := os.UserHomeDir(); err == nil {
		a.hosts.System = filepath.Join(home, ".ssh", "known_hosts")
	}
	if o.Policy == nil {
		p := policy.Load()
		o.Policy = &p
	}
	a.admin = *o.Policy
	if err := a.loadSecurity(); err != nil {
		return nil, err
	}
	a.vault.Forbid(a.allowed("savedPasswords"))
	if a.security.Volatile {
		a.vault.MemoryOnly()
	}
	a.ctx, a.stop = context.WithCancel(context.Background())
	a.loadTriggers()
	a.startLinks()
	if o.Profile == nil {
		a.touch()
		go a.lockWhenIdle()
	}
	go a.keepTidy()
	go a.saveCommands()
	if o.Profile != nil {
		go a.watchWorkspace()
	}
	return a, nil
}

// Shutdown closes all connections.
func (a *App) Shutdown() { a.shutdown.Do(a.closeAll) }

func (a *App) closeAll() {
	a.stop()
	a.exchange.clear()
	a.forgetPlans()
	a.serverMu.Lock()
	a.mu.Lock()
	tabs := make([]*Tab, 0, len(a.tabs))
	for _, t := range a.tabs {
		tabs = append(tabs, t)
	}
	servers := make([]*serve.Server, 0, len(a.servers))
	for _, s := range a.servers {
		servers = append(servers, s)
	}
	a.mu.Unlock()
	a.serverMu.Unlock()
	for _, t := range tabs {
		t.close()
	}
	for _, s := range servers {
		s.Close()
	}
	a.stopLinks()
	a.vault.Lock()
}

// State is everything the user interface needs to start.
type State struct {
	Version     string                 `json:"version"`
	Dir         string                 `json:"dir"`
	Settings    model.Settings         `json:"settings"`
	Folders     []string               `json:"folders"`
	Sessions    []model.Session        `json:"sessions"`
	Credentials []model.Credential     `json:"credentials"`
	Bars        []model.ButtonBar      `json:"bars"`
	Snippets    []model.Snippet        `json:"snippets"`
	Triggers    []model.Trigger        `json:"triggers"`
	Vault       vault.Status           `json:"vault"`
	Shells      []transport.LocalShell `json:"shells"`
	Tabs        []TabInfo              `json:"tabs"`
	Recent      []store.Recent         `json:"recent"` // connections, the latest first
	Problems    []string               `json:"problems"`
	Policy      policy.Policy          `json:"policy"` // what the administrator decided
}

// allowed returns an error when the administrator has turned a feature off.
func (a *App) allowed(what string) error {
	if err := a.admin.Check(what); err != nil {
		return err
	}
	return a.security.check(what)
}

// mayConnect checks the protocol of a session.
func (a *App) mayConnect(s *model.Session) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if a.security.Strict() {
		if !model.UsesSSH(s.Protocol) && s.Protocol != "" && s.Protocol != model.ProtoSerial {
			return errors.New("STIG hardening permits only SSH-2, SCP, SFTP and serial devices")
		}
		if s.Proxy.Kind != "" || len(s.SSH.Jump) != 0 {
			return errors.New("STIG hardening requires a direct connection. Remove the proxy and jump hosts first")
		}
		if s.SSH.ForwardAgent || s.SSH.ForwardX11 || len(s.SSH.Forwards) > 0 || s.SSH.Command != "" || len(s.SSH.Env) > 0 || len(s.LoginSteps) > 0 {
			return errors.New("STIG hardening blocks forwarding, automatic commands, environment variables and sign-in steps. Remove them from this session first")
		}
	}
	switch s.Protocol {
	case model.ProtoLocal:
		return a.allowed("localShells")
	case model.ProtoKube:
		if s.Kube.On == "" || s.Kube.On == onWSL { // its program runs here
			if err := a.allowed("localShells"); err != nil {
				return err
			}
		}
		return a.allowed("automation")
	case model.ProtoTelnet, model.ProtoRlogin, model.ProtoRaw, model.ProtoFTP, model.ProtoSSH1:
		return a.allowed("insecureProtocols")
	}
	return nil
}

// State returns the configuration. A file that cannot be read is reported in
// Problems and never overwritten.
func (a *App) State() State {
	if a.requireOpen() != nil {
		return State{Vault: vault.Status{Locked: true}}
	}
	s := State{Version: Version, Dir: a.store.Dir, Recent: a.store.Recent(), Vault: a.vault.Status(), Shells: transport.LocalShells(), Policy: a.effectivePolicy()}
	if a.allowed("localShells") != nil {
		s.Shells = nil
	}
	if warning := vault.MemoryWarning(); warning != "" {
		s.Problems = append(s.Problems, warning)
	}
	if a.admin.Problem != "" {
		s.Problems = append(s.Problems, a.admin.Problem)
	}
	note := func(err error) {
		if err != nil {
			s.Problems = append(s.Problems, err.Error())
		}
	}
	var err error
	s.Settings, err = a.store.Settings()
	s.Settings = a.security.Settings(s.Settings)
	note(err)
	tree, err := a.store.Sessions()
	note(err)
	s.Folders, s.Sessions = tree.Folders, tree.Sessions
	s.Credentials, err = a.store.Credentials()
	note(err)
	s.Bars, err = a.store.ButtonBars()
	note(err)
	s.Snippets, err = a.store.Snippets()
	note(err)
	s.Triggers, err = a.store.Triggers()
	note(err)
	_, bad := a.rules.List()
	s.Problems = append(s.Problems, bad...)
	a.mu.Lock()
	if a.crash != "" {
		s.Problems = append(s.Problems, a.crash)
		a.crash = ""
	}
	for _, t := range a.tabs {
		s.Tabs = append(s.Tabs, t.info())
	}
	a.mu.Unlock()
	return s
}

// changed tells every window that part of the configuration is different.
func (a *App) changed(what string, err error) error {
	if err == nil {
		a.shell.Emit("changed", what)
	}
	return err
}

func (a *App) settings() model.Settings {
	s, err := a.store.Settings()
	if err != nil {
		return a.security.Settings(model.DefaultSettings())
	}
	return a.security.Settings(s)
}

// ask shows a question in the user interface and waits for the answer. It
// returns transport.ErrCanceled when the question is dismissed.
func (a *App) ask(ctx context.Context, tab, kind string, q, answer any) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err // nobody waits for the answer
	}
	id, ch := store.NewID(), make(chan json.RawMessage, 1)
	a.mu.Lock()
	a.asks[id] = ch
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.asks, id)
		a.mu.Unlock()
		a.shell.Emit("answered", id)
	}()
	a.shell.Emit("ask", map[string]any{"id": id, "tab": tab, "kind": kind, "question": q})
	select {
	case raw := <-ch:
		if err := a.requireOpen(); err != nil {
			return err
		}
		if len(raw) == 0 || string(raw) == "null" {
			return transport.ErrCanceled
		}
		return json.Unmarshal(raw, answer)
	case <-ctx.Done():
		return ctx.Err()
	case <-a.ctx.Done():
		return transport.ErrCanceled
	}
}

// Answer replies to an "ask" event. null dismisses the question.
func (a *App) Answer(id string, answer json.RawMessage) error {
	a.mu.Lock()
	ch := a.asks[id]
	delete(a.asks, id)
	a.mu.Unlock()
	if ch == nil {
		return errors.New("this question is no longer open")
	}
	ch <- answer
	return nil
}

// job is something that runs in a tab and can be stopped.
type job struct {
	Operation string    `json:"operation,omitempty"`
	Delivery  string    `json:"delivery,omitempty"`
	Submitted int       `json:"submitted,omitempty"`
	ID        string    `json:"id"`
	Tab       string    `json:"tab"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`  // macro, login, paste, script, transfer, run
	State     string    `json:"state"` // running, done, failed, stopped
	Error     string    `json:"error,omitempty"`
	Name2     string    `json:"file,omitempty"`
	Result    string    `json:"result,omitempty"` // what has been done, as a sentence
	Done      int64     `json:"done,omitempty"`
	Size      int64     `json:"size,omitempty"`
	Start     time.Time `json:"start"`

	cancel context.CancelFunc
	last   time.Time
	ended  chan struct{}
}

// start runs fn in the background and reports its progress as "job" events.
func (a *App) start(ctx context.Context, tab, kind, name string, fn func(ctx context.Context, j *job) error) *job {
	ctx, cancel := context.WithCancel(ctx)
	// Tie queued and running work to this attempt even if a tab ID is reused.
	var detach func() bool
	var life context.Context
	if tab != "" {
		if t, err := a.tab(tab); err == nil {
			t.mu.Lock()
			life = t.life
			t.mu.Unlock()
			if life != nil {
				ctx = bindAttempt(ctx, t, life)
				detach = context.AfterFunc(life, cancel)
				if ctx.Value(attemptKey{t}) != life || life.Err() != nil {
					cancel()
				}
			}
		} else {
			cancel()
		}
	}
	j := &job{ID: store.NewID(), Tab: tab, Name: name, Kind: kind, State: "running", Start: time.Now(), cancel: cancel, ended: make(chan struct{})}
	j.Operation, _ = ctx.Value(pasteOperation{}).(string)
	a.mu.Lock()
	a.jobs[j.ID] = j
	a.mu.Unlock()
	a.shell.Emit("job", *j)
	go func() {
		defer cancel()
		if detach != nil {
			defer detach()
		}
		err := ctx.Err()
		if err == nil || kind == "transfer" || kind == "run" {
			err = fault.Catch(func() error { return fn(ctx, j) })
		}
		a.mu.Lock()
		delete(a.jobs, j.ID)
		if j.Operation != "" && j.Kind == "macro" {
			j.Delivery = "device acceptance unverified"
		}
		switch {
		case err == nil:
			j.State = "done"
		case life != nil && life.Err() != nil && kind == "config":
			j.State, j.Error = "failed", "the connection ended, so nothing was saved"
		case ctx.Err() != nil || errors.Is(err, transport.ErrCanceled):
			j.State = "stopped"
		default:
			j.State, j.Error = "failed", err.Error()
		}
		end := *j
		a.mu.Unlock()
		close(j.ended)
		a.shell.Emit("job", end)
	}()
	return j
}

// progress updates a transfer, at most ten times a second.
func (a *App) progress(j *job, file string, done, size int64) {
	a.mu.Lock()
	if a.jobs[j.ID] != j {
		a.mu.Unlock()
		return
	}
	fresh := file != j.Name2
	j.Name2, j.Done, j.Size = file, done, size
	if !fresh && time.Since(j.last) < 100*time.Millisecond {
		a.mu.Unlock()
		return
	}
	j.last = time.Now()
	now := *j
	a.mu.Unlock()
	a.shell.Emit("job", now)
}

// result says what a job has done, in place of "done".
func (a *App) result(j *job, text string) {
	a.mu.Lock()
	j.Result = text
	a.mu.Unlock()
}

// StopJob cancels a macro, script or transfer.
func (a *App) StopJob(id string) {
	a.mu.Lock()
	j := a.jobs[id]
	a.mu.Unlock()
	if j != nil {
		j.cancel()
	}
}

// PickFiles, PickDir and PickSave show the system's file dialogs.
func (a *App) PickFiles(title string, multiple bool) ([]string, error) {
	return a.shell.OpenFiles(title, multiple)
}

// TextFile is a text that the user has chosen.
type TextFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// OpenText lets the user choose a file and reads it. The window never names a
// file by itself.
func (a *App) OpenText(title string) (TextFile, error) {
	p, err := a.shell.OpenFiles(title, false)
	if err != nil || len(p) == 0 {
		return TextFile{}, err
	}
	f, err := a.readText(p[0], 32<<20)
	f.Text = strings.ToValidUTF8(f.Text, "\uFFFD")
	return f, err
}

// ReadComparison reads an explicit native picker selection. Keep paths out of
// the RPC interface and leave invalid UTF-8 detectable by the comparison.
func ReadComparison(a *App, path string) (TextFile, error) {
	return a.readText(path, 8<<20)
}

func (a *App) readText(path string, limit int64) (TextFile, error) {
	i, err := os.Stat(path)
	if err != nil {
		return TextFile{}, err
	}
	if !i.Mode().IsRegular() || i.Size() > limit {
		return TextFile{}, errors.New("choose a regular text file up to " + strconv.FormatInt(limit>>20, 10) + " MiB")
	}
	b, err := a.store.Profile.ReadSelected(path)
	if err == nil && bytes.IndexByte(b, 0) >= 0 {
		return TextFile{}, errors.New("this file contains binary data. Choose a text file")
	}
	return TextFile{Name: filepath.Base(path), Text: string(b)}, err
}
func (a *App) PickDir(title string) (string, error)        { return a.shell.OpenDir(title) }
func (a *App) PickSave(title, name string) (string, error) { return a.shell.SaveFile(title, name) }

// SaveText writes a text to a file that the user has chosen. A new file is only
// for its owner.
func (a *App) SaveText(path, text string) error {
	if a.security.Strict() {
		return errors.New("STIG hardening blocks plain-text exports")
	}
	if err := a.store.Profile.CheckOutput(path); err != nil {
		return err
	}
	return disk.Write(path, []byte(text))
}

// UIState and SetUIState keep window layout and similar values.
func (a *App) UIState(key string) (json.RawMessage, error) {
	v, err := a.store.UIState(key)
	if len(v) == 0 {
		v = json.RawMessage("null")
	}
	if err == nil && key == "open" {
		return safeWorkspace(v)
	}
	return v, err
}
func (a *App) SetUIState(key string, v json.RawMessage) error {
	if key == "open" {
		clean, err := safeWorkspace(v)
		if err != nil {
			return err
		}
		v = clean
	}
	return a.store.SetUIState(key, v)
}

func itoa(n int) string { return strconv.Itoa(n) }
