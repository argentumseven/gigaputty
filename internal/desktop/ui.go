// Package desktop is the native GigaPuTTY window. All view state belongs to
// the frame goroutine. Workers only post messages and never wait for a frame
// while holding an application lock.
package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"gioui.org/font"
	"gioui.org/io/clipboard"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/transfer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

type UI struct {
	a            *app.App
	state        app.State
	rules        app.RuleSets
	wake         func()
	mu           sync.Mutex
	queue        []func()
	done         chan struct{}
	theme        *material.Theme
	dots         dotTexture
	reduceMotion bool
	dim          uint8
	fade         time.Time
	palette
	buttons                           map[string]*hit
	custom                            []customTheme
	terminalMode                      string
	look, fontName                    string
	uiFont                            font.Typeface
	hideBar, barUnlocked              bool
	preset                            string
	hideAutomation, hideServers       bool
	sideWidth                         int
	empty                             tab
	collapsed                         map[string]bool
	placement                         int
	frame                             int
	next                              []func()
	modal                             []*dialog
	focus                             event.Tag
	quick, filter                     widget.Editor
	private, hideSide, home, quitting bool
	proto, message, tip               string
	expires, lastActive               time.Time
	tabs                              map[string]*tab
	spaces                            []*space
	space                             int
	sideList                          widget.List
	recentList                        widget.List
	cast                              map[string]int
	clipRead                          func(string)
	clipPending                       bool
	clipWrite                         string
	saveAt                            time.Time
	saved                             string
	jobs                              map[string]job
	runs                              map[string]string
	letters                           letters
	sheets                            map[string]*sheet
	patterns                          sync.Map // compiled patterns, shared by the sheets
}
type space struct {
	previous string
	name     string
	tabs     []*tab
	current  int
	split    string
}
type job struct {
	ID, Tab, Name, State, Error string
	Done, Size                  int64
}

func New(wake func()) *UI {
	t := material.NewTheme()
	t.Shaper = newShaper()
	u := &UI{theme: t, wake: wake, done: make(chan struct{}), buttons: map[string]*hit{}, look: "faceplate", sideWidth: 214, collapsed: map[string]bool{}, proto: "ssh",
		tabs: map[string]*tab{}, spaces: []*space{{name: "Workspace 1"}}, jobs: map[string]job{}, runs: map[string]string{}}
	u.quick.SingleLine = true
	u.quick.Submit = true
	u.filter.SingleLine = true
	u.filter.Submit = true
	u.sideList.Axis = layout.Vertical
	u.recentList.Axis = layout.Vertical
	u.focus = &u.quick
	return u
}

