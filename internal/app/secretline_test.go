package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

const rightPass, wrongPass = "Right-one-1", "Wrong-one-2"

func (w *window) screen(id string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.text(id)
}

func typed(pass string) map[string]any { return map[string]any{"value": pass, "save": false} }

// press runs a macro as a button does and waits for its end.
func press(t *testing.T, a *App, w *window, id, name, text string) job {
	t.Helper()
	if err := a.RunMacro([]string{id}, name, text, ""); err != nil {
		return job{State: "failed", Error: err.Error()}
	}
	return w.finished(name)
}

// signIn runs a sign-in step, the only place for a saved password.
func signIn(t *testing.T, a *App, id, text string) job {
	t.Helper()
	tab, err := a.tab(id)
	if err == nil {
		err = tab.runMacro(a.ctx, text, &macroEnv{loginStep: 1})
	}
	if err != nil {
		return job{State: "failed", Error: err.Error()}
	}
	return job{State: "done"}
}

// A password only goes to a question that hides it.
func TestPasswordsInMacros(t *testing.T) {
	t.Parallel()
	const enable = `enable\r{{enable}}\r`
	for _, c := range []struct {
		name    string
		sw      *fakeSwitch
		before  string // is run first
		text    string
		pass    string // that the user enters
		button  bool
		error   string
		echoed  []string // what the switch shows of all
		secrets []string
		asked   string // the kinds of questions
	}{
		{name: "enable", text: enable, echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "secret"},
		{name: "with a wait", text: `enable\r{{wait:[Pp]assword:}}{{enable}}\r`, echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "secret"},
		{name: "then a command", text: enable + `show clock\r`, echoed: []string{"enable", "show clock"}, secrets: []string{rightPass}, asked: "secret"},
		{name: "another language", sw: &fakeSwitch{enable: rightPass, asks: "Mot de passe : "}, text: enable, echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "secret"},
		{name: "none is needed", sw: &fakeSwitch{enable: "-"}, text: enable + `show clock\r`, echoed: []string{"enable", "show clock"}},
		{name: "is there already", before: enable, text: enable + `show clock\r`, echoed: []string{"enable", "enable", "show clock"}, secrets: []string{rightPass}, asked: "secret"},
		{name: "a message pushes the question up", sw: &fakeSwitch{enable: rightPass, log: "\r\n*Mar  1 00:01:02.003: %LINK-3-UPDOWN: Interface Gi1/0/1, changed state to up\r\n"}, text: enable, echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "secret"},

		{name: "at a prompt", text: `{{enable}}\r`, error: "sw1 is not asking for a password, so none was sent"},
		{name: "at a prompt, the other one", text: `{{password}}\r`, error: "sw1 is not asking for a password, so none was sent"},
		{name: "not asked", text: `show clock\r{{password}}\r`, error: "sw1 did not ask for a password, so none was sent", echoed: []string{"show clock"}},
		{name: "asks for the user", text: `who\r{{password}}\r`, error: "sw1 asks for a user name, so no password was sent", echoed: []string{"who"}},
		{name: "wrong", pass: wrongPass, text: enable + `show clock\r`, error: "sw1 did not accept the enable password. You are asked for it the next time", echoed: []string{"enable"}, secrets: []string{wrongPass}, asked: "secret"},
		{name: "empty", pass: "-", text: enable, error: "there is no enable password to send", echoed: []string{"enable"}, asked: "secret"},
		{name: "unknown question", text: `locked\r{{password}}\r`, error: `it is not clear whether sw1 hides the answer to "Geheimnis:", so no password was sent. Type it in the terminal`, echoed: []string{"locked"}},
		{name: "in a command", text: `copy ftp://bob:{{password}}@x\r`, error: "{{password}} stands in a command, and the device would show it on the screen. It can only be the answer when the device asks for a password"},

		// What a button asks for follows the same rule, and is not kept.
		{name: "button", button: true, text: `enable\r{{?!Key}}\r`, echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "macro"},
		{name: "button, wrong", button: true, sw: &fakeSwitch{enable: "Another-3"}, text: `enable\r{{?!Key}}\rshow clock\r`, error: "sw1 did not accept what you entered", echoed: []string{"enable"}, secrets: []string{rightPass}, asked: "macro"},
		{name: "button at a prompt", button: true, text: `{{?!Key}}\r`, error: "sw1 is not asking for a password, so none was sent", asked: "macro"},
		{name: "button, not asked", button: true, text: `show clock\r{{?!Key}}\r`, error: "sw1 did not ask for a password, so none was sent", echoed: []string{"show clock"}, asked: "macro"},
		{name: "button, unknown question", button: true, text: `locked\r{{?!Key}}\r`, error: `it is not clear whether sw1 hides the answer to "Geheimnis:", so no password was sent. Type it in the terminal`, echoed: []string{"locked"}, asked: "macro"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			a, w := open(t)
			sw := c.sw
			if sw == nil {
				sw = &fakeSwitch{}
			}
			switch sw.enable {
			case "":
				sw.enable = rightPass
			case "-":
				sw.enable = ""
			}
			w.says("secret", typed(strings.TrimPrefix(or(c.pass, rightPass), "-")))
			w.says("macro", map[string]string{"Key": rightPass})
			w.says("confirm", true) // whoever agrees to everything does not show it either
			id := connect(t, a, w, sw.listen(t))
			w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
			if c.before != "" {
				if j := signIn(t, a, id, c.before); j.State != "done" {
					t.Fatal(j.Error)
				}
			}
			run := func() job { return signIn(t, a, id, c.text) }
			if c.button {
				run = func() job { return press(t, a, w, id, "it", c.text) }
			}
			j := run()
			if want := map[bool]string{true: "failed", false: "done"}[c.error != ""]; j.State != want || j.Error != c.error {
				t.Errorf("%s %q, want %s %q", j.State, j.Error, want, c.error)
			}
			w.wait("the last line", func() bool { e, s := sw.read(); return len(e) >= len(c.echoed) && len(s) >= len(c.secrets) })
			echoed, secrets := sw.read()
			if !slices.Equal(echoed, c.echoed) || !slices.Equal(secrets, c.secrets) {
				t.Errorf("everybody reads %q, hidden is %q", echoed, secrets)
			}
			var asked []string
			for _, q := range w.questions() {
				kind, rest, _ := strings.Cut(q, " ")
				if kind == "hostkey" {
					continue
				}
				asked = append(asked, kind)
				if strings.Contains(rest, rightPass) || strings.Contains(rest, wrongPass) {
					t.Error("the question has a password in it: " + q)
				}
			}
			if got := strings.Join(asked, " "); got != c.asked {
				t.Errorf("asked %q, want %q", got, c.asked)
			}
			for _, x := range []string{rightPass, wrongPass} {
				if strings.Contains(w.screen(id), x) {
					t.Errorf("a password is on the screen: %q", w.screen(id))
				}
			}
		})
	}
}

