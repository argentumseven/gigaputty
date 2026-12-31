package desktop

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/app"
)

func compareHost(t *testing.T, p *person, name, body string, commands chan string) *tab {
	t.Helper()
	prompt := "demo@" + name + ":~$ "
	s, _ := simulatedSwitch(t, switchConfig{commands: commands, prompts: true, prompt: prompt, reply: body})
	s.Name = name
	v := p.launch(s, false)
	p.signIn(v)
	p.wait(name, func() bool { return strings.Contains(v.all(), strings.TrimSpace(prompt)) })
	return v
}

func TestCompareCommandPicker(t *testing.T) {
	p := sit(t)
	aCommands, bCommands, other := make(chan string, 16), make(chan string, 16), make(chan string, 16)
	a := compareHost(t, p, "alpha", "alpha-answer\r\n", aCommands)
	p.addSpace()
	b := compareHost(t, p, "beta", "beta-answer\r\n", bCommands)
	v := compareHost(t, p, "other", "other-answer\r\n", other)
	p.selectTab(b)
	p.look()
	p.click("Compare")
	p.below("Right session")
	for _, w := range p.words {
		if strings.HasPrefix(w.s, "other ·") {
			p.click(w.s)
			break
		}
	}
	p.below("Right workspace")
	p.click("Workspace 1")
	if p.comparison.plan.targets[1].Tab != "" || p.comparison.plan.targets[0].Tab != b.info.ID || p.current() != b {
		t.Fatal("workspace selection silently retargeted a session")
	}
	p.below("Right workspace")
	p.click("Workspace 2")
	p.click("Choose commands…")
	if p.current() != b || !p.comparing() {
		t.Fatal("lost focus")
	}
	p.below("Right session")
	if p.reads("alpha ·") || !p.reads("other ·") {
		t.Fatal("session list crossed workspaces", p.all())
	}
	p.key(key.NameEscape, 0)
	p.below("Right workspace")
	p.click("Workspace 1")
	p.below("Right session")
	if p.reads("other ·") {
		t.Fatal("session list did not switch")
	}
	for _, w := range p.words {
		if strings.HasPrefix(w.s, "alpha ·") {
			p.click(w.s)
			break
		}
	}
	p.wait("both shells identified", func() bool { return a.info.Detected == "linux-admin" && b.info.Detected == "linux-admin" })
	p.click("Add preset")
	p.expect("Auto · " + presetLinux)
	p.below("Platform")
	p.click("All platforms")
	p.click("Running configuration")
	p.click("Add preset")
	p.expect("All platforms")
	p.click("Configuration as set commands")
	if len(other)+len(aCommands)+len(bCommands) > 0 {
		t.Fatal("sent on selection")
	}
	p.click("Run and compare")
	p.wait("completed pair", func() bool { return p.top() == nil && p.comparison.ready() })
	x := p.comparison
	if !strings.Contains(x.report(), "alpha-answer") || !strings.Contains(x.report(), "beta-answer") || !strings.Contains(x.sourceText(0), "Command 2") || len(other) != 0 || p.current() != b || p.space != 1 {
		t.Fatal(x.report())
	}
	for _, tab := range []*tab{a, b} {
		spans := tab.outputSpans()
		if len(spans) != 2 || strings.Count(tab.rowsText(spans[0].from, spans[0].end), "-answer") != 1 {
			t.Fatal("session comparison did not separate the last output", spans, tab.all())
		}
	}
	for _, ch := range []chan string{aCommands, bCommands} {
		if len(ch) != 2 || <-ch != "show running-config" || <-ch != "show configuration | display set | no-more" {
			t.Fatal("wrong commands")
		}
	}
	p.compareClick("expand")
	// Opening the menu leaves both snapshots intact until a side is chosen.
	left, right := x.sides[0].document, x.sides[1].document
	p.compareClick("current")
	if x.sides[0].document != left || x.sides[1].document != right {
		t.Fatal("capture replaced a side before choosing a destination")
	}
	p.click("Replace right")
	if x.sides[0].document != left || x.sides[1].document == right || strings.TrimSpace(x.sourceText(1)) != "beta-answer" || len(aCommands)+len(bCommands)+len(other) != 0 {
		t.Fatal("unexpected update from the active terminal", x.report())
	}
	p.compareClick("undo")
	if x.sides[0].document != left || x.sides[1].document != right {
		t.Fatal("undo did not restore the multi-command comparison")
	}
	p.compareClick("sessions")
	if p.pop == nil || p.sees("alpha") || !p.sees("other") {
		t.Fatal("dock did not filter its sessions")
	}
	p.key(key.NameEscape, 0)
	p.compareClick("workspace")
	p.click("Workspace 1")
	if p.current() != a || !x.docked || !x.ready() {
		t.Fatal("dock failed to switch workspaces")
	}
	p.compareClick("workspace")
	p.click("Workspace 2")
	if p.current() != b || !x.docked || !x.ready() {
		t.Fatal("dock lost active terminal")
	}
	p.compareClick("expand")
	p.compareClick("run")
	p.click("Different on each side")
	p.fill("Left commands", "cat /etc/hosts")
	p.fill("Right commands", "cat /tmp/hosts")
	p.click("Run and compare")
	p.wait("custom outputs", func() bool { return p.top() == nil })
	if len(aCommands) != 1 || len(bCommands) != 1 || <-aCommands != "cat /tmp/hosts" || <-bCommands != "cat /etc/hosts" || len(other) > 0 {
		t.Fatal("custom commands reached wrong session")
	}
	if strings.Contains(string(p.memory()), "/tmp/hosts") || strings.Contains(string(p.memory()), "alpha-answer") {
		t.Fatal("saved temporary content")
	}
	before := x.sides[0].document
	p.compareClick("run")
	p.click("Cancel")
	if x.sides[0].document != before || x.docked {
		t.Fatal("cancel replaced diff")
	}
	p.click("Workspace 1")
	if p.comparing() || p.current() != a {
		t.Fatal("workspace tab did not restore terminal")
	}
	p.key(key.NameF8, key.ModCtrl)
	p.key("2", key.ModAlt)
	if p.comparing() || p.space != 1 || p.current() != b || v == nil {
		t.Fatal("workspace shortcut")
	}
}

