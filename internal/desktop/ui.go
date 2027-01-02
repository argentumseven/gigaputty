// Package desktop is the native GigaPuTTY window. All view state belongs to
// the frame goroutine. Workers only post messages and never wait for a frame
// while holding an application lock.
package desktop

import (
	"encoding/json"
	"errors"
	"image"
	"io"
	"maps"
	"os/exec"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/gesture"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
)

type UI struct {
	userRoot                       string
	startDir                       string // the user that is opened when the program starts
	waitingProfile, restartProfile bool
	restartSecurity                bool
	signedOut, greeting            string    // why, for the next sign-in, and from the last one
	idleAt                         time.Time // when the idle timer runs out
	security                       app.Security
	profileKey                     *vault.Profile
	instanceRing                   vault.Keyring // nil uses protected local storage
	gate                           *UI           // isolated controls while the workspace is locked
	a                              *app.App
	state                          app.State
	rules                          app.RuleSets
	wake                           func()
	mu                             sync.Mutex
	queue                          []func()
	drains                         int           // how often the queue was emptied
	posted                         chan struct{} // tells watch about work
	owner                          sync.Mutex    // held by whoever may use the window, see Hold
	done                           chan struct{}
	theme                          *material.Theme
	dots                           dotTexture
	reduceMotion                   bool
	dim                            uint8
	fade                           time.Time
	palette
	look, fontName string
	uiFont         font.Typeface
	custom         []customTheme
	terminalMode   string

	// controls
	buttons              map[string]*hit
	sizes                map[sizeOf]image.Point
	frame                int
	next                 []func()
	modal                []*dialog
	focus                event.Tag
	held                 event.Tag // the list that had the keyboard before a menu or a window opened
	heldFor              *tab      // what was in front then
	heldAt               int       // the last frame with that list
	pop                  *popover
	anchor               image.Rectangle // of what was clicked
	mouse                image.Point
	findRegex, findExact bool          // how was searched last
	pointedAt            time.Duration // the time stamp of the last event of the mouse
	mods                 key.Modifiers // of the last click
	tipID                string
	tipText              string
	tipSince             time.Time
	tipSeen              int
	tipPlace             image.Rectangle
	tipHold              image.Point // no tips until the mouse leaves this place
	toasts               []note
	unseen               bool // work is done without a frame
	// Attention makes the system point at the window while another program is
	// in front. It gets no names, because some systems keep what they show.
	Attention func()
	carry     *carry
	area      image.Point // the place for the tiles
	opened    int         // counts the tabs, for their order in the bar
	zoned     int         // frame in which a place to drop something was shown

	// panels
	hideBar, hideSide, squeezed bool
	barLines                    int
	preset                      string
	hint                        string // what a security key waits for
	catching                    string // the shortcut that is being changed
	caught                      bool
	auto                        app.AutomationView
	autoSeq                     int
	hideAutomation, hideServers bool
	sideWidth, paneWidth        int
	pane                        string
	panes                       map[string]*paneState
	collapsed                   map[string]bool
	tree                        sideList
	start                       *launcher
	empty                       tab
	stage                       image.Rectangle // where the tiles are

	// the button bar
	barUnlocked     bool
	barPages        int
	barPage         map[string]int
	barDraft        *model.ButtonBar // changes that are not saved yet
	barSave         time.Time
	barAt, barShown int
	barDrag         int
	barWheel        gesture.Scroll
	barWheelAt      time.Time
	barWheelSum     int
	grabFrom        image.Point
	grabSize        int
	grabShare       float64
	lastKey         chord
	lastKeyAt       time.Time
	installed       []string // fonts of this computer
	lastDir         string
	by              *hit            // the control that somebody uses with the keyboard now
	rev             int             // counts changes of the configuration
	before          *model.Settings // those that are saved
	setAt           time.Time
	deliveries      []*delivery
	sent            *keep
	been            *tab
	rang            time.Time

	quitting   bool
	lastActive time.Time
	tabs       map[string]*tab
	spaces     []*space
	space      int
	cast       map[string]int

	clipRead    func(string)
	clipPending bool
	clipWrite   string
	reader      func(word) // for tests
	strict      bool       // for tests, faults are not caught
	faults      int        // pictures in a row that failed
	saveAt      time.Time
	saved       string
	jobs        map[string]job
	past        []job // transfers that ended, the latest first
	typed       *historyPane
	comparison  *comparing // transient, never part of window memory
	drops       *filedrop.Target
	dropBounds  image.Rectangle
	dropEpoch   uint64
	prints      []string // what scripts have printed
	scriptsOpen bool
	lastScript  job
	ended       int                  // counts the copies that have ended
	jobSince    map[string]time.Time // when a copy was seen first
	holds       string               // what is dragged from a list of files
	serving     *serversPane
	runs        []*app.Run              // of playbooks and plans, the latest first
	answers     map[string]app.Answered // to web requests
	automated   *automationWindow
	letters     letters
	sheets      map[string]*sheet
	patterns    sync.Map // compiled patterns, shared by the sheets
}

// note is a message at the edge of the window.
type note struct {
	inFooter bool // drawn in the status area instead of over a control
	text     string
	bad      bool
	till     time.Time
	act      string // a button beside the text
	run      func()
	made     time.Time
	late     bool // said without a window to draw it
}

type job struct {
	ID, Tab, Kind, Name, File, State, Error, Result string
	Operation, Delivery                             string
	Done, Size                                      int64
	Submitted                                       int
}

// New makes a window. What it can make again at any time is kept in cache.
func New(wake func(), cache string) *UI {
	u := newWindow(wake, material.NewTheme())
	u.loadFonts(cache)
	return u
}

func newWindow(wake func(), t *material.Theme) *UI {
	u := &UI{theme: t, wake: wake, done: make(chan struct{}), posted: make(chan struct{}, 1), buttons: map[string]*hit{}, look: "faceplate", sideWidth: 214, paneWidth: 300, barLines: 1, collapsed: map[string]bool{},
		tabs: map[string]*tab{}, spaces: []*space{{name: "Workspace 1"}}, jobs: map[string]job{}, jobSince: map[string]time.Time{}, answers: map[string]app.Answered{}, panes: map[string]*paneState{}, sizes: map[sizeOf]image.Point{}, barPage: map[string]int{}, barDrag: -1}
	u.start = newLauncher()
	u.tree.k = newKeep()
	return u
}

