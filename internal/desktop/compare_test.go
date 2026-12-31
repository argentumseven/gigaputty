package desktop

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/diff"
)

const standardConfig = `hostname BRANCH-17
! Exported at 08:04 UTC
!
interface GigabitEthernet1/0/12
 description Lobby guest AP
 switchport access vlan 30
 switchport mode access
 spanning-tree portfast
 spanning-tree bpduguard enable
!
interface TenGigabitEthernet1/1/1
 description Uplink to DIST-01
 switchport trunk allowed vlan 10,20,30,99
 switchport mode trunk
!
ntp server 192.0.2.20
!
end
`
const deployedConfig = `hostname BRANCH-17
! Exported at 09:18 UTC
!
interface GigabitEthernet1/0/12
 description Lobby guest AP
---- Page 2 ----
 switchport access vlan 20
 switchport mode access
 spanning-tree portfast
!
interface TenGigabitEthernet1/1/1
 description Uplink to DIST-01
 switchport trunk allowed vlan 10,20,99
 switchport mode trunk
!
ntp server 192.0.2.20
!
end
`

func (p *person) compareClick(id string, buttons ...pointer.Buttons) {
	p.t.Helper()
	b := p.buttons["compare-"+id]
	if b == nil || p.UI.frame-b.frame > 1 {
		p.t.Fatalf("missing %q in %s", id, p.all())
	}
	how := pointer.ButtonPrimary
	if len(buttons) > 0 {
		how = buttons[0]
	}
	pt := b.place.Min.Add(b.place.Max).Div(2)
	p.press(pt.X, pt.Y, how, 0)
}

func comparisonPair(t *testing.T, left, right string) *comparing {
	t.Helper()
	a, err := newSource("standard.cfg", left)
	if err != nil {
		t.Fatal(err)
	}
	b, err := newSource("deployed.cfg", right)
	if err != nil {
		t.Fatal(err)
	}
	x := &comparing{compareState: compareState{sides: [2]source{a, b}, metadata: true}}
	x.rebuild(true)
	return x
}