// A wrong password must not stay, and one that was changed on the device neither.
func TestWrongPasswordIsAskedAgain(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	sw := &fakeSwitch{enable: rightPass}
	w.says("secret", typed(wrongPass))
	id := connect(t, a, w, sw.listen(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	const enable = `enable\r{{enable}}\r`
	try := func(name, state string, questions int) {
		t.Helper()
		if j := signIn(t, a, id, enable); j.State != state {
			t.Errorf("%s: %s %s", name, j.State, j.Error)
		}
		if n := len(w.questions()); n != questions {
			t.Errorf("%s: asked %d times, want %d", name, n, questions)
		}
		a.RunMacro([]string{id}, name+" end", `\r\r{{wait 5:sw1[>#]$}}disable\r{{wait 5:sw1>$}}`, "")
		w.finished(name + " end")
	}
	try("wrong", "failed", 1)
	w.says("secret", typed(rightPass))
	try("right", "done", 2)
	try("known", "done", 2)
	sw.mu.Lock()
	sw.enable = "Another-3"
	sw.mu.Unlock()
	try("changed", "failed", 2)
	w.says("secret", typed("Another-3"))
	try("new", "done", 3)
	a.vault.Remember("x", "1")
	if !a.vault.Forget("x") || a.vault.Forget("x") {
		t.Error("the vault does not forget")
	}
}

// What is typed at the question already would be a part of the password.
func TestPasswordAfterTyping(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	sw := &fakeSwitch{enable: rightPass}
	w.says("macro", map[string]string{"Key": rightPass})
	id := connect(t, a, w, sw.listen(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	a.Input(id, "enable\r")
	w.wait("the question", func() bool { return strings.Contains(w.text(id), "Password: ") })
	a.Input(id, "abc")
	if j := press(t, a, w, id, "typed", `{{?!Key}}\r`); !strings.Contains(j.Error, "typed at the question already") {
		t.Error(j.State, j.Error)
	}
	a.Input(id, "\r")
	w.wait("the next question", func() bool { return strings.Count(w.text(id), "Password: ") == 2 })
	if j := press(t, a, w, id, "again", `{{?!Key}}\r`); j.State != "done" {
		t.Error(j.Error)
	}
	if _, secrets := sw.read(); !slices.Equal(secrets, []string{"abc", rightPass}) {
		t.Errorf("%q", secrets)
	}
}

// The terminal can repeat what is typed by itself, and a log has all that it
// shows. Neither may have the password.
func TestPasswordIsNotRepeatedHere(t *testing.T) {
	t.Parallel()
	for _, pace := range []string{"", paceStrict, paceEcho, paceFixed} {
		t.Run("pace "+pace, func(t *testing.T) {
			t.Parallel()
			a, w := open(t)
			sw := &fakeSwitch{enable: rightPass}
			w.says("macro", map[string]string{"Key": rightPass})
			s := sw.listen(t)
			log := filepath.Join(t.TempDir(), "log")
			s.Logging = model.LogOptions{Auto: "on", Path: log}
			s.Terminal = model.TerminalOptions{Pace: pace, LocalEcho: "on"}
			if pace != "" {
				s.Terminal.LocalEcho = "off" // these wait for what comes back
			}
			id := connect(t, a, w, s)
			w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
			text := `enable\r{{?!Key}}\r`
			if pace == "" { // everything is there twice, also the prompt
				text = `{{?!Key}}\r`
				a.write(t, id, "enable\r")
				w.wait("the question", func() bool { return strings.Contains(w.text(id), "Password: ") })
			}
			if j := press(t, a, w, id, "enable", text); j.State != "done" {
				t.Fatal(j.Error)
			}
			w.wait("the new prompt", func() bool { return strings.Contains(w.text(id), "sw1#") })
			if _, secrets := sw.read(); !slices.Equal(secrets, []string{rightPass}) {
				t.Errorf("%q", secrets)
			}
			tab, _ := a.tab(id)
			tab.mu.Lock()
			begun := tab.begun
			tab.mu.Unlock()
			a.CloseTab(id)
			b, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			for what, text := range map[string]string{"screen": w.screen(id), "log": string(b), "tab": begun} {
				if strings.Contains(text, rightPass) {
					t.Errorf("the password is in the %s: %q", what, text)
				}
			}
		})
	}
}

func (a *App) write(t *testing.T, id, text string) {
	t.Helper()
	tab, err := a.tab(id)
	if err == nil {
		err = tab.write(text)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// A value that is not there must not leave half a command.
func TestMissingValues(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	sw := &fakeSwitch{}
	id := connect(t, a, w, sw.listen(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	if j := press(t, a, w, id, "selection", `show int {{selection}}\r`); !strings.Contains(j.Error, "select the text") {
		t.Error(j)
	}
	// Nobody has told the name on a console.
	w.says("macro", map[string]string{"User name for sw1": " bob "})
	for i, name := range []string{"user", "user again"} {
		if j := press(t, a, w, id, name, `show user {{username}}\r`); j.State != "done" || len(w.questions()) != 1 {
			t.Error(i, j, w.questions())
		}
	}
	tab, _ := a.tab(id)
	tab.mu.Lock()
	tab.session.Host, tab.session.Port, tab.session.Protocol = "", 0, model.ProtoSerial
	tab.mu.Unlock()
	for _, tag := range []string{"host", "port"} {
		if j := press(t, a, w, id, tag, `ping {{`+tag+`}}\r`); !strings.Contains(j.Error, "this session has no") {
			t.Error(tag, j)
		}
	}
	w.wait("the last line", func() bool { e, _ := sw.read(); return len(e) >= 2 })
	if echoed, _ := sw.read(); !slices.Equal(echoed, []string{"show user bob", "show user bob"}) {
		t.Errorf("%q", echoed)
	}
}

// opened is the program with a security preset.
func opened(t *testing.T, mode string) (*App, *window, string) {
	t.Helper()
	dir := t.TempDir()
	p, err := vault.OpenProfile(dir, securePass, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := StartSecurity(p, Security{Mode: mode}); err != nil {
		t.Fatal(err)
	}
	w := &window{t: t, out: map[string]*strings.Builder{}, tabs: map[string]TabInfo{}, runs: map[string]Run{}, reply: map[string]any{}}
	a, err := New(w, Options{Dir: dir, Profile: p, Policy: &policy.Policy{}, Keyring: noKeyring{}})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	t.Cleanup(a.Shutdown)
	return a, w, dir
}

// Buttons work with every preset. None of them has a password in it, sends a
// saved one, or shows one.
func TestButtonsAndPasswords(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{DefaultSecurity, StrictSecurity} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			testButtons(t, mode)
		})
	}
}

func testButtons(t *testing.T, mode string) {
	a, w, dir := opened(t, mode)
	if a.security.Strict() != (mode == StrictSecurity) {
		t.Fatal("wrong preset")
	}
	const login = "Login-one-1"
	sw := &fakeSwitch{enable: rightPass}
	w.says("login", transport.LoginAnswer{Username: "netops", Password: login})
	w.says("confirm", true) // whoever agrees to everything does not show it either
	s := sw.ssh(t, a, login)
	id := connect(t, a, w, s)
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	a.vault.Remember(transport.EnableKey(&s), rightPass)

	// Every built-in button is allowed.
	bars, err := a.store.ButtonBars()
	if err != nil || len(bars) == 0 {
		t.Fatal(err)
	}
	for _, b := range bars {
		if _, err := a.SaveBar(b); err != nil {
			t.Errorf("%s: %v", b.Name, err)
		}
	}

	const x = "Hunter2!"
	bad := map[string]string{ // and a part of the reason
		`enable\r{{wait:assword}}` + x + `\r`:       "there is a password in the text",
		`username bob secret ` + x + `\r`:           "there is a password in the text",
		`enable\r{{?!Key|` + x + `}}\r`:             "there is a password in the text",
		`enable\r{{enable}}\r`:                      "{{enable}} is not possible",
		`{{password}}\r`:                            "{{password}} is not possible",
		`copy ftp://bob:{{password}}@x\r`:           "{{password}} is not possible",
		`{{clipboard}}\r`:                           "{{clipboard}} is not possible",
		`\v\r`:                                      `\v is not possible`,
		`username bob secret {{?!New one}}\r`:       "stands in a command",
		`username bob secret {{?Password}}\r`:       "stands in a command",
		`{{wait:nothing}}{{if:a}}{{enable}}{{end}}`: "{{enable}} is not possible",
	}
	check := func(what, text, reason string, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), x) || !strings.Contains(err.Error(), reason) {
			t.Errorf("%s with %s: %v", what, text, err)
		}
	}
	for text, reason := range bad {
		_, err := a.SaveBar(model.ButtonBar{ID: "mine", Name: "Mine", Buttons: []model.Button{{Label: "Bad", Action: "send", Value: text}}})
		check("a button", text, reason, err)
		check("the name of a button", text, "Bad: ", err)
		_, err = a.SaveSnippet(model.Snippet{Name: "bad", Body: text})
		check("a snippet", text, reason, err)
		_, err = a.SaveTrigger(model.Trigger{Name: "bad", Pattern: "x", Action: "send", Value: text})
		check("a trigger", text, reason, err)
		check("a macro", text, reason, a.RunMacro([]string{id}, "bad", text, ""))
		tab, _ := a.tab(id)
		if err := tab.runMacro(a.ctx, text, nil); err == nil { // from a script or a trigger
			t.Error("ran ", text)
		}
	}
	insert := model.Button{Label: "Bad", Action: "insert", Value: `snmp-server community ` + x}
	_, err = a.SaveBar(model.ButtonBar{ID: "mine", Name: "Mine", Buttons: []model.Button{insert}})
	check("a button that inserts", insert.Value, "Bad: there is a password in the text", err)
	check("inserted text", insert.Value, "there is a password in the text", CheckInsert(a, id, insert.Value))
	if echoed, secrets := sw.read(); len(echoed)+len(secrets) != 0 {
		t.Fatalf("something was sent: %q %q", echoed, secrets)
	}

	if _, err := a.SaveSnippet(model.Snippet{Name: "clock", Body: `show clock\r`}); err != nil {
		t.Error(err)
	}
	w.says("macro", map[string]string{"VLAN": "10", "Key": rightPass})
	run := func(name, text, problem string) {
		t.Helper()
		if j := press(t, a, w, id, name, text); problem == "" && j.State != "done" || !strings.Contains(j.Error, problem) {
			t.Errorf("%s: %s %q", name, j.State, j.Error)
		}
	}
	run("plain", `show version\r`, "")
	run("snippet", `{{snippet:clock}}`, "")
	run("ask", `show vlan id {{?VLAN}}\r`, "")
	run("loop", `{{for p:1-2}}show int {{$p}}\r{{end}}{{wait 5:sw1>$}}`, "")
	run("user", `show user {{username}}\r`, "")
	run("entered", `enable\r{{?!Key}}\r`, "")
	run("back", `disable\r{{wait 5:sw1>$}}`, "")

	// The macro waits while the user types the password in the terminal.
	if err := a.RunMacro([]string{id}, "by hand", `enable\r{{wait 20:#$}}show clock\r`, ""); err != nil {
		t.Fatal(err)
	}
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "Password: ") })
	a.Input(id, rightPass+"\r")
	if j := w.finished("by hand"); j.State != "done" {
		t.Error(j.Error)
	}

	// Text of a macro is no answer to a question for a password.
	// The window may still show the last question when it is behind.
	w.wait("the answer to be through", func() bool { return strings.HasSuffix(w.text(id), "show clock\r\nsw1#") })
	a.Input(id, "disable\renable\r")
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "Password: ") })
	run("text", `show clock\r`, "sw1 asks for a password, and a button cannot have one in its text")
	if CheckInsert(a, id, "show clock") == nil {
		t.Error("inserted text at a question for a password")
	}

	want := []string{"show version", "show clock", "show vlan id 10", "show int 1", "show int 2", "show user netops", "enable", "disable", "enable", "show clock", "disable", "enable"}
	w.wait("the last line", func() bool { e, _ := sw.read(); return len(e) >= len(want) })
	echoed, secrets := sw.read()
	if !slices.Equal(echoed, want) || !slices.Equal(secrets, []string{rightPass, rightPass}) {
		t.Errorf("everybody reads %q, hidden is %q", echoed, secrets)
	}
	for _, x := range []string{login, rightPass, x} {
		if strings.Contains(w.screen(id), x) {
			t.Error("a password is on the screen")
		}
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		b, _ := os.ReadFile(p)
		for _, x := range []string{login, rightPass, x} {
			if strings.Contains(string(b), x) {
				t.Errorf("%s has a password", p)
			}
		}
		return nil
	})
	if mode != StrictSecurity {
		return
	}

	// What runs by itself does not run with STIG hardening.
	tab, err := a.tab(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range []*macroEnv{nil, {loginStep: 1}, {trigger: &trigger{}}, {quiet: true}} {
		if err := tab.runMacro(a.ctx, `show clock\r`, env); err == nil {
			t.Error("ran by itself")
		}
	}
	if err := a.mayConnect(&model.Session{Protocol: model.ProtoSSH, Host: "x", LoginSteps: []model.LoginStep{{Send: "x"}}}); err == nil {
		t.Error("sign-in steps")
	}
	a.lockVault()
	if _, ok := a.vault.Get(transport.EnableKey(&s)); ok {
		t.Error("the enable password is still there")
	}
}

