package desktop

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"testing"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/app"
)

func TestCompareCommandBlocks(t *testing.T) {
	cmds := []string{"show version", "show route"}
	a, err := commandSource(source{}, "edge", cmds, []string{"version A\n----- Command 2 -----\n", "route A\nroute B\n"}, 0, true)
	if err != nil || a.commandAt(3) != 1 || a.commandAt(4) != 2 || a.commandAt(0) != 0 || a.commandAt(7) != 0 {
		t.Fatal("mistook terminal text for a command separator", err)
	}
	a.ignored = map[int]bool{2: true, 6: true}
	v := compareState{sides: [2]source{a, a}, span: [3]int{0, 5, 6}, spaces: true}
	b, err := commandSource(a, "edge", cmds[:1], []string{"new version\n"}, 1, true)
	if err != nil {
		t.Fatal(err)
	}
	v.refreshSide(0, b)
	if v.span != [3]int{0, 4, 5} || !v.sides[0].ignored[5] || len(v.sides[0].ignored) != 1 || !v.sides[1].ignored[6] || a.lines[1] != "version A" || !v.spaces {
		t.Fatal("lost the original or moved a mark to different text", v.span, v.sides[0].ignored)
	}
	c, err := commandSource(b, "edge", cmds[1:], []string{"route C\n"}, 2, true)
	if err != nil {
		t.Fatal(err)
	}
	v.refreshSide(0, c)
	if v.scoped() || v.skipped() != 2 || v.sides[0].lines[3] != "route C" {
		t.Fatal("stale selection or ignored lines survived changed text")
	}
	for _, text := range []string{"", "x\x00y", strings.Repeat("x\n", maxCompareLines-1)} {
		if _, err := commandSource(a, "edge", cmds[1:], []string{text}, 2, true); err == nil {
			t.Fatal("accepted invalid combined output")
		}
	}
	if _, err := commandSource(a, "edge", cmds[:1], []string{"ok"}, 2, true); err == nil {
		t.Fatal("accepted the wrong command")
	}
}

func TestCompareRefreshWorkflow(t *testing.T) {
	p := sit(t)
	p.size = image.Pt(1360, 820)
	var sent [2]chan string
	connect := func(i int, name string) *tab {
		sent[i] = make(chan string, 32)
		count := 0
		s, _ := simulatedSwitch(t, switchConfig{commands: sent[i], prompts: true, prompt: name + "# ", answer: func(cmd string) string {
			count++
			return fmt.Sprintf("%s answer %d\r\n%s# ", name, count, name)
		}})
		s.Name = name
		v := p.launch(s, false)
		p.signIn(v)
		p.wait(name, func() bool { return strings.Contains(v.all(), name+"#") })
		return v
	}
	right := connect(1, "east")
	p.addSpace()
	left := connect(0, "west")
	p.selectTab(left)
	p.look()
	p.click("Compare")
	p.click("Choose commands…")
	p.click("Different on each side")
	p.fill("Left commands", "show version\nshow ip route")
	p.fill("Right commands", "show system info\nshow route")
	x := p.comparison
	check := func(label string, a, b string) {
		t.Helper()
		p.click(label)
		p.wait("complete "+label, func() bool { return p.top() == nil })
		for i, want := range []string{a, b} {
			var got []string
			for len(sent[i]) != 0 {
				got = append(got, <-sent[i])
			}
			if strings.Join(got, "\n") != want {
				t.Fatalf("%s side %d received %v, want %q", label, i, got, want)
			}
		}
	}
	check("Run and compare", "show version\nshow ip route", "show system info\nshow route")
	first := x.sides
	p.compareClick("refresh")
	p.key(key.NameReturn, 0)
	if len(sent[0])+len(sent[1]) != 0 || p.top() == nil {
		t.Fatal("unreviewed refresh")
	}
	p.click("Cancel")
	p.compareClick("text-1-4", pointer.ButtonSecondary)
	p.click("Refresh command 2…")
	if !p.sees("Command 2") || p.top().k.vals["view:Left commands"] != "show ip route" || p.top().k.vals["view:Right commands"] != "show route" {
		t.Fatal("wrong command preview", p.all())
	}
	check("Refresh both", "show ip route", "show route")
	for i, s := range x.sides {
		if !slices.Equal(first[i].blocks[0].lines, s.blocks[0].lines) || !strings.Contains(s.lines[3], "answer 3") {
			t.Fatal("unrelated response changed", s.lines)
		}
	}
	p.compareClick("refresh")
	p.below("Commands to refresh")
	p.click("Command 1")
	p.click("Right only")
	if p.sees("Left commands") {
		t.Fatal("still previewing the unselected target")
	}
	fixed := x.sides[0].document
	check("Refresh right", "", "show system info")
	if fixed != x.sides[0].document || !strings.Contains(x.sourceText(1), "answer 4") || !strings.Contains(x.sourceText(1), "answer 3") {
		t.Fatal("one-sided refresh overwrote other results", x.report())
	}
	p.compareClick("swap")
	p.compareClick("refresh")
	p.click("Left only")
	check("Refresh left", "", "show system info\nshow route")
	if x.sides[1].document != fixed {
		t.Fatal("swap refreshed wrong side")
	}
	p.compareClick("undo")
	p.compareClick("undo")
	if x.sides[0].document != fixed || x.plan.tab(p.UI, 0) != left || x.plan.tab(p.UI, 1) != right {
		t.Fatal("undo lost original sessions")
	}
	p.compareClick("refresh")
	check("Refresh both", "show version\nshow ip route", "show system info\nshow route")
	if !strings.Contains(x.sourceText(0), "answer 5") || !strings.Contains(x.sourceText(1), "answer 8") {
		t.Fatal("full refresh incomplete", x.report())
	}
	p.compareClick("expand")
	old := x.sides
	p.compareClick("current")
	p.click("Replace left")
	if !x.docked || x.sides[0].commandCount() != 0 || x.sides[1].document != old[1].document || x.sourceText(0) != "west answer 5" {
		t.Fatal("replace left", x.report())
	}
	p.compareClick("refresh")
	if p.sees("Refresh both") || p.sees("Left commands") {
		t.Fatal("offered to rerun a snapshot")
	}
	check("Refresh right", "", "show system info\nshow route")
	if !x.docked || x.sourceText(0) != "west answer 5" {
		t.Fatal("changed layout or static text")
	}
	p.compareClick("undo")
	p.compareClick("undo")
	end := left.vt.CursorPosition().Y - 1
	left.from, left.to, left.selected = image.Pt(0, end), image.Pt(left.cols-1, end), true
	p.look()
	p.compareClick("current")
	left.selected = false // the menu must hold the original selected text
	p.click("Replace right")
	if x.sides[0].document != old[0].document || strings.TrimSpace(x.sourceText(1)) != "west answer 5" || x.sides[1].commandCount() != 0 || len(sent[0])+len(sent[1]) != 0 {
		t.Fatal("selection replacement changed another side or sent input", x.report())
	}
	p.compareClick("undo")
	p.compareClick("refresh")
	right.info.Generation++
	p.look()
	if p.top().ready() == "" {
		t.Fatal("refresh available on a reconnected tab")
	}
	p.submit(p.top())
	p.look()
	if len(sent[0])+len(sent[1]) != 0 || x.sides[0].document != old[0].document || x.sides[1].document != old[1].document {
		t.Fatal("stale plan sent commands or changed the display")
	}
	p.click("Left only")
	check("Refresh left", "show version\nshow ip route", "")
	p.security = app.Security{Mode: app.StrictSecurity}
	if x.canRefresh(p.UI) {
		t.Fatal("refresh enabled in STIG")
	}
	x.refreshDialog(p.UI, 0)
	if p.top() != nil || len(sent[0])+len(sent[1]) != 0 {
		t.Fatal("STIG permitted refresh")
	}
	if strings.Contains(string(p.memory()), "show system info") {
		t.Fatal("persisted rerun commands")
	}
}

