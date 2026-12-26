package desktop

import (
	"strings"
	"testing"

	"gioui.org/op"
)

// A mistake in a button, a window or beside them costs no session.
func TestFaultsKeepSessions(t *testing.T) {
	session, _ := simulatedSwitch(t, switchConfig{})
	p := sit(t)
	v := p.launch(session, false)
	p.signIn(v)
	p.strict = false
	secret := "secret of a device"
	alive := func(what string) {
		t.Helper()
		p.expect("Something in this window failed at fault_test.go:")
		if p.top() != nil || !v.online() || p.current() != v {
			t.Fatalf("%s: %v", what, v.info)
		}
		v.vt.SendText("still here " + what)
		p.wait(what, func() bool { return strings.Contains(v.all(), "still here "+what) })
		n := p.toasts[len(p.toasts)-1]
		n.run()
		if !strings.Contains(p.clipWrite, "fault_test.go") || strings.Contains(p.clipWrite, secret) {
			t.Fatalf("report: %s", p.clipWrite)
		}
		p.toasts = nil
	}
	var none []int
	p.later(func() { none[len(secret)]++ })
	alive("a click")
	p.later(func() { panic(secret) })
	alive("a panic")
	d := p.show("Broken")
	d.body = func(f *form) {
		op.Offset(f.gtx.Constraints.Max).Push(f.gtx.Ops)
		none[3]++
	}
	alive("a window")
	p.task(func() error { none[1]++; return nil })
	alive("work beside it")
}