func (u *UI) Attach(a *app.App) {
	u.a = a
	u.security = app.SecurityProfile(a)
	u.state = a.State()
	u.activeNow()
	u.rules = a.RuleSets()
	u.empty.ui = u
	u.loadAutomation()
	if raw, err := a.UIState("window"); err == nil {
		var v struct {
			Panels struct {
				Side, Bar                   *bool
				Layout                      string
				HideAutomation, HideServers bool
				Closed                      map[string]bool
				SideWidth, PaneWidth, Lines int
				Pane                        string
			}
			Look struct {
				Theme, Font, Term string
				ReduceMotion      bool
				Custom            []customTheme
			}
		}
		if json.Unmarshal(raw, &v) == nil {
			u.preset = first(v.Panels.Layout, "full")
			u.hideAutomation, u.hideServers = v.Panels.HideAutomation, v.Panels.HideServers
			if v.Panels.Closed != nil {
				u.collapsed = v.Panels.Closed
			}
			u.barUnlocked = false // always start with the buttons ready to use
			u.hideSide = v.Panels.Side != nil && !*v.Panels.Side
			u.hideBar = v.Panels.Bar != nil && !*v.Panels.Bar
			if v.Panels.SideWidth >= 150 {
				u.sideWidth = v.Panels.SideWidth
			}
			if v.Panels.PaneWidth >= 220 {
				u.paneWidth = v.Panels.PaneWidth
			}
			u.barLines = min(3, max(1, v.Panels.Lines))
			u.pane = v.Panels.Pane
			u.look = first(v.Look.Theme, "faceplate")
			u.reduceMotion = v.Look.ReduceMotion
			u.fontName = v.Look.Font
			u.custom = v.Look.Custom
			u.terminalMode = first(v.Look.Term, "follow")
		}
	}
	u.applyLook()
	// The rules of a local shell and of an unknown system are used first.
	u.sheet((&tab{ui: u}).refs())
	u.sheet((&tab{ui: u, info: app.TabInfo{Detected: firstIf(runtime.GOOS == "windows", "windows-admin", "linux-admin")}}).refs())
	for _, t := range u.state.Tabs {
		u.add(t)
	}
	if len(u.tabs) == 0 && u.state.Settings.RestoreTabs {
		u.restore()
	}
	if len(u.state.Problems) > 0 {
		u.info("Your profile needs attention", strings.Join(u.state.Problems, "\n"))
	}
	u.refocus()
}

func (u *UI) post(fn func()) {
	u.mu.Lock()
	select {
	case <-u.done:
		u.mu.Unlock()
		return
	default:
	}
	first := len(u.queue) == 0
	u.queue = append(u.queue, fn)
	u.mu.Unlock()
	if first {
		select {
		case u.posted <- struct{}{}:
		default:
		}
		u.wake()
	}
}

// noFrame is how long work waits for a frame before it is done without one.
const noFrame = 100 * time.Millisecond

// Hold gives the window to the caller, who alone may use it until release.
// Only while the caller is in Idle can other work take a turn: a minimized
// window draws no frames, but its sessions go on. Their output must be read,
// or the servers soon wait for it.
func (u *UI) Hold() (release func()) {
	u.owner.Lock()
	go u.watch()
	return u.owner.Unlock
}

// Idle waits for something that does not use the window.
func (u *UI) Idle(wait func()) {
	u.owner.Unlock()
	defer u.owner.Lock()
	wait()
}

func (u *UI) watch() {
	state := func() (waiting bool, drains int) {
		u.mu.Lock()
		defer u.mu.Unlock()
		return len(u.queue) > 0, u.drains
	}
	for {
		select {
		case <-u.done:
			return
		case <-u.posted:
		}
		for {
			waiting, before := state()
			if !waiting {
				break
			}
			select {
			case <-u.done:
				return
			case <-time.After(noFrame):
			}
			if _, now := state(); now != before {
				continue // frames are drawn
			}
			if !u.catchUp() {
				return
			}
		}
	}
}

func (u *UI) catchUp() bool {
	u.owner.Lock()
	defer u.owner.Unlock()
	select {
	case <-u.done:
		return false
	default:
	}
	u.unseen = true
	defer func() { u.unseen = false }()
	u.drain()
	return true
}

func (u *UI) drain() {
	u.mu.Lock()
	events := u.queue
	u.queue = nil
	u.drains++
	u.mu.Unlock()
	for _, fn := range events {
		u.try(fn)
	}
}

func (u *UI) Stop() {
	u.suspendDrops()
	close(u.done)
	if u.gate != nil {
		u.gate.Stop()
	}
	if u.a == nil {
		return
	}
	u.save()
	u.saveSettings()
	if d := u.barDraft; d != nil {
		_, _ = u.a.SaveBar(*d)
	}
	for _, t := range u.tabs {
		t.stop()
	}
}

func (u *UI) RestartForSecurity() bool { return u.restartSecurity }
func (u *UI) Quitting() bool           { return u.quitting }
func (u *UI) CanClose() bool {
	if u.profileKey.ScreenLocked() || u.gate != nil {
		return u.quitting
	}
	if d := u.top(); d != nil && d.busy && u.waitingProfile {
		return false
	}
	return u.quitting || u.a == nil || len(u.ends()) == 0
}

// ends says what would be lost or cut off if the program closed now.
func (u *UI) ends() []string {
	var out []string
	for _, d := range u.modal {
		if d.unsaved != nil && d.unsaved() {
			out = append(out, "What you changed in the window “"+d.title+"” is not saved and is lost.")
		}
	}
	runs := 0
	for _, r := range u.runs {
		if r.State == "running" && r.Remote == "" {
			runs++
		}
	}
	if runs > 0 {
		out = append(out, plural(runs, "A run on this computer is not finished and is", "runs on this computer are not finished and are")+" cut off.")
	}
	if n := app.ServerCount(u.a); n > 0 {
		out = append(out, plural(n, "One server on this computer is running and ends", "servers on this computer are running and end")+" too.")
	}
	if n := app.OpenCount(u.a); n > 0 {
		out = append(out, plural(n, "One connection is still open and ends", "connections are still open and end")+" with it.")
	}
	return out
}

