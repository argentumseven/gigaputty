package desktop

import (
	"image"

	"github.com/argentumseven/gigaputty/internal/filedrop"
)

// FileDrops gives each native window a fresh target. OS callbacks only use
// its published rectangles. UI and profile state stay on the UI goroutine.
func (u *UI) FileDrops(t *filedrop.Target) {
	u.suspendDrops()
	u.drops = t
}

func (u *UI) suspendDrops() {
	if u.drops != nil {
		u.drops.Set(nil)
	}
	u.dropEpoch++
	if x := u.comparison; x != nil {
		x.loading = [2]*fileRead{}
		if x.cancel != nil {
			x.cancel()
			x.cancel = nil
		}
	}
}

func (u *UI) undoComparison() {
	u.dropEpoch++
	u.comparison.restore()
}

func (u *UI) allowFileDrop() bool {
	return u.a != nil && !u.quitting && u.gate == nil && !u.profileKey.ScreenLocked()
}

func (c canvas) drawFileDrops() {
	t := c.drops
	if t == nil {
		return
	}
	u, d := c.UI, c.top()
	if !u.allowFileDrop() || u.pop != nil || (d != nil && (d.compareFiles == nil || d.busy)) || (d == nil && !c.comparing() && c.pane == "files") {
		t.Set(nil)
		return
	}
	rect, side := c.seen, filedrop.Any
	if d != nil {
		rect, side = d.win.displayed, *d.compareFiles
	} else if c.comparing() {
		rect, side = c.dropBounds, filedrop.Split
	}
	epoch := u.dropEpoch
	bounds := image.Rect(c.p(rect.Min.X), c.p(rect.Min.Y), c.p(rect.Max.X), c.p(rect.Max.Y))
	accept := func(which int, paths []string, err error) {
		u.post(func() {
			if u.drops != t || epoch != u.dropEpoch || !u.allowFileDrop() || u.top() != d || u.pop != nil {
				return
			}
			if err != nil {
				u.problem(err)
				return
			}
			if d != nil {
				u.dismiss(d)
			}
			u.activeNow()
			u.loadCompareFiles(u.comparePanel(), which, paths)
		})
	}
	t.Set(&filedrop.Area{Bounds: bounds, Scale: c.gtx.Metric.PxPerDp, Side: side, Accept: accept})
	over, ok := t.Hover()
	if !ok || rect.Empty() {
		return
	}
	// Align the targets with the comparison, including when the terminal is
	// docked on the left. Don't add input widgets over the underlying view.
	c.area(rect.Min.X, rect.Min.Y, rect.Dx(), rect.Dy(), func(c canvas) {
		w, h := c.width(), c.height()
		shade := c.base
		shade.A = 175
		c.box(0, 0, w, h, 0, shade)
		zone := func(i, left, width int, title string, tone ink) {
			active := over == i
			pad := 6
			if !active {
				tone = c.sub
			}
			if active {
				c.box(left+pad, 8, width-2*pad, 2, 1, tone)
				c.box(left+pad, h-10, width-2*pad, 2, 1, tone)
				c.box(left+pad, 8, 2, h-16, 1, tone)
				c.box(left+width-pad-2, 8, 2, h-16, 1, tone)
			}
			y := h/2 - 46
			bw := min(269, width-26)
			x := left + (width-bw)/2
			c.outline(x, y, bw, 88, 9, blend(c.panel, tone, firstFloat(active, .2, .05)), tone)
			c.icon("files", x+16, y+17, 18, tone)
			c.strong(x+44, y+11, bw-51, 30, c.fg, title)
			c.small(x+16, y+43, bw-28, 28, c.fg, firstIf(active, "Release to compare", "Drop one file here"))
		}
		if side == filedrop.Split {
			zone(0, 0, w/2, "Baseline", c.accent)
			zone(1, w/2, w-w/2, "Comparison", c.up)
		} else {
			title := "Compare files"
			if side >= 0 {
				title = sideNames[side]
			}
			zone(side, 0, w, title, c.accent)
		}
		msg := "Two files together · First on the left, second on the right"
		tw, _ := c.measure(msg, 12, false, 0)
		c.box((w-tw)/2-13, h/2+56, tw+26, 31, 6, c.panel)
		c.small((w-tw)/2, h/2+56, tw+5, 31, c.fg, msg)
	})
}
