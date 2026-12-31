package desktop

import (
	"image"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestComparePresetDetection(t *testing.T) {
	for _, tt := range []struct{ detected, bar, want string }{
		{"cisco-ios", "", presetIOS},
		{"cisco-ios", "cisco-ios-router", presetIOS},
		{"cisco-ios", "cisco-nxos", presetNX},
		{"cisco-ios", "cisco-iosxr", presetXR},
		{"cisco-asa", "", presetASA},
		{"cisco-asa", "cisco-ftd", ""},
		{"juniper-junos", "", presetJunos},
		{"juniper-junos", "juniper-srx", presetSRX},
		{"arista-eos", "", presetEOS},
		{"aruba-hpe", "aruba-cx", presetAruba},
		{"aruba-hpe", "aruba-wireless", ""},
		{"huawei-comware", "comware", presetVRP},
		{"fortinet-fortios", "", presetForti},
		{"paloalto-panos", "", presetPAN},
		{"vyos-frr", "vyos", presetVyOS},
		{"vyos-frr", "frr", ""},
		{"linux-admin", "linux-debian", presetLinux},
		{"linux-admin", "general", ""},
		{"windows-admin", "", presetWin},
		{"network-generic", "", ""},
		{"", "", ""},
	} {
		v := &tab{bar: "cisco-nxos"}
		v.info.Detected, v.info.Bar = tt.detected, tt.bar
		v.info.Session.ButtonBar = "juniper-srx"
		if got := detectedPreset(v); got != tt.want {
			t.Errorf("%+v: got %q", tt, got)
		}
	}
	v := &tab{}
	v.info.Detected, v.info.Session.Protocol = "windows-admin", model.ProtoLocal
	v.info.Session.Local.Command = "C:\\Windows\\System32\\cmd.exe"
	if detectedPreset(v) != "" {
		t.Fatal("offered PowerShell presets in Command Prompt")
	}
	v.info.Session.Local.Command = "C:\\Program Files\\PowerShell\\7\\pwsh.exe"
	if detectedPreset(v) != presetWin {
		t.Fatal("did not recognize PowerShell")
	}
	if len(presetMatches(presetSRX, "bgp")) == 0 || len(presetMatches(presetSRX, "security zones")) == 0 || len(presetMatches(presetJunos, "security zones")) != 0 {
		t.Fatal("SRX should have Junos commands as well as its own")
	}
}

func TestComparePresetSessionFilters(t *testing.T) {
	p := sit(t)
	sent := make(chan string, 8)
	connect := func(prompt, want string) *tab {
		t.Helper()
		s, _ := simulatedSwitch(t, switchConfig{prompts: true, commands: sent, prompt: prompt})
		v := p.launch(s, false)
		p.signIn(v)
		p.wait("detected "+want, func() bool { return v.info.Detected == want })
		return v
	}
	junos := connect("--- JUNOS 21.4R3-S5.4 Kernel 64-bit\r\nadmin@edge> ", "juniper-junos")
	p.addSpace()
	ios := connect("", "cisco-ios")
	p.selectTab(ios)
	p.look()
	plan := (&comparing{}).planFor(p.UI)
	open := func(i int, want string) {
		t.Helper()
		plan.presetMenu(p.UI, i)
		p.look()
		if !p.sees(want) {
			t.Fatalf("expected %q in %s", want, p.all())
		}
	}
	open(0, allPlatforms)
	p.click("Cancel")
	plan.mode = "each"
	open(0, "Auto · "+presetIOS)
	p.fill("Search presets", "bgp")
	p.expect("show ip bgp summary")
	p.below("Platform")
	p.click(allPlatforms)
	p.expect("show bgp summary | no-more")
	p.click("Add to commands")
	open(1, "Auto · "+presetJunos)
	p.click("Configuration as set commands")
	open(0, allPlatforms)
	p.below("Platform")
	p.click("Auto · " + presetIOS)
	p.click("Running configuration")
	if plan.platform[0] != "" || plan.platform[1] != "" || len(sent) != 0 {
		t.Fatal("adding presets should leave automatic detection on and send nothing")
	}
	// A more specific identification becomes available after show version.
	ios.info.Bar = "cisco-nxos"
	open(0, "Auto · "+presetNX)
	p.click("Cancel")
	ios.info.Detected, ios.info.Bar = "juniper-junos", "juniper-srx"
	plan.mode = "same"
	open(0, "Auto · "+presetJunos)
	p.click("Cancel")
	plan.platform = [2]string{presetIOS, allPlatforms}
	plan.sharedPlatform = presetJunos
	next := pickCompareTab(junos)
	next.Generation++
	draft := plan.targets[1].Commands
	plan.setTarget(1, next)
	if plan.platform != [2]string{presetIOS, ""} || plan.sharedPlatform != "" || plan.targets[1].Commands != draft || draft == "" {
		t.Fatal("new connection should clear only affected filters and keep the draft")
	}
	open(0, allPlatforms) // The stale connection cannot supply a shared default.
	p.click("Cancel")
}

func TestComparePresetCatalog(t *testing.T) {
	names, commands := map[[2]string]bool{}, map[[2]string]bool{}
	for _, v := range comparePresets {
		title, body := [2]string{v.platform, v.name}, [2]string{v.platform, v.commands}
		if v.name == "" || v.platform == "" || names[title] || commands[body] {
			t.Errorf("missing or duplicate entry %q", title)
		}
		names[title], commands[body] = true, true
		lines, err := app.CompareCommands(v.commands)
		if err != nil || strings.Join(lines, "\n") != v.commands {
			t.Errorf("invalid preset %v: %v", title, err)
		}
	}
	for _, v := range []struct{ platform, query, first string }{
		{presetJunos, "SHOW Route", "show route | no-more"},
		{presetIOS, "bgp summary", "show ip bgp summary"},
		{presetLinux, "routes ipv6", "ip -6 route show"},
		{presetWin, "get-netroute", "Get-NetRoute"},
		{"", "junos ospf", "show ospf neighbor | no-more"},
	} {
		got := presetMatches(v.platform, v.query)
		if len(got) == 0 || got[0].commands != v.first {
			t.Errorf("search for %+v: %v", v, got)
		}
	}
}

func TestComparePresetPicker(t *testing.T) {
	p := sit(t)
	plan := &comparePlan{mode: "each"}
	plan.targets[0].Commands = "show version\n"
	open := func(side int) { plan.presetMenu(p.UI, side); p.look() }
	open(0)
	p.below("Platform")
	p.click(presetIOS)
	p.fill("Search presets", "bgp")
	p.expect("show ip bgp summary")
	if p.sees("show bgp summary | no-more") {
		t.Fatal("crossed platform filter")
	}
	p.click("BGP summary")
	if p.top() != nil || plan.targets[0].Commands != "show version\nshow ip bgp summary" || plan.targets[1].Commands != "" {
		t.Fatalf("appended to the wrong draft: %+v", plan)
	}
	open(0)
	if !p.sees(presetIOS) || p.sees("All platforms") {
		t.Fatal("forgot platform")
	}
	p.click("Cancel")
	p.size = image.Pt(600, 480)
	open(1)
	p.expect("All platforms")
	p.write("no-such-command")
	p.expect("No matches.")
	p.key(key.NameReturn, 0)
	if p.top() == nil || plan.targets[1].Commands != "" {
		t.Fatal("empty search added a command")
	}
	p.fill("Search presets", "junos interfaces")
	p.key(key.NameDownArrow, 0)
	p.key(key.NameReturn, 0)
	want := presetMatches("", "junos interfaces")[1].commands
	if p.top() != nil || plan.targets[1].Commands != want {
		t.Fatalf("keyboard selection %q want %q", plan.targets[1].Commands, want)
	}
	full := strings.Repeat("show version\n", 31)
	plan.targets[1].Commands = full
	open(1)
	p.fill("Search presets", "hardware and version")
	p.click("Hardware and version")
	p.expect("32 commands")
	if plan.targets[1].Commands != full {
		t.Fatal("failed append damaged existing commands")
	}
	p.click("Cancel")
}