func TestCompareWorkspaceControls(t *testing.T) {
	p := sit(t)
	a := compareHost(t, p, "alpha", "one\r\n", nil)
	compareHost(t, p, "beta", "two\r\n", nil)
	p.arrange("cols")
	p.selectTab(a)
	p.look()
	w := p.ws()
	before := w.drawn()
	p.key(key.NameF8, key.ModCtrl)
	x := p.comparison
	if !x.expanded || x.docked {
		t.Fatal("two sessions should start in full comparison")
	}
	p.compareClick("expand")
	if !x.docked {
		t.Fatal("cannot split")
	}
	p.size = image.Pt(692, 500)
	p.look()
	if x.docked {
		t.Fatal("docked in narrow window")
	}
	p.size = image.Pt(1350, 810)
	p.look()
	if !x.docked {
		t.Fatal("resize lost preferred split")
	}
	p.compareClick("terminal-full")
	if p.comparing() || w.drawn() != before || w.full || p.current() != a {
		t.Fatal("terminal maximize changed layout", before, w.drawn())
	}
	p.key(key.NameF8, key.ModCtrl)
	p.compareClick("expand")
	p.click("Back to workspace")
	p.key(key.NameF8, key.ModCtrl)
	if !x.expanded || x.docked || w.drawn() != before {
		t.Fatal("maximize not retained")
	}
	p.key(key.NameEscape, 0)
	if p.comparing() || w.drawn() != before {
		t.Fatal("escape")
	}
}