func (u *UI) AskQuit() {
	if u.profileKey.ScreenLocked() || u.gate != nil {
		u.quitLocked()
		return
	}
	if u.a == nil {
		return
	}
	list := u.ends()
	if u.quitting || len(list) == 0 {
		u.quitting = true
		u.wake()
		return
	}
	if d := u.top(); d != nil && d.quit {
		return
	}
	d := u.confirm("Close GigaPuTTY?", "", "Close and exit", func() { u.quitting = true })
	d.body = func(f *form) {
		for _, s := range list {
			f.plain(s)
		}
	}
	d.quit = true
}

func (u *UI) task(work func() error) {
	go func() {
		defer u.rescue()
		if err := work(); err != nil {
			u.post(func() { u.problem(err) })
		}
	}()
}

func fetch[T any](u *UI, work func() (T, error), apply func(T)) {
	go func() {
		defer u.rescue()
		v, err := work()
		u.post(func() {
			if err != nil {
				u.problem(err)
			} else {
				apply(v)
			}
		})
	}()
}

// fetchOr is fetch for one who shows what went wrong.
func fetchOr[T any](u *UI, work func() (T, error), done func(T, error)) {
	go func() {
		defer u.rescue()
		v, err := work()
		u.post(func() { done(v, err) })
	}()
}

func (u *UI) toast(s string) { u.say(s, false) }
func (u *UI) problem(err error) {
	// Whoever says no to a question knows it.
	if err != nil && err.Error() != "canceled" {
		u.say(err.Error(), true)
	}
}

var startsLower = regexp.MustCompile(`^[a-z]+(['’][a-z]+)?[ ,.]`)

// commandWords begin a sentence as they are.
var commandWords = regexp.MustCompile(`^(ssh|scp|sftp|ftp|tftp|telnet|rz|sz|sudo|show|python|ansible|terraform|git|dial|read|write|lookup)`)

// sentence starts a message with a capital. Names stay as they are.
func sentence(s string) string {
	if startsLower.MatchString(s) && !commandWords.MatchString(s) {
		return strings.ToUpper(s[:1]) + s[1:]
	}
	return s
}

func (u *UI) say(s string, bad bool) {
	s = sentence(strings.TrimSpace(s))
	if s == "" {
		return
	}
	u.toasts = slices.DeleteFunc(u.toasts, func(n note) bool { return n.text == s })
	if len(u.toasts) > 3 {
		u.toasts = u.toasts[1:]
	}
	life := 4 * time.Second
	if bad {
		life = 9 * time.Second
	}
	now := time.Now()
	u.toasts = append(u.toasts, note{text: s, bad: bad, till: now.Add(life), made: now, late: u.unseen})
	u.wake()
}

// undo says what was done, with a button that takes it back.
func (u *UI) undo(s string, run func()) {
	u.say(s, false)
	n := &u.toasts[len(u.toasts)-1]
	n.act, n.run, n.till = "Undo", run, time.Now().Add(9*time.Second)
}

func (u *UI) changed() {
	if u.profileKey.ScreenLocked() {
		return
	}
	wasLocked := u.state.Vault.Locked
	now := u.state.Settings
	u.state = u.a.State()
	if u.before != nil {
		// Changes that are about to be saved stay on screen.
		u.state.Settings = now
	}
	u.rev++
	if u.profileKey == nil && !wasLocked && u.state.Vault.Locked {
		// Password entries, pending confirmations and broadcast selection
		// belong to the unlocked session. Explicitly cancel outstanding asks.
		u.cast, u.clipRead, u.clipWrite = nil, nil, ""
		u.runs, u.prints, u.lastScript = nil, nil, job{}
		clear(u.answers)
		for i := len(u.modal) - 1; i >= 0; i-- {
			d := u.modal[i]
			u.finish(d)
			if d.cancel != nil {
				d.cancel()
			}
		}
		u.toast("Vault locked")
	}
	u.applyLook()
	if !u.state.Settings.RestoreTabs {
		u.scheduleSave()
	}
}

// typing is called for every key. Nothing should cover what is typed at then.
func (u *UI) typing() {
	u.tipHold = u.mouse
	u.activeNow()
}

// pointed tells whether an event comes from the mouse itself. The toolkit sends
// some of its own: when a control is new, or when one moves under a still mouse.
// They must neither keep the vault open nor count as a movement.
func (u *UI) pointed(e pointer.Event) bool {
	if e.Kind == pointer.Cancel || e.Time == u.pointedAt {
		return false
	}
	u.pointedAt = e.Time
	return true
}

func (u *UI) activeNow() {
	if u.profileKey != nil {
		u.lastActive = time.Now()
		u.profileKey.Activity(u.lastActive, u.state.Settings.VaultLockMin)
	} else if u.a != nil && time.Since(u.lastActive) > time.Second {
		u.a.Active()
		u.lastActive = time.Now()
	}
}

