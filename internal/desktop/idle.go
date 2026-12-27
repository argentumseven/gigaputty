package desktop

import (
	"math"
	"time"

	"gioui.org/op"

	"github.com/argentumseven/gigaputty/internal/app"
)

// The idle timer ends connections, transfers and edits. Someone who watches a
// terminal without touching anything has to see that coming.

// idleNotice is how long before the end the warning is there.
func idleNotice(minutes int) time.Duration {
	return min(time.Minute, time.Duration(minutes)*time.Minute/4)
}

func (c canvas) idleWarning() {
	if c.idleAt.IsZero() {
		return
	}
	now := time.Now()
	left := c.idleAt.Sub(now)
	if notice := idleNotice(c.state.Settings.VaultLockMin); left > notice {
		c.gtx.Execute(op.InvalidateCmd{At: c.idleAt.Add(-notice)})
		return
	}
	n := max(1, int(math.Ceil(left.Seconds())))
	c.gtx.Execute(op.InvalidateCmd{At: now.Add(left - time.Duration(n-1)*time.Second)})
	title := "Signing out in " + plural(n, "one second", "seconds")
	text := "Move the mouse or press a key to stay signed in."
	if open := app.OpenCount(c.a); open > 0 {
		text = plural(open, "One connection ends", "connections end") + " with it. " + text
	}
	w := min(c.width()-32, max(c.textW(text), c.textW(title))+76)
	tw, th := c.measure(text, 13, false, w-66)
	h := th + 48
	x, y := (c.width()-w)/2, 14
	for i := range 6 {
		c.box(x-i*2, y+5-i, w+i*4, h+i*3, c.radius+i*2, ink{A: 24})
	}
	c.outline(x-1, y-1, w+2, h+2, min(c.radius, 9)+1, c.panel, c.warn)
	c.icon("lock", x+18, y+(h-22)/2, 22, c.warn)
	c.strong(x+52, y+11, w-60, 20, c.fg, title)
	c.para(x+52, y+34, tw+6, 13, c.sub, text, false)
}

// idleReason tells at the next sign-in what has happened meanwhile.
func (u *UI) idleReason(now time.Time) string {
	s := "Signed out at " + now.Format(time.TimeOnly) + " after " + plural(u.state.Settings.VaultLockMin, "one minute", "minutes") + " without input."
	if n := app.OpenCount(u.a); n > 0 {
		s += " " + plural(n, "One open connection was", "open connections were") + " ended."
	}
	return s
}

// SignedOut is why the profile was closed by itself, if it was.
func (u *UI) SignedOut() string { return u.signedOut }

// Greet shows at sign-in why the last profile was closed.
func (u *UI) Greet(why string) { u.greeting = why }
