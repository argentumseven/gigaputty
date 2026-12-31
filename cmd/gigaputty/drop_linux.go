//go:build linux && !android && cgo

package main

import (
	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
)

var (
	x11Drop     func(app.X11ViewEvent, *filedrop.Target) func()
	waylandDrop func(app.WaylandViewEvent, *filedrop.Target) func()
)

func attachDrops(view app.ViewEvent, t *filedrop.Target) func() {
	switch v := view.(type) {
	case app.X11ViewEvent:
		if x11Drop != nil {
			return x11Drop(v, t)
		}
	case app.WaylandViewEvent:
		if waylandDrop != nil {
			return waylandDrop(v, t)
		}
	}
	return nil
}
