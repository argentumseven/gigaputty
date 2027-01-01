package desktop

import (
	"io"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/transfer"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestPasteReviewPolicy(t *testing.T) {
	u := &UI{}
	u.state.Settings = model.DefaultSettings()
	one := []*tab{{}}
	if u.needsLook("show version", one) || u.state.Settings.RightClick != "menu" || u.state.Settings.MiddleClick != "paste" || u.pasteEnter() {
		t.Fatal("unexpected terminal defaults")
	}
	for _, text := range []string{"\n", "\r", "\r\n", "show version\r\n", "a\rb", "\nb", "a\n\n", "a\u2028b", "a\u2029b", "a\u0085b"} {
		if !u.needsLook(text, one) {
			t.Errorf("no preview for %q", text)
		}
	}
	u.state.Settings.PasteGuard = "always"
	if !u.needsLook("show version", one) {
		t.Fatal("every paste overlooked a single line")
	}
	u.state.Settings.PasteGuard = "production"
	if u.needsLook("a\nb\n", one) {
		t.Fatal("preview remained on for an ordinary paste")
	}
	for _, text := range []string{"hi\u200b", "hi\x1b[201~", "hi\x03"} {
		if !u.needsLook(text, one) {
			t.Errorf("unsafe input %q skipped review", text)
		}
	}
	if !u.needsLook("one", []*tab{{}, {}}) {
		t.Fatal("broadcast skipped review")
	}
	one[0].info.ProductionCheck = "matched"
	if !u.needsLook("a\r", one) {
		t.Fatal("production check skipped review")
	}
	u.security.Mode = app.StrictSecurity
	u.state.Settings.PasteEnter = true
	if !u.needsLook("a", one) || u.pasteEnter() {
		t.Fatal("STIG must require review and prevent automatic Enter")
	}
}

func TestPasteEnding(t *testing.T) {
	for _, example := range []struct {
		input, body string
		submit      bool
	}{
		{"show version", "show version", true},
		{"show clock\r\n\r\n", "show clock", true},
		{"a\rb\n\nc \r", "a\nb\n\nc ", true},
		{"a\u200b\x1b[201~\n", "a", true},
		{"\r\n\n", "", false},
		{"\x03\u200b", "", false},
		{"  ", "  ", false},
		{"", "", false},
	} {
		for _, enabled := range []bool{false, true} {
			if body, submit := pastePayload(example.input, enabled); body != example.body || submit != (enabled && example.submit) {
				t.Errorf("input %q with Enter %t gave %q, %t", example.input, enabled, body, submit)
			}
		}
	}
}

// Deliver a reply to an actual clipboard request from the Gio event router.
func (p *person) clipboardReply(text string) {
	p.t.Helper()
	if !p.router.ClipboardRequested() {
		p.t.Fatalf("no clipboard request in %s", p.all())
	}
	p.router.Queue(transfer.DataEvent{Type: "application/text", Open: func() io.ReadCloser {
		return io.NopCloser(strings.NewReader(text))
	}})
	p.look()
}

func TestPasteOnlyAndEditablePreview(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{prompts: true})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("prompt", func() bool { return strings.Contains(v.all(), "lab-switch#") })
	right := func(mod key.Modifiers) {
		p.press(p.stage.Min.X+100, p.stage.Min.Y+90, pointer.ButtonSecondary, mod)
	}
	right(0)
	p.click("More")
	p.click("Paste on right-click")
	if p.state.Settings.RightClick != "paste-only" {
		t.Fatal("menu toggle did not enable paste-only")
	}
	right(key.ModCtrl)
	p.click("More")
	p.click("Paste on right-click")
	if p.state.Settings.RightClick != "menu" {
		t.Fatal("menu toggle did not restore the context menu")
	}
	right(0)
	p.click("More")
	p.click("Mouse and paste settings…")
	p.click("Context menu")
	p.click("Paste only")
	p.click("Done")
	if p.a.State().Settings.RightClick != "paste-only" {
		t.Fatal("paste-only choice was not saved")
	}
	v.selectAll()
	right(0)
	if _, _, copied := p.router.WriteClipboard(); copied || p.pop != nil {
		t.Fatal("right-click copied selected text or opened a menu in paste-only mode")
	}
	p.clipboardReply("show version\r\n")
	p.expect("Trailing line breaks will be removed")
	p.click("Cancel")
	if p.top() != nil || !v.selected {
		t.Fatal("cancelling should leave the terminal selection intact")
	}
	right(0)
	p.clipboardReply("show users\r\nshow ip route\r\n")
	p.expect("Line breaks can run commands")
	p.click("show users\nshow ip route")
	p.key("A", key.ModShortcut)
	p.write("show clock\nshow interfaces")
	if p.reads("Press Enter at the end") || p.reads("Future paste previews") {
		t.Fatal("per-profile settings should not be in the paste window")
	}
	p.click("Paste 2 lines")
	p.wait("edited paste", func() bool { return strings.Contains(v.all(), "show interfaces") })
	got := strings.TrimSpace(v.all())
	if !strings.HasSuffix(got, "show interfaces") || !strings.Contains(got, "show clock") ||
		strings.Contains(got, "show users") || strings.Contains(got, "show ip route") || strings.Contains(got, "show version") {
		t.Fatalf("unexpected text or final Enter at the switch: %q", got)
	}
	right(key.ModCtrl)
	p.click("More")
	p.click("Paste with preview…")
	p.clipboardReply("show arp")
	p.expect("Text to paste (editable)")
	p.click("show arp")
	p.key("A", key.ModShortcut)
	p.write("show \u200barp")
	p.expect("invisible character")
	p.click("Cancel")
	p.setting("Mouse and paste")
	p.click("Any line break (default)")
	p.click("Off except in production")
	p.click("Done")
	if p.a.State().Settings.PasteGuard != "production" {
		t.Fatal("preview preference was not saved")
	}
	p.key("V", key.ModCtrl|key.ModShift)
	p.clipboardReply("\r\nshow vlan\r\n")
	p.wait("ordinary paste without preview", func() bool { return strings.Contains(v.all(), "show vlan") })
	if p.top() != nil || strings.Contains(v.all(), "show arp") || !strings.HasSuffix(strings.TrimSpace(v.all()), "show vlan") {
		t.Fatal("unexpected preview, cancelled input or extra Enter")
	}
	v.info.Session.Production = true
	right(0)
	p.clipboardReply("show processes\n")
	p.expect("Trailing line breaks will be removed")
	p.click("Cancel")
}