func (u *UI) Emit(name string, data any) {
	u.post(func() {
		switch name {
		case "tab":
			info := data.(app.TabInfo)
			t := u.tabs[info.ID]
			if t == nil {
				return
			}
			if info.Generation < t.info.Generation {
				return
			}
			if info.Generation != t.info.Generation {
				u.uncast(t)
				t.renew(info)
			}
			before := t.info
			if !before.Guarded() && info.Guarded() {
				u.uncast(t)
			}
			if before.State == "open" && info.State == "closed" {
				t.ended = time.Now()
			}
			t.info = info
			if t.coloring != nil {
				t.info.Session.Highlight = *t.coloring
			}
			if before.Detected != info.Detected || before.Session.ID != info.Session.ID || !reflect.DeepEqual(before.Session.Highlight, t.info.Session.Highlight) {
				t.restyle()
			}
			if info.State == "closed" {
				u.uncast(t)
				if b := info.Block; b != nil && !b.JustBlocked && before.Block != b && u.gate == nil {
					u.blockedConnection(b)
				}
				if info.Ended && before.State != "closed" && (u.state.Settings.OnEnd == "close" || u.state.Settings.OnEnd == "auto" && (info.Session.Protocol == "local" || info.Session.Protocol == model.ProtoKube && !info.Session.Kube.View())) {
					u.a.CloseTab(info.ID)
				}
			}
			if before.State != "open" && info.State == "open" && model.FilesOnly(info.Session.Protocol) && info.Session.Protocol != model.ProtoSCP {
				u.filesPane(t).visit("")
			}
		case "closed":
			u.remove(data.(string))
		case "opened", "open":
			if i, ok := data.(app.TabInfo); ok {
				u.add(i)
			}
		case "ask":
			u.ask(data.(map[string]any))
		case "answered":
			u.dismissAsk(data.(string))
		case "hint":
			u.hint, _ = data.(string)
		case "notice":
			var n struct{ Tab, Text string }
			decode(data, &n)
			if t := u.tabs[n.Tab]; t != nil && t != u.current() {
				n.Text = t.title() + ": " + n.Text
			}
			u.toast(n.Text)
		case "purged":
			if t := u.tabs[data.(string)]; t != nil {
				t.wipe()
			}
		case "changed":
			if data == "rules" {
				// Encrypted imports and undo also change the custom theme list.
				var prefs struct {
					Look struct{ Custom []customTheme }
				}
				if raw, err := u.a.UIState("window"); err == nil && json.Unmarshal(raw, &prefs) == nil {
					u.custom = prefs.Look.Custom
				}
			}
			u.changed()
			if data == "servers" {
				u.serversChanged()
			}
			if data == "automation" || data == "sessions" {
				u.loadAutomation()
			}
			if data == "activity" && u.automated != nil {
				u.automated.log.renew()
			}
			if data == "commands" && u.typed != nil {
				h := u.typed
				h.fresh = false
				if h.from == "earlier" && h.earlier != nil {
					h.readEarlier(u)
				}
			}
			if data == "rules" || data == "settings" || data == "highlight" {
				u.rules = u.a.RuleSets()
				if data != "settings" {
					u.sheets = nil
				}
				for _, t := range u.tabs {
					t.restyle()
				}
			}
		case "server":
			u.serversChanged()
		case "job":
			var j job
			decode(data, &j)
			if len(u.jobs) > 150 {
				for k, j := range u.jobs {
					if j.State != "running" {
						delete(u.jobs, k)
					}
				}
			}
			u.jobs[j.ID] = j
			if j.Kind == "script" && (j.State == "running" || u.lastScript.ID == j.ID) {
				u.lastScript = j
			}
			u.recordJob(j)
			if _, ok := u.jobSince[j.ID]; !ok {
				u.jobSince[j.ID] = time.Now()
			}
			if j.State != "running" {
				delete(u.jobSince, j.ID)
			}
			if j.Kind == "transfer" && j.State != "running" {
				u.past = append([]job{j}, u.past[:min(len(u.past), 49)]...)
				u.ended++
			}
			shown := slices.ContainsFunc(u.deliveries, func(d *delivery) bool { return d.key != "" && d.key == j.Operation })
			if j.State == "failed" && j.Kind != "config" && !shown { // its dialog or the list of results says so
				u.say(j.Name+": "+j.Error, true)
			} else if j.State == "done" && j.Kind == "transfer" {
				u.toast(first(j.Result, j.Name+": done"))
			}
		case "trigger":
			var e struct{ Tab, Action, Line, Text string }
			decode(data, &e)
			t := u.tabs[e.Tab]
			if t != nil && t != u.current() {
				t.alert = true
			}
			if e.Action == "notify" || e.Action == "" {
				name := ""
				if t != nil {
					name = t.title() + ": "
				}
				u.toast(name + first(e.Text, e.Line))
			}
		case "print":
			var r struct{ Script, Text string }
			decode(data, &r)
			u.printed(r.Script, r.Text)
		case "run":
			if r, ok := data.(app.Run); ok {
				u.ran(r)
			}
		case "answer":
			if a, ok := data.(app.Answered); ok {
				u.answers[a.Request] = a
			}
		case "activity":
			if a, ok := data.(app.Activity); ok && u.automated != nil {
				l := &u.automated.log
				l.value = append([]app.Activity{a}, l.value[:min(len(l.value), 999)]...)
			}
		}
	})
}

func decode(v, dst any) { b, _ := json.Marshal(v); _ = json.Unmarshal(b, dst) }
func first(values ...string) string {
	for _, s := range values {
		if s != "" {
			return s
		}
	}
	return ""
}

func (u *UI) Output(id string, b []byte) {
	u.post(func() {
		if t := u.tabs[id]; t != nil {
			t.output(b)
			if t != u.current() {
				t.unread = true
			}
			t.heard()
		}
		u.a.Ack(id, len(b))
	})
}

func (u *UI) ws() *space { return u.spaces[u.space] }

// focused is the tab in front, which can be an empty tile.
func (u *UI) front() *tab { return u.ws().focus }

// current is the session in front.
func (u *UI) current() *tab {
	if t := u.ws().focus; t != nil && !t.blank {
		return t
	}
	return nil
}

func (u *UI) spaceOf(t *tab) int {
	return slices.IndexFunc(u.spaces, func(w *space) bool { return w.of(t) != nil })
}

// selectTab shows a tab and gives it the keyboard.
func (u *UI) selectTab(t *tab) {
	i := u.spaceOf(t)
	if i < 0 {
		return
	}
	if u.been != t {
		// A bar that was set for a session is there whenever one goes to it.
		// Another one that was looked at in between does not stay.
		if !t.blank && u.fixedBar(t) != nil {
			t.bar = ""
		}
		u.been = t
	}
	u.space = i
	w := u.spaces[i]
	l := w.of(t)
	l.active = t
	if slices.Contains(w.wait, l) {
		w.show(l)
	}
	w.focus = t
	t.unread, t.alert, t.silent = false, false, time.Time{}
	if id := t.info.Session.ID; id != "" && len(u.tree.picked) < 2 {
		u.tree.cursor, u.tree.picked = id, []string{id}
	}
	if u.top() == nil {
		if u.comparing() {
			if !u.comparison.docked || t.blank || !term(u, t) {
				u.hideCompare()
			}
			u.comparison.pending = source{}
		}
		u.focusOn(t)
	}
	u.scheduleSave()
}