func TestCompareFilesNative(t *testing.T) {
	p := sit(t)
	p.size = image.Pt(1440, 810)
	p.lastDir = t.TempDir()
	files := map[string]string{"standard.cfg": standardConfig, "deployed.cfg": deployedConfig}
	stats := map[string]os.FileInfo{}
	for name, body := range files {
		path := filepath.Join(p.lastDir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		stats[name], _ = os.Stat(path)
	}
	p.look()
	p.click("Compare files")
	p.expect("standard.cfg")
	if p.sees("New folder…") {
		t.Fatal("mutable file picker")
	}
	p.click("deployed.cfg")
	p.click("standard.cfg")
	p.click("Swap")
	p.click("Open")
	p.wait("files compared", func() bool { return p.comparing() && p.comparison.ready() })
	x := p.comparison
	if x.sides[0].name != "standard.cfg" || x.changes() != 5 {
		t.Fatalf("file order or counts: %s %s", p.all(), x.report())
	}
	p.write("this must not change either source")
	p.key(key.NameDeleteBackward, 0)
	p.key(key.NameDeleteForward, 0)
	p.compareClick("line-1-6")
	if !x.sides[1].ignored[6] || x.skipped() != 1 {
		t.Fatal("right margin click", p.all())
	}
	p.compareClick("line-1-6")
	if x.skipped() != 0 {
		t.Fatal("toggle back")
	}
	p.compareClick("line-1-6")
	p.compareClick("text-0-2", pointer.ButtonSecondary)
	p.click("Ignore both lines")
	if x.changed != 2 || x.removed != 1 || x.added != 0 || x.skipped() != 3 {
		t.Fatal(x.report())
	}
	if !slices.Contains(x.list, diff.Pair{A: 6, B: 7}) {
		t.Fatal("VLAN not aligned")
	}
	p.compareClick("copy")
	if _, _, ok := p.router.WriteClipboard(); ok {
		t.Fatal("copied without confirmation")
	}
	p.click("Copy to clipboard")
	_, out, ok := p.router.WriteClipboard()
	if !ok || bytes.Contains(out, []byte("Exported at")) || bytes.Contains(out, []byte("---- Page")) || !bytes.Contains(out, []byte("Ignored comparison lines: 2, 6")) || !bytes.Contains(out, []byte("bpduguard")) {
		t.Fatalf("bad report %q", out)
	}
	p.compareClick("line-0-2")
	if x.sides[0].ignored[2] || !x.sides[1].ignored[2] {
		t.Fatal("restored wrong timestamp")
	}
	p.compareClick("undo")
	if x.skipped() != 3 {
		t.Fatal("undo one-sided restore")
	}
	p.click("3 ignored")
	p.compareClick("restore0")
	if x.skipped() != 2 {
		t.Fatal("individual restore")
	}
	p.click("Restore all")
	if x.skipped() != 0 || x.changes() != 5 {
		t.Fatal("restore all")
	}
	p.compareClick("undo")
	p.compareClick("swap")
	if !x.sides[0].ignored[6] || x.sides[1].ignored[6] {
		t.Fatal("markers changed source")
	}
	p.compareClick("layout")
	if !x.unified {
		t.Fatal("unified view")
	}
	p.compareClick("line-0-6")
	if x.sides[0].ignored[6] {
		t.Fatal("restore from unified view")
	}
	p.compareClick("scope")
	p.click("interface GigabitEthernet1/0/12")
	if !x.scoped() || x.outside < 1 || strings.Contains(x.report(), "trunk allowed") {
		t.Fatal("bad scope", x.report())
	}
	p.compareClick("close")
	if p.comparing() {
		t.Fatal("not hidden")
	}
	p.key(key.NameF8, key.ModCtrl)
	if !p.comparing() || x.section == "" || !x.unified {
		t.Fatal("reopen lost state", p.all())
	}
	p.click("Show full config")
	p.compareClick("new")
	if x.ready() || x.sides[0].document != nil {
		t.Fatal("New still populated")
	}
	p.key("Z", key.ModShortcut)
	if !x.ready() {
		t.Fatal("undo New")
	}
	p.compareClick("clear")
	if p.top() == nil || p.top().title != "Clear comparison?" {
		t.Fatal("clear confirmation missing", p.all())
	}
	p.click("Clear comparison")
	if p.comparison != nil {
		t.Fatal("Clear left undo or data")
	}
	for name, body := range files {
		path := filepath.Join(p.lastDir, name)
		now, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body || !os.SameFile(stats[name], now) || !stats[name].ModTime().Equal(now.ModTime()) {
			t.Fatal("source changed", name, err)
		}
	}
}

func TestCompareTwoSSHServers(t *testing.T) {
	p := sit(t)
	commands := make(chan string, 20)
	open := func(host, ip, extra string) *tab {
		prompt := "demo@" + host + ":~$ "
		lines := "127.0.0.1        localhost\r\n127.0.1.1        " + host + "\r\n::1              localhost ip6-localhost\r\n\r\n# Application services\r\n192.0.2.20       gateway.lab\r\n" + ip + "      db.lab\r\n192.0.2.30       metrics.lab\r\n" + extra
		session, _ := simulatedSwitch(t, switchConfig{prompt: prompt, prompts: true, reply: lines, commands: commands})
		session.Name = host
		v := p.launch(session, false)
		p.signIn(v)
		p.wait("Linux prompt", func() bool { return strings.Contains(v.all(), strings.TrimSpace(prompt)) })
		p.selectTab(v)
		p.look()
		p.write("cat /etc/hosts")
		p.wait("echo", func() bool { return strings.Contains(v.all(), "cat /etc/hosts") })
		p.key(key.NameReturn, 0)
		p.wait("hosts output", func() bool { return strings.Count(v.all(), strings.TrimSpace(prompt)) == 2 })
		return v
	}
	a := open("web-a", "192.0.2.41", "")
	p.click("Set baseline")
	x := p.comparison
	if !p.comparing() || x.ready() || x.sides[0].document == nil {
		t.Fatal("baseline missing")
	}
	left := x.sides[0].document
	p.write("should never be sent")
	p.key(key.NameReturn, 0)
	p.key("V", key.ModCtrl|key.ModShift)
	if p.router.ClipboardRequested() {
		t.Fatal("terminal paste shortcut active")
	}
	p.compareClick("close")
	b := open("web-b", "192.0.2.42", "192.0.2.60       cache.lab\r\n")
	p.click("Compare with baseline")
	if !x.ready() || x.sides[0].document != left || x.changes() != 3 {
		t.Fatal(p.all(), x.report())
	}
	for _, s := range []string{"192.0.2.41", "192.0.2.42", "cache.lab", "web-a", "web-b"} {
		if !strings.Contains(x.report(), s) {
			t.Fatal("missing "+s, x.report())
		}
	}
	for _, s := range []string{"demo@", "metrics.lab", "should never"} {
		if strings.Contains(x.report(), s) {
			t.Fatal("leak", x.report())
		}
	}
	p.compareClick("source0")
	if !p.sees(a.title()) || !p.sees(b.title()) {
		t.Fatal("missing recent sources", p.all())
	}
	p.key(key.NameEscape, 0)
	p.compareClick("follow")
	if !x.follow {
		t.Fatal("follow not enabled")
	}
	original := x.sides[1].document
	p.compareClick("line-1-9")
	p.compareClick("close")
	p.write("cat /etc/hosts")
	p.wait("second echo", func() bool { return strings.Count(b.all(), "cat /etc/hosts") == 2 })
	p.key(key.NameReturn, 0)
	p.wait("follow updated", func() bool { return x.sides[1].document != original })
	if x.sides[0].document != left || x.skipped() != 0 || p.comparing() {
		t.Fatal("Follow altered baseline, markers or focus")
	}
	p.key(key.NameF8, key.ModCtrl)
	p.compareClick("follow")
	if x.follow {
		t.Fatal("Follow did not stop")
	}
	if len(commands) != 3 {
		t.Fatal("unexpected commands", len(commands))
	}
	for range 3 {
		if got := <-commands; got != "cat /etc/hosts" {
			t.Fatalf("sent %q", got)
		}
	}
}

func TestCompareClipboardAndFiles(t *testing.T) {
	p := sit(t)
	p.key(key.NameF8, key.ModCtrl)
	if !p.comparing() || p.comparison.sides[0].document != nil {
		t.Fatal("no empty setup", p.all())
	}
	p.click("Paste")
	p.clipboardReply("hostname a\ninterface Ethernet1\n ip address 192.0.2.1\n")
	p.write("attack")
	p.key(key.NameDeleteForward, 0)
	p.click("Use as baseline")
	p.lastDir = t.TempDir()
	name := filepath.Join(p.lastDir, "test.cfg")
	if err := os.WriteFile(name, []byte("hostname b\ninterface Ethernet1\n ip address 192.0.2.2\n"), 0600); err != nil {
		t.Fatal(err)
	}
	p.click("Open file")
	p.expect("test.cfg")
	// Deliver a double-click as one burst. Waiting for five rendered frames
	// between clicks can exceed the desktop interval under the race detector.
	px, py := p.place("test.cfg")
	p.point(pointer.Move, 0, px, py, 0)
	now := time.Duration(time.Now().UnixNano())
	for range 2 {
		p.router.Queue(
			pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, PointerID: 1, Buttons: pointer.ButtonPrimary, Position: p.mouse, Time: now},
			pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, PointerID: 1, Position: p.mouse, Time: now + 30*time.Millisecond},
		)
		now += 100 * time.Millisecond
	}
	p.look()
	p.wait("second source", func() bool { return p.comparison.ready() })
	x := p.comparison
	if x.changes() != 2 || x.sides[0].lines[0] != "hostname a" {
		t.Fatal(x.report())
	}
	p.compareClick("source1")
	p.click("Open file…")
	p.key(key.NameEscape, 0)
	if x.changes() != 2 {
		t.Fatal("cancel changed source")
	}
	p.compareClick("filter")
	p.click("Ignore spacing and indentation")
	p.click("Apply")
	if !x.spaces {
		t.Fatal("spacing filter")
	}
}