// What was read before an answer came does not count together with the answer.
func TestQuietEndsWithOutput(t *testing.T) {
	var s textstream.Stream
	s.Write([]byte("Password: "))
	time.Sleep(20 * time.Millisecond)
	_, quiet, more := s.Next()
	if !quietFor(10*time.Millisecond, quiet, more) || quietFor(time.Hour, quiet, more) {
		t.Fatal("wrong time: ", quiet)
	}
	s.Write([]byte("\r\nsw1#"))
	if quietFor(10*time.Millisecond, quiet, more) {
		t.Fatal("an answer came in the meantime")
	}
}

// Recording makes a button, so it works there too. A password is not in it.
func TestRecordWithHardening(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	sw := &fakeSwitch{enable: rightPass}
	id := connect(t, a, w, sw.listen(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
	a.Record(id, true)
	a.Input(id, "enable\r")
	w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "Password: ") })
	a.Input(id, rightPass+"\r")
	w.wait("a prompt", func() bool { return strings.HasSuffix(w.text(id), "sw1#") })
	a.Input(id, "show clock\r")
	w.wait("the next prompt", func() bool { return strings.Count(w.text(id), "sw1#") == 2 })
	text, err := a.Record(id, false)
	if err != nil || strings.Contains(text, rightPass) || !strings.Contains(text, "{{?!Hidden input}}") {
		t.Fatal(text, err)
	}
	// It runs again.
	a.Input(id, "disable\r")
	w.wait("the first prompt", func() bool { return strings.HasSuffix(w.text(id), "sw1>") })
	w.says("macro", map[string]string{"Hidden input": rightPass})
	if j := press(t, a, w, id, "recorded", text); j.State != "done" {
		t.Fatalf("%s: %s", text, j.Error)
	}
	if _, secrets := sw.read(); !slices.Equal(secrets, []string{rightPass, rightPass}) {
		t.Errorf("%q", secrets)
	}
}

