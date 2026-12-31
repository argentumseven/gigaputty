package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Take the mock connection out of the tab list before shutdown. It implements
// writes only, without a system shell or a terminal to close.
func replyTab(t *testing.T, a *App, session model.Session, private bool) (*Tab, *historyWire) {
	t.Helper()
	info, err := a.newTab(session, nil, private)
	if err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(info.ID)
	wire := &historyWire{}
	tab.mu.Lock()
	tab.life, tab.cancel = context.WithCancel(a.ctx)
	tab.state, tab.conn, tab.gen = "open", wire, 1
	tab.mu.Unlock()
	t.Cleanup(func() {
		tab.cancel()
		a.mu.Lock()
		delete(a.tabs, tab.ID)
		a.mu.Unlock()
	})
	return tab, wire
}

func (w *window) nextApproval() string {
	w.t.Helper()
	select {
	case id := <-w.confirm:
		return id
	case <-time.After(5 * time.Second):
		w.t.Fatal("missing approval")
		return ""
	}
}

func (w *window) waitForReplies() {
	w.t.Helper()
	w.wait("all trigger jobs ended", func() bool {
		n := 0
		for _, j := range w.jobs {
			if j.State == "running" {
				n++
			} else {
				n--
			}
		}
		return n == 0
	})
}

func TestOutputReplyApproval(t *testing.T) {
	for _, tc := range []struct {
		name, protocol, text string
		production, private  bool
		answer               any
		prompt               bool
		want                 string
	}{
		{"local dismissed", "local", `fixed\r`, false, false, nil, true, ""},
		{"local declined", "local", `fixed\r`, false, false, false, true, ""},
		{"local approved", "local", `fixed\r`, false, false, true, true, "fixed\r"},
		{"local dynamic", "local", `{{session}}\r`, false, false, true, true, "Lab\r"},
		{"local private", "local", `fixed\r`, false, true, true, false, ""},
		{"SSH fixed", "ssh", `fixed\r`, false, false, nil, false, "fixed\r"},
		{"serial fixed", "serial", `fixed\r`, false, false, nil, false, "fixed\r"},
		{"SSH dynamic", "ssh", `{{session}}\r`, false, false, false, true, ""},
		{"SSH production", "ssh", `fixed\r`, true, false, false, true, ""},
		{"SSH private", "ssh", `fixed\r`, false, true, true, false, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, w := open(t)
			w.says("confirm", tc.answer)
			tab, wire := replyTab(t, a, model.Session{Protocol: tc.protocol, Name: "Lab", Production: tc.production}, tc.private)
			if _, err := a.SaveTrigger(model.Trigger{Name: "test", Action: "send", Pattern: "^match ", Value: tc.text}); err != nil {
				t.Fatal(err)
			}
			tab.onLine("match untrusted-text")
			if tc.private {
				w.mu.Lock()
				defer w.mu.Unlock()
				if len(w.jobs) != 0 || len(w.asked) != 0 {
					t.Fatal("private reply started")
				}
				return
			}
			j := w.finished("test")
			if got := wire.sent.String(); got != tc.want || (j.State == "done") != (tc.want != "") {
				t.Fatalf("sent %q, job %+v", got, j)
			}
			q := w.questions()
			if (len(q) == 1) != tc.prompt || len(q) > 1 || strings.Contains(strings.Join(q, ""), "untrusted-text") {
				t.Fatal("unexpected approval", q)
			}
			if tc.protocol == model.ProtoLocal && (!strings.Contains(q[0], "Send once") || !strings.Contains(q[0], "Lab") || !strings.Contains(q[0], `"safe":true`)) {
				t.Fatal(q)
			}
		})
	}
}