func (u *UI) focusOn(t *tab) {
	if t.blank {
		u.focus = t.launch.field()
	} else {
		u.focus = t
	}
	u.wake()
}

func (u *UI) blankTab() *tab {
	return u.numbered(&tab{ui: u, blank: true, launch: newLauncher()})
}

// numbered puts a new tab at the end of the bar.
func (u *UI) numbered(t *tab) *tab {
	u.opened++
	t.order = u.opened
	return t
}

// split opens an empty tile, in which anything can be started.
func (u *UI) split(side string) {
	if u.comparing() {
		u.hideCompare()
	}
	w := u.ws()
	t := u.blankTab()
	if side != sideCenter {
		w.settle()
	}
	w.root = insert(w.root, t, w.root.of(w.focus), side)
	w.focus = t
	u.selectTab(t)
}

// put decides where a new tab goes. Without a side that is an empty tile if
// there is one, else a tile of its own where there is room. Without room it
// takes the place of the focused one, which then waits in the bar above. It
// never goes into the tile of another one by itself.
func (u *UI) put(w *space, t *tab, side string) {
	if side != "" {
		if side != sideCenter {
			w.settle()
		}
		w.root = insert(w.root, t, w.root.of(w.focus), side)
		w.focus = t
		return
	}
	for _, spare := range append([]*tab{w.focus}, w.root.all()...) {
		if spare == nil || !spare.blank {
			continue
		}
		if l := w.root.of(spare); l != nil {
			l.tabs[slices.Index(l.tabs, spare)] = t
			l.active, w.focus = t, t
			return
		}
	}
	l := tile(t)
	if !u.house(w, l) {
		w.show(l)
	}
	w.focus = t
}

// house gives a tile a place where there is room. Otherwise it has to wait.
func (u *UI) house(w *space, l *node) bool {
	if w.root == nil {
		w.root = l
		return true
	}
	at, side := w.root.room(u.floor(), w.root.of(w.focus))
	if at == nil {
		w.wait = append(w.wait, l)
		return false
	}
	w.root = beside(w.root, l, at, side)
	return true
}

// floor is the size of the place for the tiles.
func (u *UI) floor() image.Point {
	if u.area.X <= 0 || u.area.Y <= 0 {
		return image.Pt(1000, 620)
	}
	return u.area
}

// lay arranges tiles as far as they stay large enough. The others wait, but
// never the one with the keys.
func (u *UI) lay(w *space, list []*node, how string, least image.Point) {
	area := u.floor()
	n := howMany(len(list), how, area, least)
	if n < len(list) { // the bar takes some of the room
		n = howMany(len(list), how, area.Sub(image.Pt(0, listHigh+u.between)), least)
	}
	w.wait = nil
	if n < len(list) {
		if i := slices.IndexFunc(list, func(l *node) bool { return slices.Contains(l.tabs, w.focus) }); i >= n {
			list[n-1], list[i] = list[i], list[n-1]
		}
		w.wait = slices.Clone(list[n:])
		list = list[:n]
	}
	w.root, w.full = arrange(list, how, w.focus, u.blankTab), false
	if w.root.of(w.focus) == nil {
		w.focus = w.root.leaves()[0].active
	}
}

// showAll gives every session of the workspace a tile of its own.
func (u *UI) showAll() {
	w := u.ws()
	if list := w.inOrder(); len(list) > 0 {
		how := "grid"
		if len(list) < 4 {
			how = u.few(len(list))
		}
		u.lay(w, list, how, image.Pt(150, 80))
		u.selectTab(w.focus)
	}
}

// few is how two or three share the room.
func (u *UI) few(n int) string {
	if n == 3 && u.floor().X < 3*480 {
		return "left"
	}
	return "cols"
}

// separate gives each tab of a tile a place of its own, in a tile or in the bar.
func (u *UI) separate(w *space, l *node) {
	for _, t := range slices.Clone(l.tabs) {
		if t != l.active {
			without(l, t)
			if !t.blank {
				u.house(w, tile(t))
			}
		}
	}
	u.selectTab(l.active)
}

func (u *UI) add(info app.TabInfo) *tab { return u.addAt(info, "") }
func (u *UI) addAt(info app.TabInfo, side string) *tab {
	if t := u.tabs[info.ID]; t != nil {
		return t
	}
	if u.comparing() {
		u.hideCompare()
	}
	t := u.numbered(&tab{ui: u, info: info})
	t.reset(info)
	u.tabs[info.ID] = t
	u.put(u.ws(), t, side)
	u.selectTab(t)
	return t
}

func (u *UI) remove(id string) {
	t := u.tabs[id]
	if t == nil {
		return
	}
	u.uncast(t)
	t.stop()
	delete(u.tabs, id)
	u.drop(t)
}

// drop takes a tab off its tile. The keyboard goes to its neighbor.
func (u *UI) drop(t *tab) {
	i := u.spaceOf(t)
	if i < 0 {
		return
	}
	u.spaces[i].take(t)
	u.refocus()
	u.scheduleSave()
}

func (u *UI) refocus() {
	if d := u.top(); d != nil {
		u.focus = d.firstFocus()
	} else if u.comparing() {
		u.focus = u.comparison
	} else if t := u.front(); t != nil {
		u.focusOn(t)
	} else {
		u.focus = u.start.field()
	}
	u.wake()
}

// remembers keeps in mind which list has the keyboard, so that it gets it again.
func (c canvas) remembers(list event.Tag) {
	if c.gtx.Focused(list) {
		c.UI.held, c.UI.heldFor = list, c.front()
	}
	if c.UI.held == list {
		c.UI.heldAt = c.UI.frame
	}
}