// Every example of the help does on a device what it says.
func TestHelpExamples(t *testing.T) {
	t.Parallel()
	commands := map[string]string{ // the last command that the device gets
		`show ip ospf\r{{wait:#$}}`:                 "! no OSPF",
		`show interfaces status | include err`:      "show interfaces Gi1/0/9",
		`show mac address-table | include {{?MAC}}`: "show interfaces Gi1/0/7",
		`show clock\r{{wait:(\d+:\d+)}}`:            "! it is 14:05",
		`show {{?Show|ip route|interfaces}}`:        "show interfaces description",
		`{{for v:10,20,30-32}}`:                     "vlan 32",
		`{{for port:{{?Ports|Gi1/0/1-4}}}}`:         "show interfaces Gi1/0/4",
		`copy running-config tftp`:                  "copy running-config tftp://10.0.0.5/sw1.cfg",
		`show interfaces {{selection}}`:             "show interfaces Gi1/0/3",
		`show users`:                                "show users | include netops",
		`enable\r{{wait`:                            "terminal length 0",
	}
	for _, section := range macro.Help() {
		for _, e := range section.Entries {
			if e.Example == "" {
				continue
			}
			t.Run(e.Example, func(t *testing.T) {
				t.Parallel()
				a, w := open(t)
				sw := &fakeSwitch{enable: rightPass, answers: map[string]string{
					"show ip ospf":      "%OSPF: OSPF is not enabled\n",
					"show clock":        "*14:05:00.123 UTC Mon Mar 9 2026\n",
					"copy run start":    "Destination filename [startup-config]? ",
					"show tech-support": "sw1#show version\n#\nsw1#show running-config\n",
					"show mac address-table | include 0011.2233.4455": "  10    0011.2233.4455    DYNAMIC     Gi1/0/7\n",
					"show interfaces status | include err-disabled":   "Gi1/0/9   uplink   err-disabled 1   auto   auto\n",
				}}
				w.says("secret", typed(rightPass))
				w.says("macro", map[string]string{"MAC": "0011.2233.4455", "VLAN": "10", "Address": "10.0.0.1", "Speed": "auto", "Show": "interfaces", "Ports": "Gi1/0/1-4", "Enable password": rightPass, "User name for sw1": "netops"})
				id := connect(t, a, w, sw.listen(t))
				w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw1>") })
				if !strings.HasPrefix(e.Example, "enable") {
					if j := signIn(t, a, id, `enable\r{{enable}}\r`); j.State != "done" {
						t.Fatal(j.Error)
					}
				}
				if err := a.RunMacro([]string{id}, "example", e.Example, "Gi1/0/3"); err != nil {
					t.Fatal(err)
				}
				if strings.HasPrefix(e.Example, `enable\r{{wait`) {
					w.wait("the question", func() bool { return strings.HasSuffix(w.text(id), "Password: ") })
					a.Input(id, rightPass+"\r")
				}
				if j := w.finished("example"); j.State != "done" {
					t.Fatalf("%s %s\n%s", j.State, j.Error, w.screen(id))
				}
				for start, want := range commands {
					if strings.HasPrefix(e.Example, start) {
						w.wait(want, func() bool { l, _ := sw.read(); return len(l) > 0 && l[len(l)-1] == want })
					}
				}
			})
		}
	}
}

func TestValueSource(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	id := connect(t, a, w, (&fakeSwitch{}).listen(t))
	for name, want := range map[string]string{"username": "sw1: not known, so you are asked", "host": "sw1: 127.0.0.1", "date": "", "password": "", "enable": ""} {
		if got := ValueSource(a, id, name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
	if ValueSource(a, "none", "host") != "" {
		t.Error("a tab that is not there")
	}
}
