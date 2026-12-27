package desktop

import (
	"bytes"
	"encoding/json"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func waitFor(t testing.TB, u *UI, ready func() bool) {
	t.Helper()
	end := time.Now().Add(12 * time.Second)
	for time.Now().Before(end) {
		u.drain()
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	if d := u.top(); d != nil {
		t.Log(d.title, d.problem)
	}
	if tab := u.current(); tab != nil {
		t.Log(tab.info.State, tab.info.Error, tab.all())
	}
	t.Fatal("timed out")
}

func TestQuickAddress(t *testing.T) {
	for text, port := range map[string]int{"ops@host": 22, "telnet://r:222": 222, "ops@[::1]:24": 24, "2001:db8::1": 22, "sftp://example.test": 22, "scp://user@example.test": 22, "scp://host:2200": 2200} {
		s, err := address("ssh", text)
		if err != nil || s.Port != port || s.Host == "" {
			t.Errorf("%q port=%d err=%v", text, s.Port, err)
		}
	}
	for text, want := range map[string]string{
		"ssh ops@sw1": "ssh ops@sw1 22", "ssh -p 2222 ops@sw1": "ssh ops@sw1 2222", "ssh sw1 -l ops -p2222": "ssh ops@sw1 2222", "SSH.exe sw1": "ssh @sw1 22",
		"telnet 10.0.0.1": "telnet @10.0.0.1 23", "telnet 10.0.0.1 2001": "telnet @10.0.0.1 2001", "telnet 10.0.0.1:2001": "telnet @10.0.0.1 2001",
		"putty -telnet sw1 2001": "telnet @sw1 2001", "putty.exe -ssh ops@sw1 -P 2222": "ssh ops@sw1 2222", "sftp -P 2222 ops@host": "sftp ops@host 2222", "ssh ssh://ops@sw1:24": "ssh ops@sw1 24",
	} {
		if s, err := address("ssh", text); err != nil || addressOf(s) != want {
			t.Errorf("%q leads to %q, %v", text, addressOf(s), err)
		}
	}
	for _, text := range []string{"ssh sw1 reload", "ssh -o ProxyJump=a sw1", "ssh -p", "ssh -p x sw1", "ssh -p 70000 sw1", "telnet sw1 2001 7", "ssh -l ops", "putty -pw secret sw1", "", "bad host", "host:0", "host:65536", "user:pwd@host", "ssh://x/path", "local://cmd", "ops%0A@host"} {
		if _, err := address("ssh", text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestNativeWorkspaceRestore(t *testing.T) {
	u := window(t)
	cfg := u.state.Settings
	cfg.RestoreTabs = true
	if err := u.a.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	u.drain()
	u.launch(model.Session{Protocol: "ssh", Name: "test", Host: "offline.test", Port: 22, Notes: "sensitive annotation"}, false)
	u.launch(model.Session{Protocol: "local", Local: model.LocalOptions{Command: "private-command"}}, false)
	u.launch(model.Session{Protocol: "ssh", Host: "private.test"}, true)
	u.save()
	raw, err := u.a.UIState("open")
	if err != nil || !bytes.Contains(raw, []byte("offline.test")) || bytes.Contains(raw, []byte("private")) || bytes.Contains(raw, []byte("sensitive")) {
		t.Fatalf("saved state %s, %v", raw, err)
	}
	for id := range u.tabs {
		u.a.CloseTab(id)
	}
	u.drain()
	u.restore()
	tab := u.current()
	if len(u.tabs) != 1 || tab == nil || tab.info.State != "closed" || tab.info.Session.Host != "offline.test" {
		t.Fatal("expected exactly one offline tab")
	}
	tab.fit(80, 24)
	if tab.started {
		t.Error("automatic connection during restore")
	}
}

func TestNativeSessionDraft(t *testing.T) {
	p := sit(t)
	original := model.Session{Protocol: "ssh", Host: "switch.test", SSH: model.SSHOptions{Jump: []string{"bastion"}}}
	draft := clone(original)
	draft.SSH.Jump[0] = "other"
	if original.SSH.Jump[0] != "bastion" {
		t.Fatal("aliased draft")
	}
	p.session(original)
	p.look()
	p.fill("Port", "99999")
	p.click("Create")
	if p.top() == nil || len(p.a.State().Sessions) != 0 {
		t.Fatal("invalid port accepted")
	}
	p.expect("use a number from 1 to 65535")
	p.fill("Port", "2222")
	p.click("Create")
	p.wait("the session is saved", func() bool { return p.top() == nil && len(p.state.Sessions) == 1 })
	saved := p.state.Sessions[0]
	if saved.Port != 2222 || saved.Host != "switch.test" || len(saved.SSH.Jump) != 1 {
		t.Fatalf("unexpected settings: %+v", saved)
	}
	if len(p.tabs) != 0 {
		t.Fatal("a new session connected by itself")
	}
	// A password that was typed and then thrown away is nowhere.
	p.session(saved)
	p.look()
	p.click("Sign-in")
	p.fill("Password", "discard secret")
	if p.reads("discard secret") {
		t.Fatal("password can be read")
	}
	p.click("Cancel")
	if d := p.top(); d != nil {
		p.click(d.accept)
	}
	p.wait("the editor is closed", func() bool { return p.top() == nil })
	data, _ := json.Marshal(p.a.State())
	if strings.Contains(string(data), "discard secret") {
		t.Fatal("secret escaped the draft")
	}
}

// A private session is not kept anywhere.
func TestPrivateSession(t *testing.T) {
	u := window(t)
	v := u.launch(model.Session{Protocol: "ssh", Host: "secret-place.test"}, true)
	if v == nil || !v.info.Private || !v.info.Temporary {
		t.Fatal("private connection was persisted")
	}
	u.save()
	data, _ := json.Marshal(u.a.State())
	open, _ := u.a.UIState("open")
	look, _ := u.a.UIState("window")
	for _, raw := range [][]byte{data, open, look} {
		if bytes.Contains(raw, []byte("secret-place")) && !bytes.Contains(raw, []byte(`"private":true`)) {
			t.Fatalf("private session was written down: %s", raw)
		}
	}
}

func TestVT(t *testing.T) {
	u := window(t)
	v := &tab{ui: u, cols: 32, rows: 4}
	v.reset(app.TabInfo{Terminal: model.DefaultSettings().Terminal})
	defer v.stop()
	v.output([]byte("router\x1b[31mDOWN\x1b[0m\r\nα中\x1b[?2004h"))
	if !v.bracket || v.cell(6, 0).Style.Fg == nil || !strings.Contains(v.all(), "α中") {
		t.Fatal(v.all())
	}
	v.output([]byte("\x1b[?1049h\x1b[2J\x1b[Hother\x1b[?1049l\x1b[?2004l"))
	if v.bracket || strings.Contains(v.all(), "other") || !strings.Contains(v.all(), "routerDOWN") {
		t.Fatal(v.all())
	}
	v.output([]byte("\x1b]52;c;dW50cnVzdGVk\a"))
	if u.clipWrite != "" {
		t.Fatal("remote clipboard write")
	}
	v.openFind()
	v.find.text = "DOWN"
	v.lookUp()
	if v.selection() != "DOWN" {
		t.Errorf("selected %q", v.selection())
	}
}

func TestHighlightByteOffsets(t *testing.T) {
	for _, pattern := range []string{`(down)`, `(?<= )(down)`} {
		re, err := rx.Compile(pattern, false)
		if err != nil {
			t.Fatal(err)
		}
		r := &rule{Rule: keywords.Rule{Group: 1}, pattern: re}
		line := "中 DOWN down"
		spans := highlight([]*rule{r}, line)
		if len(spans) != 2 || line[spans[0].start:spans[0].end] != "DOWN" || line[spans[1].start:spans[1].end] != "down" {
			t.Fatalf("spans %+v", spans)
		}
	}
}

func TestLayoutPreferences(t *testing.T) {
	u := window(t)
	initial := json.RawMessage(`{"panels":{"layout":"admin","hideServers":true,"bar":false,"closed":{"Rack A":true},"paneWidth":422},"look":{"theme":"graphite"}}`)
	if err := u.a.SetUIState("window", initial); err != nil {
		t.Fatal(err)
	}
	view := New(func() {}, testCache())
	view.Attach(u.a)
	defer view.Stop()
	if view.preset != "admin" || !view.hideBar || view.showTool("servers") || !view.collapsed["Rack A"] || view.look != "graphite" {
		t.Fatal("legacy layout lost")
	}
	p := at(t, view)
	p.setting("Layout and tools")
	p.below("Preset")
	p.click("Network equipment")
	p.click("Done")
	if view.preset != "network" || view.hideBar || view.showTool("automation") || view.showTool("servers") {
		t.Fatalf("network layout did not apply: %s, %s", view.preset, p.all())
	}
	raw, err := u.a.UIState("window")
	var saved struct {
		Panels struct {
			Layout         string
			PaneWidth      int
			HideAutomation bool
		}
	}
	if err != nil || json.Unmarshal(raw, &saved) != nil || saved.Panels.Layout != "network" || saved.Panels.PaneWidth != 422 || !saved.Panels.HideAutomation {
		t.Fatalf("invalid layout %s, %v", raw, err)
	}
}

func TestNativeVaultLock(t *testing.T) {
	p := sit(t)
	u := p.UI
	if err := u.a.VaultProtect("", vault.Protection{Passphrase: "only for this test"}); err != nil {
		t.Fatal(err)
	}
	p.look()
	p.session(model.Session{Protocol: "ssh", Host: "switch.test"})
	p.look()
	p.click("Sign-in")
	p.fill("Password", "test secret")
	k := u.top().k
	held := func() bool {
		for _, b := range k.eds {
			if b.ed.Text() == "test secret" {
				return true
			}
		}
		return false
	}
	if !held() {
		t.Fatal("nothing was typed")
	}
	u.cast = map[string]int{"test": 1}
	u.runs = []*app.Run{{ID: "run"}}
	u.prints = []string{"a private result"}
	u.answers = map[string]app.Answered{"request": {}}
	if err := u.a.VaultLock(); err != nil {
		t.Fatal(err)
	}
	p.look()
	if !u.state.Vault.Locked || held() || len(u.cast)+len(u.modal)+len(u.runs)+len(u.prints)+len(u.answers) != 0 {
		t.Fatalf("vault lock left something: typed %v, dialogs %d, runs %d, prints %d, answers %d, broadcast %d", held(), len(u.modal), len(u.runs), len(u.prints), len(u.answers), len(u.cast))
	}
}

func TestCaptionFollowsWindowTheme(t *testing.T) {
	u := window(t)
	for _, name := range []string{"faceplate", "blueprint", "contrast"} {
		for _, mode := range []string{"light", "dark"} {
			u.look = name
			u.state.Settings.Appearance = mode
			u.terminalMode = firstIf(mode == "light", "dark", "light")
			u.applyLook()
			got := u.Caption()
			if got.Dark != (mode == "dark") || got.Text != u.fg || got.Background != u.bar.top || got.Border != u.edge {
				t.Errorf("%s %s: wrong caption %+v", name, mode, got)
			}
		}
	}
}

func TestExistingCustomTheme(t *testing.T) {
	u := window(t)
	raw := json.RawMessage(`{"look":{"theme":"lab","term":"light","custom":[{"id":"lab","from":"graphite","colors":{"ink":["#3399cc","#222222"],"bar":["#173049","#deeada"],"term":["#123456","#abcdee"],"a0":["#ff1100","#335522"]},"shape":{"r":4},"backdrop":"grid"}]}}`)
	if err := u.a.SetUIState("window", raw); err != nil {
		t.Fatal(err)
	}
	view := New(func() {}, testCache())
	view.Attach(u.a)
	defer view.Stop()
	if got := view.Caption(); got.Text != rgb(0x3399cc) || got.Background != rgb(0x173049) || !got.Dark {
		t.Fatalf("custom caption did not follow the window: %+v", got)
	}
	v := tab{ui: view}
	bg, _, i := v.colors()
	if view.fg != rgb(0x3399cc) || view.radius != 4 || view.texture != "grid" || i != 1 || bg != rgb(0xabcdee) || view.ansi[i][0] != rgb(0x335522) {
		t.Fatalf("lost custom theme or terminal appearance: %v %v", view.fg, bg)
	}
	v.info.Session.Terminal.Theme = "giga-dark"
	v.info.Terminal.Theme = "giga-dark"
	if bg, _, i := v.colors(); i != 0 || bg != rgb(0x123456) {
		t.Fatal("session theme override lost")
	}
	view.toggleSide()
	raw, err := u.a.UIState("window")
	if err != nil || !bytes.Contains(raw, []byte("#abcdee")) {
		t.Fatal("custom theme lost on save")
	}
}

func TestNativeLayouts(t *testing.T) {
	u := window(t)
	var router input.Router
	var ops op.Ops
	frame := func(size image.Point, scale float32) {
		ops.Reset()
		u.Layout(layout.Context{Ops: &ops, Now: time.Now(), Constraints: layout.Exact(size), Source: router.Source(), Metric: unit.Metric{PxPerDp: scale, PxPerSp: scale}})
		router.Frame(&ops)
	}
	for _, look := range []string{"faceplate", "classic", "contrast", "glass", "graphite", "phosphor", "copper", "blueprint"} {
		u.look = look
		u.applyLook()
		if u.accent.A == 0 || u.fg.A == 0 {
			t.Fatal(look)
		}
		frame(image.Pt(1360, 860), 1)
	}
	u.command("palette")
	frame(image.Pt(1000, 630), 1.25)
	u.dismiss(u.top())
	u.session(model.Session{Protocol: "ssh"})
	for i := range u.top().pages {
		u.top().page = i
		frame(image.Pt(720, 460), 1)
	}
	u.cancel()
	u.settings("Terminal")
	for i := range u.top().pages {
		u.top().page = i
		frame(image.Pt(720, 460), 1)
	}
	u.cancel()
}

func TestNativeShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture")
	}
	u := window(t)
	u.launch(model.Session{Name: "Shell", Protocol: "local", Local: model.LocalOptions{Command: "/bin/sh"}}, false)
	v := u.current()
	v.fit(100, 30)
	waitFor(t, u, func() bool { return v.online() })
	ids := destinations([]*tab{v})
	u.press(model.Button{Label: "Test", Action: "insert", Value: "printf 'native-%s\\n' success"})
	waitFor(t, u, func() bool { return strings.Contains(v.all(), "printf") })
	if strings.Contains(v.all(), "native-success") {
		t.Fatal("insert ran without Enter")
	}
	v.special(key.Event{Name: key.NameReturn, State: key.Press})
	waitFor(t, u, func() bool { return strings.Contains(v.all(), "native-success") })
	v.vt.SendText("printf 'line%200000s\\n' end; echo high-volume-ok\r")
	waitFor(t, u, func() bool { return strings.Count(v.all(), "high-volume-ok") >= 2 })
	u.a.Disconnect(v.info.ID)
	waitFor(t, u, func() bool { return !v.online() })
	if u.unchanged(ids) {
		t.Fatal("stale target")
	}
}

func TestHarnessControls(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix shell fixture")
	}
	u := window(t)
	start := func() *tab {
		u.launch(model.Session{Name: "Test console", Protocol: "local", Local: model.LocalOptions{Command: "/bin/sh", Args: []string{"-c", `printf 'ready\n'; while IFS= read -r line; do printf 'received <%s>\n' "$line"; done`}}}, false)
		v := u.current()
		v.fit(100, 24)
		waitFor(t, u, func() bool { return v.online() && strings.Contains(v.all(), "ready") })
		return v
	}
	first := start()
	check := func(bar, button, argument, expect string) {
		t.Helper()
		first.bar = bar
		b := u.barFor(first)
		if b == nil || b.ID != bar {
			t.Fatal(bar)
		}
		for _, item := range b.Buttons {
			if item.Label == button {
				u.selectTab(first)
				u.press(item)
				if argument != "" {
					first.vt.SendText(argument + "\r")
				}
				waitFor(t, u, func() bool { return strings.Contains(first.all(), "received <"+expect+">") })
				return
			}
		}
		t.Fatal(button)
	}
	check("hermes-agent", "Status", "", "/status")
	check("llama-cli", "Regenerate", "", "/regen")
	check("llama-cli", "Read file", "fixture.txt", "/read fixture.txt")
	check("ai-shell", "llama-cli", "local.gguf", "llama-cli -m local.gguf")
	second := start()
	second.info.Session.Production = true
	p := at(t, u)
	u.broadcast()
	p.look()
	if d := u.top(); d == nil || d.ready() == "" {
		t.Fatal("production must be opt-in")
	}
	p.click(u.top().accept)
	p.expect("Choose two or more")
	if len(u.cast) != 0 {
		t.Fatal("broadcast without a choice")
	}
	x, y := p.place("PRODUCTION")
	p.press(x-60, y, pointer.ButtonPrimary, 0)
	p.click(u.top().accept)
	if len(u.cast) != 2 {
		t.Fatalf("both should get the keys: %s", p.all())
	}
	u.selectTab(first)
	p.look()
	p.write("both of them")
	p.key(key.NameReturn, 0)
	for _, v := range []*tab{first, second} {
		p.wait("the line arrives", func() bool { return strings.Contains(v.all(), "received <both of them>") })
	}
	first.bar = "hermes-agent"
	u.press(u.barFor(first).Buttons[0])
	p.expect("Stop typing into several sessions")
}

func TestLlamaOffline(t *testing.T) {
	cli, modelFile := os.Getenv("GP_LLAMA_CLI"), os.Getenv("GP_LLAMA_GGUF")
	if cli == "" || modelFile == "" {
		t.Skip("set GP_LLAMA_CLI and GP_LLAMA_GGUF to exercise a local llama.cpp CLI")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte("Test attachment"), 0600); err != nil {
		t.Fatal(err)
	}
	u := window(t)
	u.launch(model.Session{Name: "llama-cli", Protocol: "local", Local: model.LocalOptions{Command: cli, Args: []string{"--offline", "-m", modelFile, "-t", "1", "-ngl", "0", "--no-warmup", "-n", "1"}, Dir: dir}}, false)
	v := u.current()
	v.fit(120, 42)
	expect := func(want string) { t.Helper(); waitFor(t, u, func() bool { return strings.Contains(v.all(), want) }) }
	expect("available commands")
	v.bar = "llama-cli"
	b := u.barFor(v)
	u.press(b.Buttons[0])
	expect("No message to regenerate")
	u.press(b.Buttons[2])
	v.vt.SendText("fixture.txt\r")
	expect("Loaded text from")
	v.vt.SendText("Hello\r")
	expect("Generation:")
}

// A tooltip does not repeat what can be read below it.
func TestTooltipsAddSomething(t *testing.T) {
	p := sit(t)
	for name, w := range map[string]int{"Activity": 200, "A name that is far too long for its place": 60} {
		p.show("Tips").body = func(f *form) {
			y := f.next(30)
			f.hit("tip", f.x, y, w, 30, name, func() {})
			f.canvas.text(f.x, y, w, 30, f.fg, name)
		}
		p.look()
		at := p.find(name).at
		p.point(pointer.Move, 0, at.Min.X+8, at.Min.Y+8, 0)
		p.look()
		if shown := p.tipText != ""; shown != (w == 60) {
			t.Errorf("%q: tooltip %q", name, p.tipText)
		}
		p.key(key.NameEscape, 0)
	}
}