// giveBack is for the end of a menu or a window: the keyboard goes back to the
// list that it was opened from, otherwise to what is in front.
func (u *UI) giveBack() {
	if u.top() == nil && u.held != nil && u.heldFor == u.front() && u.frame-u.heldAt <= 1 {
		u.focus = u.held
		u.wake()
		return
	}
	u.refocus()
}

func (u *UI) launch(s model.Session, private bool) *tab { return u.launchAt(s, private, "") }
func (u *UI) launchAt(s model.Session, private bool, side string) *tab {
	var info app.TabInfo
	var err error
	if private {
		info, err = u.a.ConnectOnce(s, app.Passwords{}, true)
	} else if s.ID != "" {
		info, err = u.a.NewTab(s.ID, nil)
	} else {
		info, err = u.a.NewTab("", &s)
	}
	if err != nil {
		u.problem(err)
		return nil
	}
	return u.addAt(info, side)
}

func (u *UI) closeTab(t *tab) {
	if t == nil {
		return
	}
	if t.blank {
		u.drop(t)
		return
	}
	run := func() { u.a.CloseTab(t.info.ID) }
	if t.info.State == "open" && (u.state.Settings.ConfirmClose || t.info.Guarded()) {
		u.confirm("Close "+t.title()+"?", "The connection is still open.", "Close", run)
	} else {
		run()
	}
}

func (u *UI) drawAll(gtx layout.Context) {
	c := canvas{UI: u, gtx: gtx}
	c.seen = image.Rect(0, 0, c.width(), c.height())
	if u.a == nil {
		c.box(0, 0, c.width(), c.height(), 0, c.base)
		if u.top() != nil {
			under := c
			if u.pop != nil {
				under.gtx = gtx.Disabled()
			}
			under.shortcuts()
			under.overlays()
			c.messages()
			c.popover()
			c.tooltip()
		}
		return
	}
	under := c
	if u.pop == nil && u.top() == nil {
		u.held = nil
	}
	if u.pop != nil {
		under.gtx = gtx.Disabled()
	}
	if u.carry != nil && !slices.ContainsFunc(slices.Collect(maps.Values(u.buttons)), func(h *hit) bool { return h.drag && u.frame-h.frame < 3 }) {
		u.carry = nil // what was dragged is gone
	}
	if x := u.comparison; x != nil && x.follow {
		if !x.canFollow(u) {
			x.follow = false
		} else if u.top() == nil && u.pop == nil {
			t := u.tabs[x.sides[1].origin.tab]
			if x.watchSeq != t.seq {
				x.watchSeq = t.seq
				x.refresh(t)
			}
		}
	}
	under.shortcuts()
	background := under
	if u.top() != nil {
		background.gtx = gtx.Disabled()
	}
	background.draw()
	under.overlays()
	c.drawFileDrops()
	c.messages()
	c.popover()
	c.tooltip()
	c.idleWarning()
}

func (u *UI) Layout(gtx layout.Context) {
	u.frame++
	u.drain()
	if u.profileKey != nil {
		// Check before dispatching input, including on the first frame after sleep.
		locked, deadline := u.profileKey.ScreenState()
		if locked || u.gate != nil {
			u.suspendDrops()
			if locked && (u.security.Strict() || u.profileKey.IdleSignOut()) {
				if u.profileKey.IdleSignOut() {
					u.signedOut = u.idleReason()
				}
				app.LockWorkspace(u.a)
				u.quitting, u.restartSecurity = true, true
				u.wake()
				return
			}
			u.lockWindow().Layout(gtx)
			u.flushChanges(gtx)
			return
		}
		if u.idleAt = deadline; !deadline.IsZero() {
			gtx.Execute(op.InvalidateCmd{At: deadline})
		}
	}
	u.clipboard(gtx)
	u.tryDraw(gtx, func() { u.drawAll(gtx) })
	if u.focus != nil {
		gtx.Execute(key.FocusCmd{Tag: u.focus})
		if ed, ok := u.focus.(*widget.Editor); ok {
			// Otherwise a letter that comes before the next picture is put at the
			// start, whatever is selected.
			start, end := ed.Selection()
			gtx.Execute(key.SelectionCmd{Tag: ed, Range: key.Range{Start: start, End: end}})
		}
		u.focus = nil
	}
	todo := u.next
	u.next = nil
	for _, fn := range todo {
		u.try(fn)
	}
	if len(todo) > 0 {
		gtx.Execute(op.InvalidateCmd{})
	}
	u.flushChanges(gtx)
}

func (u *UI) flushChanges(gtx layout.Context) {
	if !u.saveAt.IsZero() {
		if time.Now().After(u.saveAt) {
			u.try(u.save)
		} else {
			gtx.Execute(op.InvalidateCmd{At: u.saveAt})
		}
	}
	for at, fn := range map[*time.Time]func(){&u.setAt: u.saveSettings, &u.barSave: u.saveBar} {
		if at.IsZero() {
			continue
		}
		if time.Now().After(*at) {
			*at = time.Time{}
			u.try(fn)
		} else {
			gtx.Execute(op.InvalidateCmd{At: *at})
		}
	}
	if u.frame%240 == 0 {
		for k, v := range u.buttons {
			if u.frame-v.frame > 5 {
				delete(u.buttons, k)
			}
		}
	}
}

func (u *UI) later(fn func()) {
	if fn != nil {
		u.next = append(u.next, fn)
	}
}

func (u *UI) clipboard(gtx layout.Context) {
	event.Op(gtx.Ops, &u.clipPending)
	for {
		ev, ok := gtx.Event(transfer.TargetFilter{Target: &u.clipPending, Type: "application/text"})
		if !ok {
			break
		}
		if e, ok := ev.(transfer.DataEvent); ok {
			r := e.Open()
			b, err := io.ReadAll(io.LimitReader(r, (8<<20)+1))
			r.Close()
			cb := u.clipRead
			u.clipRead = nil
			if err == nil && len(b) <= 8<<20 && cb != nil {
				cb(string(b))
			} else {
				u.toast("Cannot read clipboard or selection exceeds 8 MiB")
			}
		}
	}
	if u.clipPending {
		gtx.Execute(clipboard.ReadCmd{Tag: &u.clipPending})
		u.clipPending = false
	}
	if u.clipWrite != "" {
		gtx.Execute(clipboard.WriteCmd{Type: "application/text", Data: io.NopCloser(strings.NewReader(u.clipWrite))})
		u.clipWrite = ""
	}
}