func (u *UI) Attach(a *app.App) {
	u.a = a
	u.state = a.State()
	u.rules = a.RuleSets()
	u.empty.ui = u
	if raw, err := a.UIState("window"); err == nil {
		var v struct {
			Panels struct {
				Side, Bar                   *bool
				Layout                      string
				HideAutomation, HideServers bool
				Closed                      map[string]bool
				SideWidth                   int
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
		u.info("Profile needs attention", strings.Join(u.state.Problems, "\n"))
	}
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
		u.wake()
	}
}

func (u *UI) drain() {
	u.mu.Lock()
	events := u.queue
	u.queue = nil
	u.mu.Unlock()
	for _, fn := range events {
		fn()
	}
}

func (u *UI) Stop() {
	close(u.done)
	u.save()
	for _, t := range u.tabs {
		t.stop()
	}
}

func (u *UI) Quitting() bool { return u.quitting }
func (u *UI) CanClose() bool { return u.quitting || app.OpenCount(u.a) == 0 }
func (u *UI) AskQuit() {
	if u.CanClose() {
		u.quitting = true
		u.wake()
		return
	}
	if d := u.top(); d != nil && d.quit {
		return
	}
	d := u.confirm("Close GigaPuTTY?", fmt.Sprintf("Close %d connected sessions and exit?", app.OpenCount(u.a)), "Close and exit", func() { u.quitting = true })
	d.quit = true
}

func (u *UI) task(work func() error) {
	go func() {
		if err := work(); err != nil {
			u.post(func() { u.problem(err) })
		}
	}()
}

func fetch[T any](u *UI, work func() (T, error), apply func(T)) {
	go func() {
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

func (u *UI) toast(s string) { u.message = s; u.expires = time.Now().Add(6 * time.Second) }
func (u *UI) problem(err error) {
	if err != nil {
		u.info("GigaPuTTY", err.Error())
	}
}

func (u *UI) changed() {
	wasLocked := u.state.Vault.Locked
	u.state = u.a.State()
	if !wasLocked && u.state.Vault.Locked {
		// Password entries, pending confirmations and broadcast selection
		// belong to the unlocked session. Explicitly cancel outstanding asks.
		u.cast, u.clipRead, u.clipWrite = nil, nil, ""
		clear(u.runs)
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

func (u *UI) activeNow() {
	if time.Since(u.lastActive) > time.Second {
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
				t.reset(info)
			}
			before := t.info
			t.info = info
			if before.Detected != info.Detected || before.Session.ID != info.Session.ID {
				t.restyle()
			}
			if info.State == "closed" {
				u.uncast(t)
				if info.Ended && before.State != "closed" && (u.state.Settings.OnEnd == "close" || u.state.Settings.OnEnd == "auto" && info.Session.Protocol == "local") {
					u.a.CloseTab(info.ID)
				}
			}
			if before.State != "open" && info.State == "open" && model.FilesOnly(info.Session.Protocol) {
				u.files(t, "")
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
			if text, ok := data.(string); ok {
				u.toast(text)
			}
		case "notice":
			var n struct{ Text string }
			decode(data, &n)
			u.toast(n.Text)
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
			if data == "rules" || data == "settings" || data == "highlight" {
				u.rules = u.a.RuleSets()
				if data != "settings" {
					u.sheets = nil
				}
				for _, t := range u.tabs {
					t.restyle()
				}
			}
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
			if j.State == "failed" {
				u.toast(j.Name + " · " + j.Error)
			} else if j.State == "done" {
				u.toast(j.Name + " complete")
			}
		case "trigger":
			var e struct{ Line, Text string }
			decode(data, &e)
			u.toast(first(e.Text, e.Line))
		case "print", "run":
			var r struct{ Script, ID, Text, Add, State string }
			decode(data, &r)
			k := first(r.ID, r.Script)
			s := u.runs[k] + r.Text + r.Add
			if len(s) > 256<<10 {
				s = s[len(s)-(256<<10):]
			}
			u.runs[k] = s
			if r.State != "" {
				u.toast(k + " · " + r.State)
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
		}
		u.a.Ack(id, len(b))
	})
}

func (u *UI) current() *tab {
	w := u.spaces[u.space]
	if u.home || len(w.tabs) == 0 {
		return nil
	}
	return w.tabs[w.current]
}

func (u *UI) selectTab(i int) {
	w := u.spaces[u.space]
	if i < 0 || i >= len(w.tabs) {
		return
	}
	u.home = false
	if len(u.cast) > 0 {
		if _, ok := u.cast[w.tabs[i].info.ID]; !ok {
			u.cast = nil
			u.toast("Broadcast stopped")
		}
	}
	w.current = i
	t := w.tabs[i]
	t.unread = false
	u.focus = t
	u.scheduleSave()
}

func (u *UI) add(info app.TabInfo) {
	if u.tabs[info.ID] != nil {
		return
	}
	w := u.spaces[u.space]
	t := &tab{ui: u, info: info}
	t.reset(info)
	u.tabs[info.ID] = t
	w.tabs = append(w.tabs, t)
	u.selectTab(len(w.tabs) - 1)
}

func (u *UI) remove(id string) {
	t := u.tabs[id]
	if t == nil {
		return
	}
	u.uncast(t)
	t.stop()
	delete(u.tabs, id)
	for _, w := range u.spaces {
		if i := slices.Index(w.tabs, t); i >= 0 {
			w.tabs = slices.Delete(w.tabs, i, i+1)
			if w.current > i || w.current >= len(w.tabs) {
				w.current = max(0, w.current-1)
			}
			if len(w.tabs) < 2 {
				w.split = ""
			}
		}
	}
	u.refocus()
	u.scheduleSave()
}

func (u *UI) refocus() {
	if d := u.top(); d != nil {
		u.focus = d.firstFocus()
	} else if t := u.current(); t != nil {
		u.focus = t
	} else {
		u.focus = &u.quick
	}
}

func (u *UI) launch(s model.Session, private bool) {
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
		return
	}
	u.add(info)
}

func (u *UI) closeTab(t *tab) {
	if t == nil {
		return
	}
	run := func() { u.a.CloseTab(t.info.ID) }
	if t.info.State == "open" && (u.state.Settings.ConfirmClose || t.info.Session.Production) {
		u.confirm("Disconnect and close?", t.title(), "Close session", run)
	} else {
		run()
	}
}

func (u *UI) Layout(gtx layout.Context) {
	u.frame++
	u.tip = ""
	u.drain()
	u.clipboard(gtx)
	u.shortcuts(gtx)
	c := canvas{u, gtx}
	background := c
	if u.top() != nil {
		background.gtx = gtx.Disabled()
	}
	background.draw()
	c.overlays()
	if u.focus != nil {
		gtx.Execute(key.FocusCmd{Tag: u.focus})
		u.focus = nil
	}
	todo := u.next
	u.next = nil
	for _, fn := range todo {
		u.activeNow()
		fn()
	}
	if len(todo) > 0 {
		gtx.Execute(op.InvalidateCmd{})
	}
	if !u.saveAt.IsZero() {
		if time.Now().After(u.saveAt) {
			u.save()
		} else {
			gtx.Execute(op.InvalidateCmd{At: u.saveAt})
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
	if s != "" {
		u.clipWrite = s
		u.toast("Copied to clipboard")
		u.wake()
	}
}

func (u *UI) read(cb func(string)) { u.clipRead = cb; u.clipPending = true; u.wake() }
func (u *UI) Clipboard() (string, error) {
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
	u.task(func() error { return exec.Command(name, args...).Run() })
}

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
	Name  string `json:"name"`
	Root  *tree  `json:"root"`
	Focus string `json:"focus"`
}
type memory struct {
	At     int                        `json:"at"`
	Spaces []savedSpace               `json:"spaces"`
	Tabs   map[string]json.RawMessage `json:"tabs"`
}

func safeSession(s model.Session) *model.Session {
	if s.Protocol == model.ProtoLocal || s.Proxy.Kind != "" || len(s.SSH.Jump) > 0 {
		return nil
	}
	return &model.Session{Protocol: s.Protocol, Host: s.Host, Name: first(s.Host, s.Serial.Device), Port: s.Port, Serial: s.Serial, Username: s.Username, Production: s.Production, Criticality: s.Criticality}
}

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
	seen := map[string]bool{}
	for i, s := range m.Spaces {
		w := &space{name: s.Name}
		u.spaces = append(u.spaces, w)
		u.space = i
		focus := -1
		var walk func(*tree)
		walk = func(n *tree) {
			if n == nil {
				return
			}
			if n.Kind == "split" {
				w.split = n.Dir
			}
			for _, id := range n.Tabs {
				if seen[id] {
					continue
				}
				seen[id] = true
				v, ok := m.Tabs[id]
				if !ok {
					continue
				}
				var ref string
				var quick *model.Session
				if json.Unmarshal(v, &ref) != nil {
					var x model.Session
					if json.Unmarshal(v, &x) != nil {
						continue
					}
					quick = safeSession(x)
					if quick == nil {
						continue
					}
				}
				if t, e := u.a.RestoreTab(ref, quick); e == nil {
					u.add(t)
					if id == s.Focus {
						focus = len(w.tabs) - 1
					}
				}
			}
			for _, child := range n.Children {
				walk(child)
			}
		}
		walk(s.Root)
		if focus >= 0 {
			w.current = focus
		}
	}
	u.space = min(max(m.At, 0), len(u.spaces)-1)
	u.refocus()
}

func (u *UI) scheduleSave() { u.saveAt = time.Now().Add(400 * time.Millisecond) }
func (u *UI) save() {
	u.saveAt = time.Time{}
	if u.a == nil {
		return
	}
	var raw []byte
	if u.state.Settings.RestoreTabs {
		m := memory{At: u.space, Tabs: map[string]json.RawMessage{}}
		for _, w := range u.spaces {
			s := savedSpace{Name: w.name}
			var ids []string
			for i, t := range w.tabs {
				x := t.info
				if x.Private || x.Temporary || x.Deleted {
					continue
				}
				var what any = x.Session.ID
				if x.Session.ID == "" {
					safe := safeSession(x.Session)
					if safe == nil {
						continue
					}
					what = safe
				}
				m.Tabs[x.ID], _ = json.Marshal(what)
				ids = append(ids, x.ID)
				if i == w.current {
					s.Focus = x.ID
				}
			}
			if len(ids) > 0 {
				s.Focus = first(s.Focus, ids[0])
				if w.split != "" && len(ids) > 1 {
					s.Root = &tree{Kind: "split", Dir: w.split}
					for _, id := range ids {
						s.Root.Children = append(s.Root.Children, &tree{Kind: "leaf", ID: id, Tabs: []string{id}, Active: id})
						s.Root.Sizes = append(s.Root.Sizes, 1/float64(len(ids)))
					}
				} else {
					s.Root = &tree{Kind: "leaf", ID: ids[0], Tabs: ids, Active: s.Focus}
				}
			}
			m.Spaces = append(m.Spaces, s)
		}
		raw, _ = json.Marshal(m)
	}
	if u.saved != string(raw) {
		if err := u.a.SetUIState("open", raw); err != nil {
			u.toast(err.Error())
		} else {
			u.saved = string(raw)
		}
	}
}

func (u *UI) toggleSide() {
	u.hideSide = !u.hideSide
	u.saveLook()
}

func (u *UI) saveLook() {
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
	p["sideWidth"] = u.sideWidth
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
	b, _ := json.Marshal(v)
	u.problem(u.a.SetUIState("window", b))
}