func TestCompareBoundaryCases(t *testing.T) {
	for _, text := range []string{"", " \n", "nul\x00", "\xff", "hidden\u202e.exe", "pass\u200bword", "\x1b[0m", strings.Repeat("a", maxCompareBytes+1), strings.Repeat("x\n", maxCompareLines+1), strings.Repeat("x", maxLineBytes+1)} {
		if _, err := newSource("file", text); err == nil {
			t.Fatal("accepted invalid input of length", len(text))
		}
	}
	x := comparisonPair(t, "x\na\ny\nb\nz", "x\nnotice\na\ny\nb\nz")
	x.ignore(diff.Pair{B: 2}, true)
	if x.changes() != 0 || x.report() != "" || x.invalid != "" {
		t.Fatal("matching after exclusion")
	}
	x = comparisonPair(t, "first\nold", "first\nnew")
	x.ignore(diff.Pair{A: 2, B: 2}, true)
	x.ignore(diff.Pair{A: 1, B: 1}, true)
	if x.invalid == "" || x.report() != "" {
		t.Fatal("false match for all excluded")
	}
	x.restoreAll()
	if x.invalid != "" || x.changes() != 1 {
		t.Fatal(x.report())
	}
	x.pattern = "["
	x.rebuild(true)
	if x.invalid == "" || x.report() != "" {
		t.Fatal("invalid expression accepted")
	}
	x = comparisonPair(t, "a\tb\nfoo  \n", "a       b\nfoo\n")
	if x.changes() != 2 {
		t.Fatal("whitespace hidden by default", x.report())
	}
	x.spaces = true
	x.rebuild(true)
	if x.changes() != 0 {
		t.Fatal("spacing filter failed")
	}
	for i := 0; i < 40; i++ {
		x.swap()
	}
	if len(x.undo) > 18 {
		t.Fatal("undo not bounded")
	}
}