func (u *UI) copy(s string) {
	if s != "" && !u.profileKey.ScreenLocked() && u.gate == nil {
		u.clipWrite = s
		u.toast("Copied to clipboard")
		u.wake()
	}
}

func (u *UI) read(cb func(string)) {
	if u.gate != nil || u.profileKey.ScreenLocked() {
		return
	}
	u.clipRead = cb
	u.clipPending = true
	u.wake()
}

func (u *UI) Clipboard() (string, error) {
	if u.profileKey.ScreenLocked() {
		return "", errors.New("GigaPuTTY is locked")
	}
	reply := make(chan string, 1)
	u.post(func() { u.read(func(s string) { reply <- s }) })
	select {
	case s := <-reply:
		return s, nil
	case <-u.done:
	case <-time.After(5 * time.Second):
	}
	return "", errors.New("clipboard unavailable")
}

func (u *UI) OpenURL(url string) {
	if u.security.Strict() {
		u.toast("STIG hardening blocks opening external links.")
		return
	}
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return
	}
	name := "xdg-open"
	args := []string{url}
	switch runtime.GOOS {
	case "windows":
		name = "rundll32.exe"
		args = []string{"url.dll,FileProtocolHandler", url}
	case "darwin":
		name = "open"
	}
	u.task(func() error { return browse(name, args...) })
}

var browse = func(name string, args ...string) error { return exec.Command(name, args...).Run() }

func (u *UI) choose(title, initial string, dirs, many, save bool) ([]string, error) {
	result := make(chan []string, 1)
	u.post(func() { u.picker(title, initial, dirs, many, save, func(paths []string) { result <- paths }) })
	select {
	case paths := <-result:
		return paths, nil
	case <-u.done:
		return nil, errors.New("window closed")
	}
}

func (u *UI) OpenFiles(title string, multiple bool) ([]string, error) {
	return u.choose(title, "", false, multiple, false)
}

func (u *UI) OpenDir(title string) (string, error) {
	p, e := u.choose(title, "", true, false, false)
	if len(p) == 0 {
		return "", e
	}
	return p[0], e
}

func (u *UI) SaveFile(title, name string) (string, error) {
	p, e := u.choose(title, name, false, false, true)
	if len(p) == 0 {
		return "", e
	}
	return p[0], e
}

