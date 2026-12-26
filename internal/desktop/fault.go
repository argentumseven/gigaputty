package desktop

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
)

// A mistake in one button or window must not end the connections in all the
// others. It is caught here, what it belongs to is closed, and the rest goes
// on. The details have the places in the program, but none of its data: a
// terminal can show anything.

// try runs what a click or an event does.
func (u *UI) try(fn func()) {
	defer func() {
		if e := recover(); e != nil {
			u.fault(e)
		}
	}()
	fn()
}

// rescue does the same for work beside the window.
func (u *UI) rescue() {
	if e := recover(); e != nil {
		text, where := u.traced(e)
		u.post(func() { u.failed(text, where) })
	}
}

// tryDraw draws the window. If that fails the window on top is closed, or else
// the pane. It gives up when this does not help.
func (u *UI) tryDraw(gtx layout.Context, draw func()) {
	defer func() {
		e := recover()
		if e == nil {
			u.faults = 0
			return
		}
		if u.faults++; u.faults > 6 {
			panic(e)
		}
		u.fault(e)
		gtx.Ops.Reset()
		canvas{UI: u, gtx: gtx}.box(0, 0, 1<<13, 1<<13, 0, u.backdrop)
		gtx.Execute(op.InvalidateCmd{})
		u.carry = nil
		switch d := u.top(); {
		case u.pop != nil:
			u.pop = nil
		case d != nil:
			u.try(func() { u.dismiss(d) })
			if u.top() == d {
				u.modal = u.modal[:len(u.modal)-1]
			}
		default:
			u.pane = ""
		}
	}()
	draw()
}

func (u *UI) fault(e any) { u.failed(u.traced(e)) }

// traced says what went wrong and where.
func (u *UI) traced(e any) (text, where string) {
	if u.strict {
		panic(e)
	}
	text = fmt.Sprintf("%T", e)
	if r, ok := e.(runtime.Error); ok {
		text = r.Error()
	}
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for {
		f, more := frames.Next()
		if f.Function != "" && !strings.HasPrefix(f.Function, "runtime.") {
			at := filepath.Base(f.File) + ":" + digits(f.Line)
			if where == "" && strings.Contains(f.Function, "gigaputty") && !strings.HasPrefix(at, "fault.go") {
				where = at
			}
			text += "\n" + f.Function + " " + at
		}
		if !more {
			return text, where
		}
	}
}

func (u *UI) failed(text, where string) {
	u.say("Something in this window failed at "+first(where, "an unknown place")+". Your sessions go on", true)
	n := &u.toasts[len(u.toasts)-1]
	n.act, n.run, n.till = "Copy details", func() { u.copy(text) }, time.Now().Add(20*time.Second)
}