func TestLocalReplyLifetime(t *testing.T) {
	for _, change := range []string{"disable", "reenable", "edit", "delete", "reconnect", "repeat", "snippet"} {
		t.Run(change, func(t *testing.T) {
			a, w := open(t)
			w.confirm = make(chan string, 4)
			tab, wire := replyTab(t, a, model.Session{Protocol: model.ProtoLocal}, false)
			s, err := a.SaveSnippet(model.Snippet{Name: "response", Body: `original\r`})
			if err != nil {
				t.Fatal(err)
			}
			tr, err := a.SaveTrigger(model.Trigger{Name: "first", Action: "send", Pattern: "^match$", Value: "{{snippet:response}}"})
			if err != nil {
				t.Fatal(err)
			}
			tab.onLine("match")
			id := w.nextApproval()
			if wire.sent.Len() != 0 {
				t.Fatal("sent before approval")
			}
			a.mu.Lock()
			rule := a.triggers[0]
			a.mu.Unlock()
			more := func() {
				rule.mu.Lock()
				delete(rule.last, tab.ID)
				rule.mu.Unlock()
				tab.onLine("match")
			}
			want := ""
			switch change {
			case "disable", "reenable":
				tr.Disabled = true
				_, err = a.SaveTrigger(tr)
				if err == nil && change == "reenable" {
					tr.Disabled = false
					_, err = a.SaveTrigger(tr)
				}
			case "edit":
				tr.Value = "edited"
				_, err = a.SaveTrigger(tr)
			case "delete":
				err = a.DeleteTrigger(tr.ID)
			case "reconnect":
				tab.mu.Lock()
				old := tab.cancel
				tab.gen++
				tab.life, tab.cancel = context.WithCancel(a.ctx)
				tab.mu.Unlock()
				defer old()
			case "repeat":
				// Simulate a second match after the cooldown while the first
				// question is still visible, across an unrelated rule edit.
				if _, err := a.SaveTrigger(model.Trigger{Name: "other", Pattern: "^else$", Action: "bell"}); err != nil {
					t.Fatal(err)
				}
				more()
				w.wait("duplicate suppressed", func() bool { return len(w.asked) > 1 || len(w.jobs) >= 3 })
				if len(w.questions()) != 1 {
					t.Fatal("duplicate confirmation")
				}
				want = "original\r"
			case "snippet":
				s.Body = "replacement"
				_, err = a.SaveSnippet(s)
				want = "original\r"
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Answer(id, json.RawMessage("true")); err != nil {
				t.Fatal(err)
			}
			w.waitForReplies()
			if change == "repeat" {
				more()
				next := w.nextApproval()
				if next == id || a.Answer(next, json.RawMessage("false")) != nil {
					t.Fatal("later match did not require its own approval")
				}
				w.waitForReplies()
			}
			if got := wire.sent.String(); got != want {
				t.Fatalf("sent %q, want %q", got, want)
			}
			if err := a.Answer(id, json.RawMessage("true")); err == nil {
				t.Fatal("approval reused")
			}
		})
	}
}

func TestLocalReplyScript(t *testing.T) {
	for _, change := range []string{"approve", "disable", "private"} {
		t.Run(change, func(t *testing.T) {
			a, w := open(t)
			w.confirm = make(chan string, 1)
			tab, _ := replyTab(t, a, model.Session{Name: "Lab", Protocol: model.ProtoLocal}, change == "private")
			path, err := a.SaveScript("check.js", "print('original')")
			if err != nil {
				t.Fatal(err)
			}
			tr, err := a.SaveTrigger(model.Trigger{Name: "script rule", Pattern: "^go$", Action: "script", Value: path})
			if err != nil {
				t.Fatal(err)
			}
			tab.onLine("go")
			if change == "private" {
				w.mu.Lock()
				defer w.mu.Unlock()
				if len(w.jobs) != 0 || len(w.asked) != 0 {
					t.Fatal("script started in a private tab")
				}
				return
			}
			id := w.nextApproval()
			q := strings.Join(w.questions(), "")
			if !strings.Contains(q, "Run once") || !strings.Contains(q, "Lab") || !strings.Contains(q, "check.js") || !strings.Contains(q, `"safe":true`) || strings.Contains(q, "original") {
				t.Fatal(q)
			}
			if change == "disable" {
				tr.Disabled = true
				_, err = a.SaveTrigger(tr)
			} else {
				_, err = a.SaveScript(path, "print('changed')")
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := a.Answer(id, json.RawMessage("true")); err != nil {
				t.Fatal(err)
			}
			j := w.finished("script rule")
			if change == "approve" {
				if j.State != "done" || w.finished("check.js").State != "done" || strings.TrimSpace(strings.Join(w.prints, "")) != "original" {
					t.Fatal(j, w.prints)
				}
			} else if j.State != "stopped" || len(w.prints) != 0 {
				t.Fatal(j, w.prints)
			}
		})
	}
}

func TestLocalReplyLock(t *testing.T) {
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	a := securityApp(t, dir, p, policy.Policy{})
	w := a.shell.(*window)
	w.confirm = make(chan string, 2)
	tab, wire := replyTab(t, a, model.Session{Protocol: model.ProtoLocal}, false)
	if _, err := a.SaveTrigger(model.Trigger{Name: "local", Pattern: "^go$", Action: "send", Value: "reply"}); err != nil {
		t.Fatal(err)
	}
	tab.onLine("go")
	id := w.nextApproval()
	p.LockScreen()
	LockWorkspace(a)
	w.waitForReplies()
	tab.onLine("go")
	if err := p.UnlockScreen(securePass); err != nil {
		t.Fatal(err)
	}
	if len(w.questions()) != 1 || a.Answer(id, json.RawMessage("true")) == nil || wire.sent.Len() > 0 {
		t.Fatal("lock did not cancel the pending approval")
	}
}

func TestLocalReplySignIn(t *testing.T) {
	for _, mode := range []string{"local", "disabled", "ssh"} {
		t.Run(mode, func(t *testing.T) {
			a, w := open(t)
			proto := model.ProtoLocal
			if mode == "ssh" {
				proto = model.ProtoSSH
			}
			if mode == "disabled" {
				a.admin.Off = []string{"automation"}
			}
			tab, wire := replyTab(t, a, model.Session{Name: "Lab", Protocol: proto}, false)
			steps := []model.LoginStep{{Send: `first\r`}, {Send: `second\r`}, {Send: `third\r`}}
			w.confirm = make(chan string, 3)
			j := a.start(tab.life, tab.ID, "login", "steps", func(ctx context.Context, _ *job) error {
				return tab.login(ctx, tab.stream.Mark(), steps)
			})
			if mode == "local" {
				for i, answer := range []string{"true", "false"} {
					id := w.nextApproval()
					if i == 1 && wire.sent.String() != "first\r" {
						t.Fatal("one approval covered more than one step")
					}
					if err := a.Answer(id, json.RawMessage(answer)); err != nil {
						t.Fatal(err)
					}
				}
			}
			select {
			case <-j.ended:
			case <-time.After(5 * time.Second):
				t.Fatal("sign-in did not stop")
			}
			want := map[string]string{"local": "first\r", "disabled": "", "ssh": "first\rsecond\rthird\r"}[mode]
			if wire.sent.String() != want || len(w.confirm) != 0 {
				t.Fatalf("unexpected input %q, questions %v", wire.sent.String(), w.questions())
			}
		})
	}
}

func TestLocalReplyKeepalives(t *testing.T) {
	a, w := open(t)
	settings := a.settings()
	settings.KeepAlive = model.KeepAlive{Seconds: 1, Send: `echo inherited-keepalive\r`}
	if err := a.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	s := shell(t)
	id := connect(t, a, w, s)
	s.KeepAlive = model.KeepAlive{Seconds: 1, Send: `echo saved-keepalive\r`}
	second := connect(t, a, w, s)
	// A real network connection with the same global setting provides the
	// timer, and must still receive its own keepalive.
	remote := connect(t, a, w, echoes(t))
	w.wait("network keepalive", func() bool { return strings.Count(w.text(remote), "inherited-keepalive") >= 2 })
	for _, local := range []string{id, second} {
		if err := a.Input(local, "echo manual-''input\r"); err != nil {
			t.Fatal(err)
		}
		w.wait("manual input", func() bool { return strings.Contains(w.text(local), "manual-input") })
		if strings.Contains(w.screen(local), "-keepalive") || len(w.questions()) != 0 {
			t.Fatal("a local shell handled network keepalive text")
		}
	}
}