func TestCompareSelectionAndReflow(t *testing.T) {
	v := plainTab(72, 12, 12)
	defer v.stop()
	v.info.ID = "test"
	v.info.State, v.started = "new", true
	v.output([]byte("root@lab> show route"))
	v.mark()
	v.output([]byte("\r\nfirst\r\nsecond\r\nthird\r\nroot@lab> "))
	v.selected = true
	v.from = image.Pt(0, 2)
	v.to = image.Pt(4, 3)
	pick, err := v.takeOutput("", outputID{})
	if err != nil || pick.start != 2 || !slices.Equal(pick.excerpt, []string{"second", "third"}) {
		t.Fatal(err, pick)
	}
	v.selected = false
	v.output([]byte("show version"))
	v.mark()
	v.output([]byte("\r\nVersion abcdefghijklmnopqrstuv\r\nroot@lab> "))
	old := v.outputSpans()
	if len(old) != 2 {
		t.Fatal(old)
	}
	for _, w := range []int{11, 25, 45, 70} {
		v.fit(w, 12)
		s, err := v.takeOutput("last", old[1].id)
		if err != nil || len(s.lines) != 3 || s.lines[1] != "second" {
			t.Fatalf("after reflow %d: %v %v", w, s, err)
		}
	}
	v.output([]byte(strings.Repeat("extra output\r\n", 60)))
	if _, err = v.takeOutput("last", old[1].id); err == nil {
		t.Fatal("expired output still selectable")
	}
	if pick.lines[0] != "first" || pick.excerpt[0] != "second" {
		t.Fatal("immutable snapshot lost")
	}
}

func TestCompareSavedConfig(t *testing.T) {
	p := sit(t)
	x := comparisonPair(t, standardConfig, deployedConfig)
	p.comparison = x
	then := time.Now().Add(-time.Hour)
	p.captured(&tab{ui: p.UI}, &app.ConfigSaved{BeforeAt: &then, Before: "uptime 1\nsame\nleft", Text: "uptime 2\nsame\nright", Ignore: "uptime .*"})
	p.look()
	p.click("Show what changed")
	if !p.comparing() || x.changes() != 1 || x.pattern != "uptime .*" {
		t.Fatal(x.report())
	}
	p.compareClick("undo")
	if x.changes() != 5 {
		t.Fatal("previous comparison lost")
	}
}