func TestRightClickSelectionAndPasteShortcuts(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("prompt", func() bool { return strings.Contains(v.all(), "lab-switch#") })
	p.setting("Mouse and paste")
	p.click("Context menu")
	p.click("Copy selection or paste")
	p.click("Done")
	v.selectAll()
	x, y := p.stage.Min.X+100, p.stage.Min.Y+90
	p.press(x, y, pointer.ButtonSecondary, 0)
	if _, data, ok := p.router.WriteClipboard(); !ok || !strings.Contains(string(data), "lab-switch#") || p.router.ClipboardRequested() {
		t.Fatal("existing copy-or-paste mode should copy the selection first")
	}
	shortcut, _ := parseChord(p.keysFor("paste"))
	for _, request := range []func(){
		func() { p.press(x, y, pointer.ButtonSecondary, 0) },
		func() { p.press(x, y, pointer.ButtonTertiary, 0) },
		func() { p.key(shortcut.name, shortcut.mods) },
		func() { p.key("Insert", key.ModShift) },
	} {
		request()
		p.clipboardReply("\r\n")
		p.expect("No text to paste")
		if p.top().ready() == "" {
			t.Fatal("bare Enter would submit the existing prompt")
		}
		p.click("Cancel")
	}
	p.key("V", key.ModCtrl|key.ModShift)
	v.info.Generation++
	p.clipboardReply("show users")
	p.expect(changedSince)
}

func TestMiddleClickMenuAndPasteEnter(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{prompts: true})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.wait("prompt", func() bool { return strings.Contains(v.all(), "lab-switch#") })
	mouse := func(button pointer.Buttons) {
		p.press(p.stage.Min.X+100, p.stage.Min.Y+90, button, 0)
	}
	p.setting("Mouse and paste")
	p.click("Context menu")
	p.click("Paste only")
	p.click("Paste")
	p.click("Context menu")
	p.click("Press Enter at the end of every paste")
	p.click("Done")
	if s := p.a.State().Settings; s.MiddleClick != "menu" || s.RightClick != "paste-only" || !s.PasteEnter {
		t.Fatalf("mouse and paste settings not saved: %s, %s, %t", s.MiddleClick, s.RightClick, s.PasteEnter)
	}
	v.selectAll()
	mouse(pointer.ButtonTertiary)
	p.click("More")
	p.expect("Mouse and paste settings…")
	p.expect("Paste with preview…")
	if p.router.ClipboardRequested() || !v.selected {
		t.Fatal("middle-click menu requested a paste or cleared the selection")
	}
	p.key(key.NameEscape, 0)
	mouse(pointer.ButtonSecondary)
	p.clipboardReply("show clock")
	p.wait("single command submitted", func() bool { return strings.Count(v.all(), "lab-switch#") == 2 })
	if !strings.Contains(v.all(), "show clock") {
		t.Fatal(v.all())
	}
	p.key("V", key.ModCtrl|key.ModShift)
	p.clipboardReply("show arp\r\nshow version\r\n\r\n")
	p.expect("This profile sends Enter")
	p.click("show arp\nshow version")
	p.key("A", key.ModShortcut)
	p.write("show vlan\nshow ip route\n\n")
	p.click("Paste 2 lines")
	p.wait("edited commands submitted", func() bool { return strings.Count(v.all(), "lab-switch#") >= 4 })
	if strings.Count(v.all(), "lab-switch#") != 4 || !strings.Contains(v.all(), "show ip route") || strings.Contains(v.all(), "show version") {
		t.Fatal(v.all())
	}
	mouse(pointer.ButtonTertiary)
	p.click("More")
	p.click("Mouse and paste settings…")
	p.click("Context menu")
	p.click("Do nothing")
	p.click("Any line break (default)")
	p.click("Off except in production")
	p.click("Done")
	mouse(pointer.ButtonTertiary)
	if p.pop != nil || p.router.ClipboardRequested() || p.a.State().Settings.MiddleClick != "none" {
		t.Fatal("disabled middle-click opened a menu or requested a paste")
	}
	mouse(pointer.ButtonSecondary)
	p.clipboardReply("show users\nshow interfaces\n\n")
	p.wait("unreviewed commands submitted", func() bool { return strings.Count(v.all(), "lab-switch#") >= 6 })
	p.typeInto(v, "show history")
	p.wait("history inserted", func() bool { return strings.Contains(v.all(), "show history") })
	if strings.Count(v.all(), "lab-switch#") != 6 || !strings.HasSuffix(strings.TrimSpace(v.all()), "show history") {
		t.Fatalf("auto-Enter changed history insertion or submitted extra lines: %q", v.all())
	}
	v.info.Session.Production = true
	mouse(pointer.ButtonSecondary)
	p.clipboardReply("show processes")
	p.expect("This profile sends Enter")
	p.click("Cancel")
}