func TestCompareRefreshFailureIsAtomic(t *testing.T) {
	p := sit(t)
	sent := make(chan string, 12)
	count := 0
	s, _ := simulatedSwitch(t, switchConfig{prompts: true, prompt: "core# ", commands: sent, answer: func(cmd string) string {
		count++
		if count == 3 {
			return "Password: "
		}
		return "old right\r\ncore# "
	}})
	s.Name = "core"
	right := p.launch(s, false)
	p.signIn(right)
	p.wait("prompt", func() bool { return strings.Contains(right.all(), "core#") })
	a := compareHost(t, p, "branch", "sample\r\n", sent)
	p.selectTab(a)
	p.look()
	p.click("Compare")
	p.click("Choose commands…")
	p.click("Different on each side")
	p.fill("Left commands", "show version")
	p.fill("Right commands", "show version\nshow route")
	p.click("Run and compare")
	x := p.comparison
	p.wait("uneven comparison", func() bool { return p.top() == nil && x.ready() })
	left, before, depth := x.sides[0].document, x.sides[1].document, len(x.undo)
	if len(sent) != 3 || x.sides[0].commandCount() != 1 || x.sides[1].commandCount() != 2 {
		t.Fatal("unequal capture", x.report())
	}
	p.compareClick("text-1-4", pointer.ButtonSecondary)
	p.click("Refresh command 2…")
	if !p.sees("Refresh right") || p.sees("Left commands") {
		t.Fatal("missing peer should not receive a command")
	}
	p.click("Cancel")
	p.compareClick("refresh")
	p.click("Refresh both")
	p.wait("refresh failed", func() bool { return p.top() != nil && !p.top().busy && p.top().problem != "" })
	if x.sides[0].document != left || x.sides[1].document != before || len(x.undo) != depth || len(sent) > 5 || !strings.Contains(p.top().problem, "input requested") {
		t.Fatal("failed refresh changed snapshots, advanced to another command, or missed question", len(sent), p.top().problem)
	}
	p.click("Cancel")
}

func TestCompareRefreshReveal(t *testing.T) {
	p := sit(t)
	p.size = image.Pt(900, 540)
	x := p.comparePanel()
	var pair [2]source
	for i := range pair {
		var err error
		pair[i], err = commandSource(source{}, "edge", []string{"long", "short"}, []string{strings.Repeat(digits(i)+" line\n", 130), "end " + digits(i)}, 0, true)
		if err != nil {
			t.Fatal(err)
		}
	}
	x.replace(compareState{sides: pair})
	x.expanded = true
	p.openCompare()
	x.revealCommand(1, 2)
	p.look()
	if x.scroll.off == 0 || !p.reads("end 1") {
		t.Fatal("did not reveal the refreshed command", x.scroll.off, p.all())
	}
}