func TestCompareFollowSessionBoundaries(t *testing.T) {
	v := plainTab(100, 24, 40)
	defer v.stop()
	v.info.ID, v.info.State, v.info.Generation = "juniper", "open", 8
	v.ui.tabs = map[string]*tab{v.info.ID: v}
	issue := func(cmd, output string) {
		v.output([]byte(cmd))
		v.mark()
		v.output([]byte("\r\n" + output + "\r\n"))
	}
	v.output([]byte("operator@edge> "))
	issue("show configuration | display set", "set protocols bgp group CORE import OLD")
	v.output([]byte("operator@edge> "))
	base, err := v.takeOutput("", outputID{})
	if err != nil {
		t.Fatal(err)
	}
	issue("show configuration | display set", "set protocols bgp group CORE import NEW")
	v.output([]byte("operator@edge> "))
	second, err := v.takeOutput("", outputID{})
	if err != nil {
		t.Fatal(err)
	}
	x := v.ui.comparePanel()
	x.replace(compareState{sides: [2]source{base, second}})
	x.setScope("protocols bgp group CORE", [3]int{})
	x.ignore(diff.Pair{B: 1}, true)
	x.setFollow(v.ui)
	if !x.follow {
		t.Fatal("can't follow")
	}
	issue("show configuration | display set", "set protocols bgp group CORE import NEXT")
	v.output([]byte("---(more 20%)---"))
	x.refresh(v)
	if x.sides[1].document != second.document {
		t.Fatal("updated at pager")
	}
	v.output([]byte("\r\x1b[Kother@router> "))
	x.refresh(v)
	if x.sides[1].document != second.document {
		t.Fatal("updated at wrong prompt")
	}
	v.output([]byte("\r\x1b[Koperator@edge> "))
	x.refresh(v)
	if x.sides[0].document != base.document || x.sides[1].document == second.document || x.skipped() != 0 || x.section == "" || !strings.Contains(x.report(), "import NEXT") {
		t.Fatal("lost scope or replayed markers", x.report())
	}
	current := x.sides[1].document
	issue("show configuration | display set | match secret", "sensitive content")
	v.output([]byte("operator@edge> "))
	x.refresh(v)
	if x.sides[1].document != current {
		t.Fatal("Follow accepted other command")
	}
	v.info.Generation++
	if x.canFollow(v.ui) {
		t.Fatal("crossed reconnect")
	}
	v.info.Generation--
	v.info.Private = true
	if x.canFollow(v.ui) {
		t.Fatal("private follow")
	}
	v.info.Private = false
	v.info.Commands = "off"
	if x.canFollow(v.ui) {
		t.Fatal("command history disabled, Follow still available")
	}
	v.info.Commands = ""
	v.ui.security.Mode = app.StrictSecurity
	if x.canFollow(v.ui) {
		t.Fatal("strict follow")
	}
	for _, p := range v.outputSpans() {
		if p.label != "Output" {
			t.Fatal("strict label", p.label)
		}
	}
}

func TestCompareReadOnlyAndIgnoredKeyboard(t *testing.T) {
	p := sit(t)
	x := comparisonPair(t, "a\nb\nc", "a\nb\nd")
	p.comparison = x
	p.openCompare()
	p.look()
	p.compareClick("text-0-3")
	if x.skipped() != 0 {
		t.Fatal("text click changed markers")
	}
	p.key(key.NameSpace, 0)
	if x.skipped() != 1 || !x.sides[0].ignored[3] {
		t.Fatal("Space did not toggle")
	}
	p.key(key.NameSpace, 0)
	if x.skipped() != 0 {
		t.Fatal("could not undo with Space")
	}
	p.compareClick("line-1-3")
	p.compareClick("line-0-3")
	if x.changes() != 0 || !p.reads("after exclusions") {
		t.Fatal("unqualified false match", p.all())
	}
	p.compareClick("line-1-3")
	if x.added != 1 || !x.sides[0].ignored[3] {
		t.Fatal("restored wrong side")
	}
	p.compareClick("line-0-3")
	p.compareClick("text-0-1")
	pt := p.buttons["compare-text-0-2"].place.Min.Add(image.Pt(5, 5))
	p.press(pt.X, pt.Y, pointer.ButtonPrimary, key.ModShift)
	p.compareClick("text-0-2", pointer.ButtonSecondary)
	p.click("Focus selection")
	if x.changes() != 0 || x.outside != 1 {
		t.Fatal("failed to focus range", x.span, p.all())
	}
	p.click("Show full config")
	for _, sz := range []image.Point{{820, 550}, {1100, 620}, {1800, 1050}, {680, 500}} {
		p.size = sz
		p.scale = 1.5
		p.look()
		if !p.sees("1 change") || x.changes() != 1 {
			t.Fatal(sz, p.all())
		}
	}
}