// Persist the same workspace schema as earlier versions. An unsaved command,
// shell or credential must never become a startup instruction.
type tree struct {
	Kind     string    `json:"kind"`
	ID       string    `json:"id,omitempty"`
	Active   string    `json:"active,omitempty"`
	Tabs     []string  `json:"tabs,omitempty"`
	Children []*tree   `json:"children,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	Sizes    []float64 `json:"sizes,omitempty"`
}
type savedSpace struct {
	Name  string   `json:"name"`
	Root  *tree    `json:"root"`
	Focus string   `json:"focus"`
	Full  bool     `json:"full,omitempty"`
	Wait  []*tree  `json:"wait,omitempty"`  // tiles without a place
	Order []string `json:"order,omitempty"` // of the tabs in the bar
}
type memory struct {
	At     int                        `json:"at"`
	Spaces []savedSpace               `json:"spaces"`
	Tabs   map[string]json.RawMessage `json:"tabs"`
}

func safeSession(s model.Session) *model.Session {
	if s.Protocol == model.ProtoLocal || s.Protocol == model.ProtoKube || s.Proxy.Kind != "" || len(s.SSH.Jump) > 0 {
		return nil
	}
	return &model.Session{Protocol: s.Protocol, Host: s.Host, Name: first(s.Host, s.Serial.Device), Port: s.Port, Serial: s.Serial, Username: s.Username, Production: s.Production, Criticality: s.Criticality}
}

const emptyTile = "empty:"

func (u *UI) restore() {
	raw, err := u.a.UIState("open")
	if err != nil {
		u.problem(err)
		return
	}
	var m memory
	if json.Unmarshal(raw, &m) != nil || len(m.Spaces) == 0 {
		return
	}
	u.spaces = nil
	seen := map[string]*tab{}
	open := func(id string) *tab {
		if seen[id] != nil {
			return nil
		}
		if strings.HasPrefix(id, emptyTile) {
			seen[id] = u.blankTab()
			return seen[id]
		}
		v, ok := m.Tabs[id]
		if !ok {
			return nil
		}
		var ref string
		var quick *model.Session
		if json.Unmarshal(v, &ref) != nil {
			var x model.Session
			if json.Unmarshal(v, &x) != nil {
				return nil
			}
			if quick = safeSession(x); quick == nil {
				return nil
			}
		}
		info, err := u.a.RestoreTab(ref, quick)
		if err != nil {
			return nil
		}
		if u.comparing() {
			u.hideCompare()
		}
		t := u.numbered(&tab{ui: u, info: info})
		t.reset(info)
		u.tabs[info.ID], seen[id] = t, t
		return t
	}
	for _, s := range m.Spaces {
		w := &space{name: first(s.Name, "Workspace"), full: s.Full}
		var walk func(*tree, int) *node
		walk = func(n *tree, depth int) *node {
			if n == nil || depth > 12 {
				return nil
			}
			if n.Kind != "split" {
				var tabs []*tab
				var active *tab
				for _, id := range n.Tabs {
					if t := open(id); t != nil {
						tabs = append(tabs, t)
						if id == n.Active {
							active = t
						}
					}
				}
				if len(tabs) == 0 {
					return nil
				}
				l := tile(tabs...)
				if active != nil {
					l.active = active
				}
				return l
			}
			x := &node{dir: firstIf(n.Dir == "col", "col", "row")}
			total := 0.0
			for i, k := range n.Children {
				if v := walk(k, depth+1); v != nil {
					size := .5
					if i < len(n.Sizes) && n.Sizes[i] > .02 && n.Sizes[i] <= 1 {
						size = n.Sizes[i]
					}
					total += size
					x.kids, x.sizes = append(x.kids, v), append(x.sizes, size)
				}
			}
			for i := range x.sizes {
				x.sizes[i] /= total
			}
			return tidy(x)
		}
		w.root = walk(s.Root, 0)
		for _, x := range s.Wait {
			if l := walk(x, 12); l != nil && l.dir == "" {
				if w.root == nil {
					w.root = l
				} else {
					w.aside(l)
				}
			}
		}
		for _, id := range s.Order {
			if t := seen[id]; t != nil {
				u.numbered(t)
			}
		}
		// Earlier versions stacked sessions by themselves. They come apart once.
		if s.Order == nil {
			for _, l := range w.root.leaves() {
				for _, t := range slices.Clone(l.tabs) {
					if t != l.active {
						without(l, t)
						if !t.blank {
							w.wait = append(w.wait, tile(t))
						}
					}
				}
			}
		}
		if w.root != nil {
			if w.focus = seen[s.Focus]; w.focus == nil || w.root.of(w.focus) == nil {
				w.focus = w.root.leaves()[0].active
			}
			w.full = w.full && len(w.root.leaves()) > 1
		}
		u.spaces = append(u.spaces, w)
	}
	u.space = min(max(m.At, 0), len(u.spaces)-1)
	u.refocus()
}

func (u *UI) scheduleSave() { u.saveAt = time.Now().Add(400 * time.Millisecond) }

func (u *UI) memory() []byte {
	m := memory{At: u.space, Tabs: map[string]json.RawMessage{}}
	n := 0
	name := func(t *tab) string {
		if t.blank {
			n++
			return emptyTile + digits(n)
		}
		x := t.info
		if x.Private || x.Temporary || x.Deleted {
			return ""
		}
		var what any = x.Session.ID
		if x.Session.ID == "" {
			safe := safeSession(x.Session)
			if safe == nil {
				return ""
			}
			what = safe
		}
		m.Tabs[x.ID], _ = json.Marshal(what)
		return x.ID
	}
	for _, w := range u.spaces {
		s := savedSpace{Name: w.name, Full: w.full}
		names := map[*tab]string{}
		var walk func(*node) *tree
		walk = func(n *node) *tree {
			if n == nil {
				return nil
			}
			if n.dir == "" {
				l := &tree{Kind: "leaf", ID: n.id}
				for _, t := range n.tabs {
					id := name(t)
					if id == "" {
						continue
					}
					l.Tabs, names[t] = append(l.Tabs, id), id
					if t == n.active {
						l.Active = id
					}
					if t == w.focus {
						s.Focus = id
					}
				}
				if len(l.Tabs) == 0 {
					return nil
				}
				l.Active = first(l.Active, l.Tabs[0])
				return l
			}
			x := &tree{Kind: "split", ID: n.id, Dir: n.dir}
			total := 0.0
			for i, k := range n.kids {
				if v := walk(k); v != nil {
					x.Children, x.Sizes = append(x.Children, v), append(x.Sizes, n.sizes[i])
					total += n.sizes[i]
				}
			}
			if len(x.Children) < 2 {
				if len(x.Children) == 1 {
					return x.Children[0]
				}
				return nil
			}
			for i := range x.Sizes {
				x.Sizes[i] /= total
			}
			return x
		}
		s.Root = walk(w.root)
		for _, l := range w.wait {
			if x := walk(l); x != nil {
				s.Wait = append(s.Wait, x)
			}
		}
		for _, t := range w.ordered() {
			if id := names[t]; id != "" {
				s.Order = append(s.Order, id)
			}
		}
		if s.Focus == "" && s.Root != nil {
			l := s.Root
			for l.Kind == "split" {
				l = l.Children[0]
			}
			s.Focus = l.Active
		}
		m.Spaces = append(m.Spaces, s)
	}
	raw, _ := json.Marshal(m)
	return raw
}

func (u *UI) save() {
	u.saveAt = time.Time{}
	if u.a == nil {
		return
	}
	var raw []byte
	if u.state.Settings.RestoreTabs {
		raw = u.memory()
	}
	if u.saved != string(raw) {
		if err := u.a.SetUIState("open", raw); err != nil {
			u.problem(err)
		} else {
			u.saved = string(raw)
		}
	}
}

func (u *UI) saveLook() { u.storeLook(false) }

// saveThemes also saves the list of one's own themes. It is left alone
// otherwise, because settings from another computer can add to it.
func (u *UI) saveThemes() { u.storeLook(true) }

func (u *UI) storeLook(themes bool) {
	raw, err := u.a.UIState("window")
	if err != nil {
		u.problem(err)
		return
	}
	var v map[string]any
	if len(raw) > 0 && string(raw) != "null" {
		if err = json.Unmarshal(raw, &v); err != nil {
			u.problem(err)
			return
		}
	}
	if v == nil {
		v = map[string]any{}
	}
	p, _ := v["panels"].(map[string]any)
	if p == nil {
		p = map[string]any{}
		v["panels"] = p
	}
	p["side"] = !u.hideSide
	p["bar"] = !u.hideBar
	p["sideWidth"], p["paneWidth"] = u.sideWidth, u.paneWidth
	p["lines"] = u.barLines
	p["pane"] = u.pane
	p["locked"] = true
	p["layout"] = first(u.preset, "full")
	p["hideAutomation"], p["hideServers"] = u.hideAutomation, u.hideServers
	p["closed"] = u.collapsed
	look, _ := v["look"].(map[string]any)
	if look == nil {
		look = map[string]any{}
		v["look"] = look
	}
	look["theme"] = u.look
	look["reduceMotion"] = u.reduceMotion
	look["font"] = u.fontName
	look["term"] = first(u.terminalMode, "follow")
	if themes {
		look["custom"] = u.custom
	}
	b, _ := json.Marshal(v)
	u.problem(u.a.SetUIState("window", b))
}