func TestCompareQuickOutputAndSave(t *testing.T) {
	p := sit(t)
	p.lastDir = t.TempDir()
	dir := p.lastDir
	commands := make(chan string, 16)
	v := compareHost(t, p, "alpha", "first line\r\nsecond line\r\n", commands)
	p.write("cat hosts")
	p.key(key.NameReturn, 0)
	p.wait("output", func() bool { return strings.Contains(v.all(), "second line") })
	selectLine := func(i int) {
		v.from, v.to, v.selected = image.Pt(0, i), image.Pt(10, i), true
		p.press(p.stage.Min.X+100, p.stage.Min.Y+90, pointer.ButtonSecondary, 0)
	}
	selectLine(1)
	p.click("Save selection as…")
	p.expect("unencrypted text")
	dst := filepath.Join(dir, "selection.txt")
	p.fill("File name", dst)
	p.click("Save")
	p.wait("selection saved", func() bool { s, err := os.ReadFile(dst); return err == nil && string(s) == "first line" })
	selectLine(2)
	p.click("Save selection as…")
	p.fill("File name", dst)
	p.click("Save")
	p.expect("Existing files are never replaced")
	p.click("Cancel")
	selectLine(1)
	p.click("Compare selection on right")
	if p.comparing() || p.comparison.sides[1].document == nil {
		t.Fatal("first pick stole terminal")
	}
	selectLine(2)
	p.click("Compare selection on left")
	x := p.comparison
	if !p.comparing() || !x.ready() || x.sourceText(0) != "second line" || x.sourceText(1) != "first line" || len(commands) != 1 {
		t.Fatal("wrong selection", x.report())
	}
	p.compareClick("save")
	p.click("Save differences as…")
	p.fill("File name", filepath.Join(dir, "diff.txt"))
	p.click("Save")
	p.wait("saved report", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, "diff.txt"))
		return strings.Contains(string(b), "first line") && strings.Contains(string(b), "second line")
	})
	data, _ := os.ReadFile(dst)
	if string(data) != "first line" {
		t.Fatal("overwrote selection")
	}
	p.security = app.Security{Mode: app.StrictSecurity}
	p.look()
	p.compareClick("text-0-1", pointer.ButtonSecondary)
	if p.reads("Save this source") || p.reads("Save selected lines") {
		t.Fatal("plaintext export in strict mode")
	}
}

func TestCompareReviewProductionAndStop(t *testing.T) {
	p := sit(t)
	commands := make(chan string, 40)
	a := compareHost(t, p, "lab", "hello\r\n", commands)
	s, _ := simulatedSwitch(t, switchConfig{prompt: "router#", commands: commands, prompts: true, reply: "hello\r\n"})
	s.Name, s.Production = "core", true
	b := p.launch(s, false)
	p.signIn(b)
	p.wait("production terminal", func() bool { return strings.Contains(b.all(), "router#") })
	p.selectTab(a)
	p.look()
	p.click("Compare")
	plan := p.comparison.plan
	if plan.targets[1].Tab != "" {
		t.Fatal("auto-selected production")
	}
	p.below("Right session")
	for _, w := range p.words {
		if strings.HasPrefix(w.s, "Production · core") {
			p.click(w.s)
			break
		}
	}
	if plan.tab(p.UI, 1) != b {
		t.Fatal("production session not selected")
	}
	p.click("Choose commands…")
	p.fill("Both sessions", "show version")
	p.click("Run and compare")
	p.expect("Run commands on production?")
	p.click("Cancel")
	if len(commands) != 0 {
		t.Fatal("commands sent without approval")
	}
	p.click("Run and compare")
	p.click("Run on production")
	p.wait("approved", func() bool { return p.top() == nil && p.comparison.ready() })
	if len(commands) != 2 {
		t.Fatal("wrong number of sends")
	}
	before := p.comparison.sides[0].document
	p.compareClick("refresh")
	p.click("Right only")
	p.click("Refresh right")
	p.expect("Run commands on production?")
	p.click("Cancel")
	p.click("Cancel")
	if len(commands) != 2 || p.comparison.sides[0].document != before {
		t.Fatal("cancelled refresh sent input or replaced a snapshot")
	}
	p.compareClick("run")
	p.fill("Both sessions", strings.Repeat("show version\n", 16))
	p.click("Run and compare")
	p.click("Run on production")
	p.expect("Stop")
	p.click("Stop")
	p.wait("stopped", func() bool { return p.top() != nil && !p.top().busy && p.top().problem != "" })
	if p.comparison.sides[0].document != before || len(commands) >= 32 {
		t.Fatal("stop replaced the previous diff or sent everything")
	}
	p.click("Cancel")
}