func TestCompareSameOutputAndUnequalSelections(t *testing.T) {
	p := sit(t)
	x := comparisonPair(t, "header\na\nold\nkeep\ny", "header\na\nnew\ny")
	for i := range x.sides {
		s := &x.sides[i]
		s.origin = outputID{tab: "test", run: i + 1}
		s.start = 2
		s.excerpt = s.lines[1 : len(s.lines)-1]
	}
	p.comparison = x
	p.openCompare()
	x.rebuild(true)
	p.look()
	if len(x.list) != 3 || x.list[0].A != 2 || x.list[0].B != 2 || x.changes() != 2 {
		t.Fatal(x.list)
	}
	p.compareClick("scope")
	p.click("Full config")
	if len(x.list) != 5 {
		t.Fatal("not expanded", x.list)
	}
	p.compareClick("scope")
	p.click("Excerpts")
	if len(x.list) != 3 {
		t.Fatal("original selections lost")
	}
	before := x.sides[1]
	x.put(p.UI, 1, x.sides[0])
	if !x.sides[1].same(before) {
		t.Fatal("duplicated exact capture")
	}
	full := x.sides[1]
	full.start = 0
	full.excerpt = nil
	x.put(p.UI, 1, full)
	p.look()
	p.key(key.NameEscape, 0)
	if !x.sides[1].same(before) {
		t.Fatal("cancel changed capture")
	}
	x.put(p.UI, 1, full)
	p.look()
	p.click("Compare anyway")
	if !x.sides[1].same(full) {
		t.Fatal("explicit mixed comparison rejected")
	}
}

