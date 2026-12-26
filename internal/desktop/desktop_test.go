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
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func window(t testing.TB) *UI {
	t.Helper()
	u := New(func() {})
	a, err := app.New(u, app.Options{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	u.Attach(a)
	t.Cleanup(func() { u.Stop(); a.Shutdown() })
	return u
}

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
	for text, port := range map[string]int{"ops@host": 22, "telnet://r:222": 222, "ops@[::1]:24": 24, "2001:db8::1": 22, "sftp://example.test": 22} {
		s, err := address("ssh", text)
		if err != nil || s.Port != port || s.Host == "" {
			t.Errorf("%q port=%d err=%v", text, s.Port, err)
		}
	}
	for _, text := range []string{"", "bad host", "host:0", "host:65536", "user:pwd@host", "ssh://x/path", "local://cmd", "ops%0A@host"} {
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
	u := window(t)
	original := model.Session{Protocol: "ssh", Host: "switch.test", SSH: model.SSHOptions{Jump: []string{"bastion"}}}
	draft := clone(original)
	draft.SSH.Jump[0] = "other"
	if original.SSH.Jump[0] != "bastion" {
		t.Fatal("aliased draft")
	}
	u.session(original)
	d := u.top()
	d.pages[0].body.fields[2].set("99999")
	u.submit(d)
	if d.problem == "" || d.busy {
		t.Fatal("invalid port accepted")
	}
	d.pages[0].body.fields[2].set("2222")
	u.submit(d)
	waitFor(t, u, func() bool { return u.top() == nil && len(u.state.Sessions) == 1 })
	saved := u.state.Sessions[0]
	if saved.Port != 2222 || saved.Host != "switch.test" || len(saved.SSH.Jump) != 1 {
		t.Fatalf("unexpected settings: %+v", saved)
	}
	u.session(saved)
	d = u.top()
	d.pages[1].body.fields[3].set("discard secret")
	d.connect(true)
	if tab := u.current(); tab == nil || !tab.info.Private || !tab.info.Temporary {
		t.Fatal("private connection was persisted")
	}
	if d.pages[1].body.fields[3].value() != "" {
		t.Fatal("password not cleared")
	}
	data, _ := json.Marshal(u.a.State().Sessions)
	if strings.Contains(string(data), "discard secret") {
		t.Fatal("secret escaped the draft")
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
	v.find("DOWN")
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
	view := New(func() {})
	view.Attach(u.a)
	defer view.Stop()
	if view.preset != "admin" || !view.hideBar || view.showTool("servers") || !view.collapsed["Rack A"] || view.look != "graphite" {
		t.Fatal("legacy layout lost")
	}
	view.settings()
	d := view.top()
	for _, page := range d.pages {
		if page.name == "Layout and tools" {
			f := page.body.fields[0]
			f.set("Network equipment")
			f.change()
		}
	}
	view.submit(d)
	if view.preset != "network" || view.hideBar || view.showTool("automation") || view.showTool("servers") {
		t.Fatalf("network layout did not apply: %s", d.problem)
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
	u := window(t)
	if err := u.a.VaultProtect("", vault.Protection{Passphrase: "only for this test"}); err != nil {
		t.Fatal(err)
	}
	u.drain()
	d := u.show("Sensitive input")
	secret := d.password("Password")
	secret.set("test secret")
	u.cast = map[string]int{"test": 1}
	u.runs["script"] = "a private result"
	if err := u.a.VaultLock(); err != nil {
		t.Fatal(err)
	}
	u.drain()
	if !u.state.Vault.Locked || secret.value() != "" || len(u.cast)+len(u.modal)+len(u.runs) != 0 {
		t.Fatal("vault lock left a prompt, script result or broadcast active")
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
	view := New(func() {})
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
	u.commands()
	frame(image.Pt(1000, 630), 1.25)
	u.cancel()
	u.session(model.Session{Protocol: "ssh"})
	for i := range u.top().pages {
		u.top().page = i
		frame(image.Pt(720, 460), 1)
	}
	u.cancel()
	u.settings()
	for i := range u.top().pages {
		u.top().page = i
		frame(image.Pt(720, 460), 1)
	}
	u.cancel()
	for _, dir := range []string{"row", "col", "grid", "main", "left"} {
		for i := range 4 {
			b := tileBox(900, 700, i, 4, dir)
			if b.x < 0 || b.y < 0 || b.x+b.w > 900 || b.y+b.h > 700 || b.h <= 0 || b.w <= 0 {
				t.Fatalf("%s: %+v", dir, b)
			}
		}
	}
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
	ids, _, _ := targets([]*tab{v})
	u.press(v, model.Button{Label: "Test", Action: "insert", Value: "printf 'native-%s\\n' success"})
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
				u.press(first, item)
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
	u.broadcast(second)
	d := u.top()
	if d == nil || len(d.fields) != 3 || d.fields[2].check {
		t.Fatal("production must be opt-in")
	}
	d.fields[2].check = true
	u.submit(d)
	first.bar = "hermes-agent"
	u.press(first, u.barFor(first).Buttons[0])
	if !strings.Contains(u.message, "broadcasting") {
		t.Fatal("single-target control ignored broadcast guard")
	}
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
	u.press(v, b.Buttons[0])
	expect("No message to regenerate")
	u.press(v, b.Buttons[2])
	v.vt.SendText("fixture.txt\r")
	expect("Loaded text from")
	v.vt.SendText("Hello\r")
	expect("Generation:")
}