func TestCompareInvalidPairIsAtomic(t *testing.T) {
	p := sit(t)
	x := comparisonPair(t, "old", "new")
	p.comparison = x
	p.openCompare()
	p.lastDir = t.TempDir()
	for file, data := range map[string]string{"ok.cfg": "ok", "bad.cfg": "bad\x00file"} {
		if err := os.WriteFile(filepath.Join(p.lastDir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p.look()
	p.click("Compare files")
	p.expect("bad.cfg")
	p.click("ok.cfg")
	p.click("bad.cfg")
	p.click("Open")
	p.wait("binary rejected", func() bool { return p.reads("binary data") })
	if x.version != 1 || x.sides[0].lines[0] != "old" || x.sides[1].lines[0] != "new" {
		t.Fatal("partly replaced pair")
	}
}

func TestCompareLongCapture(t *testing.T) {
	lines := make([]string, 25000)
	for i := range lines {
		lines[i] = "description port " + digits(i)
	}
	left := strings.Join(lines, "\n")
	lines[12001] = "description port replacement"
	x := comparisonPair(t, left, strings.Join(lines, "\n"))
	x.fold()
	if x.changes() != 1 || len(x.starts) != 1 || len(x.rows) > 8 || !strings.Contains(x.report(), "12002") {
		t.Fatal("large comparison", x.changes(), len(x.rows))
	}
	x.ignore(diff.Pair{A: 12002, B: 12002}, true)
	x.fold()
	if x.changes() != 0 || len(x.rows) < 3 {
		t.Fatal("ignored line folded away")
	}
}

// Exercise the complete flow without hiding the panel. This also catches
// selections lost on the first terminal resize and accidental key forwarding.
func TestCompareDockedSessionSwitch(t *testing.T) {
	p := sit(t)
	commands := make(chan string, 16)
	open := func(name, body string) *tab {
		session, _ := simulatedSwitch(t, switchConfig{commands: commands, prompts: true, reply: body})
		session.Name = name
		v := p.launch(session, false)
		p.signIn(v)
		p.wait("prompt", func() bool { return strings.Contains(v.all(), "lab-switch#") })
		return v
	}
	run := func(v *tab) {
		p.write("show running-config")
		p.wait("typed command", func() bool { return strings.Contains(v.all(), "show running-config") })
		p.key(key.NameReturn, 0)
		p.wait("finished", func() bool { return strings.Count(v.all(), "lab-switch#") == 2 })
	}
	b := open("access-b", "hostname b\r\ninterface Gi1\r\n switchport access vlan 20\r\nend\r\n")
	a := open("access-a", "hostname a\r\ninterface Gi1\r\n switchport access vlan 10\r\nend\r\n")
	p.selectTab(a)
	p.look()
	run(a)
	a.selected = true
	end := a.vt.CursorPosition().Y
	a.from, a.to = image.Pt(0, end-3), image.Pt(a.cols-1, end-2)
	p.key(key.NameF8, key.ModCtrl)
	x := p.comparison
	if !p.comparing() || !x.docked || x.sides[0].document != nil {
		t.Fatal("opening populated the baseline")
	}
	p.compareClick("current")
	if x.sides[0].start != 2 || !slices.Equal(x.sides[0].excerpt, []string{"interface Gi1", " switchport access vlan 10"}) {
		t.Fatal("lost selection", x.sides[0])
	}
	p.compareClick("sessions")
	p.click("access-b")
	if p.current() != b || !x.open {
		t.Fatal("could not switch", p.all())
	}
	run(b)
	end = b.vt.CursorPosition().Y
	b.from, b.to, b.selected = image.Pt(0, end-3), image.Pt(b.cols-1, end-2), true
	p.look()
	p.compareClick("current")
	if !x.ready() || !x.clips() || x.changes() != 1 || strings.Contains(x.report(), "hostname") || !strings.Contains(x.report(), "vlan 20") {
		t.Fatal("unequal device config", x.report())
	}
	p.compareClick("scope")
	p.click("Full config")
	if x.changes() != 2 || !strings.Contains(x.report(), "hostname") {
		t.Fatal("full config missing", x.report())
	}
	p.compareClick("expand")
	if !x.expanded || x.docked {
		t.Fatal("failed to expand")
	}
	p.write("conf t")
	p.key(key.NameReturn, 0)
	p.compareClick("expand")
	p.compareClick("sessions")
	p.click("access-a")
	p.write("sh")
	p.wait("unfinished input", func() bool { return strings.Contains(a.all(), "lab-switch# sh") && strings.Count(a.all(), "# sh") == 2 })
	p.compareClick("text-0-1")
	p.write("utdown")
	p.key(key.NameReturn, 0)
	p.compareClick("close")
	p.key(key.NameF8, key.ModCtrl)
	if !x.ready() || !x.full || !x.open || len(commands) != 2 || strings.Contains(a.all(), "shutdown") || strings.Contains(b.all(), "conf t") {
		t.Fatal("leaked input or lost comparison", a.all(), b.all(), len(commands))
	}
	if strings.Contains(string(p.memory()), "switchport access vlan") {
		t.Fatal("saved a snapshot in UI state")
	}
}

func TestCompareFoldedNavigationAndTheme(t *testing.T) {
	p := sit(t)
	body := strings.Repeat("same\n", 150)
	a := body + "version 1\n" + body + "address 10.1.2.3\n" + body
	b := body + "version 2\n" + body + "address 10.1.2.4\n" + body
	x := comparisonPair(t, a, b)
	p.comparison = x
	p.openCompare()
	p.look()
	if len(x.starts) != 2 || len(x.rows) > 15 {
		t.Fatal("not folded", len(x.rows))
	}
	p.compareClick("nav0")
	if x.at != 1 {
		t.Fatal("previous from start")
	}
	p.compareClick("nav2")
	if x.at != 0 {
		t.Fatal("next didn't wrap")
	}
	p.compareClick("fold0")
	if len(x.rows) < 150 {
		t.Fatal("fold not expanded")
	}
	p.click("All lines")
	p.compareClick("nav2")
	if x.scroll.off <= 0 {
		t.Fatal("no scrolling to next change", x.scroll.off)
	}
	pos := x.scroll.off
	p.compareClick("close")
	p.key(key.NameF8, key.ModCtrl)
	if x.scroll.off != pos {
		t.Fatal("resume lost scroll", x.scroll.off, pos)
	}
	p.click("Light")
	if !p.light() || x.changes() != 2 {
		t.Fatal("theme change invalidated diff")
	}
	p.click("Changes only")
	if len(x.rows) > 15 {
		t.Fatal("not refolded")
	}
}

func TestCompareOutputIDsSurviveRedrawnPrompts(t *testing.T) {
	v := plainTab(80, 12, 40)
	defer v.stop()
	v.info.ID, v.info.State, v.started = "demo", "new", true
	v.output([]byte("demo@server:~$ cat /etc/hosts"))
	v.mark()
	v.output([]byte("\r\nfirst\r\nsecond\r\ndemo@server:~$ "))
	base, err := v.takeOutput("", outputID{})
	if err != nil {
		t.Fatal(err)
	}
	v.output([]byte("cat /etc/resolv.conf"))
	v.mark()
	v.mark() // repeated submission before the echo moves to a new row
	v.output([]byte("\r\nthird\r\ndemo@server:~$ "))
	pick, err := v.takeOutput("last", base.origin)
	if err != nil || !slices.Equal(pick.lines, base.lines) || pick.echo != base.echo {
		t.Fatal("menu reference no longer resolves to the selected command", err)
	}
	if _, err := v.takeOutput("last", outputID{v.info.ID, v.info.Generation, 2}); err == nil {
		t.Fatal("resolved a superseded submission to another output")
	}
	v.wipe()
	if _, err := v.takeOutput("last", base.origin); err == nil || base.lines[1] != "second" {
		t.Fatal("wipe changed a snapshot or retained a stale output reference")
	}
}

func TestCompareSelectionSkipsFoldedAndIgnored(t *testing.T) {
	p := sit(t)
	body := "visible\nmanual exclusion\n" + strings.Repeat("hidden\n", 14) + "context\ncontext\n"
	x := comparisonPair(t, "old\n"+body+"last old", "new\n"+body+"last new")
	x.ignore(diff.Pair{A: 3, B: 3}, true)
	p.comparison = x
	p.openCompare()
	p.look()
	p.compareClick("text-0-1")
	b := p.buttons["compare-text-0-20"]
	if b == nil {
		t.Fatal("missing last line", p.all())
	}
	pt := b.place.Min.Add(image.Pt(5, 5))
	p.press(pt.X, pt.Y, pointer.ButtonPrimary, key.ModShift)
	p.key("C", key.ModCtrl)
	if _, _, ok := p.router.WriteClipboard(); ok || !p.sees("Copy selected lines") {
		t.Fatal("selection bypassed preview", p.all())
	}
	p.click("Copy to clipboard")
	_, data, ok := p.router.WriteClipboard()
	if !ok || string(data) != "old\nvisible\nhidden\nhidden\ncontext\ncontext\nlast old" {
		t.Fatalf("unexpected selected text: %q", data)
	}
}

func TestCompareExpandedFilterPreservesOriginals(t *testing.T) {
	x := comparisonPair(t, "one\n old\nthree\nfour", "one\nold\nthree\nfour")
	x.spaces, x.unified = true, true
	x.rebuild(true)
	x.folds[0] = true
	x.fold()
	if x.changes() != 0 || len(x.rows) != 5 || x.rows[1].single != 1 || x.rows[2].single != 2 {
		t.Fatal("expanded unchanged block suppressed a side", x.rows)
	}
}
