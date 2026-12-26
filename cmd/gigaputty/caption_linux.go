//go:build linux && !android && cgo && !nox11

package main

/*
#cgo pkg-config: x11
#include <X11/Xlib.h>
#include <string.h>

static void setVariant(Display *display, Window window, int dark) {
    Atom variant = XInternAtom(display, "_GTK_THEME_VARIANT", False);
    Atom utf8 = XInternAtom(display, "UTF8_STRING", False);
    const char *value = dark ? "dark" : "light";
    XChangeProperty(display, window, variant, utf8, 8, PropModeReplace,
        (const unsigned char *)value, strlen(value));
    XFlush(display);
}
*/
import "C"

import (
	"gioui.org/app"

	"github.com/argentumseven/gigaputty/internal/desktop"
)

// X11 window managers can opt into the per-window theme hint. Wayland
// server decorations are controlled by the compositor.
func applyCaption(view app.ViewEvent, theme desktop.Caption) {
	if x, ok := view.(app.X11ViewEvent); ok && x.Display != nil && x.Window != 0 {
		var dark C.int
		if theme.Dark {
			dark = 1
		}
		C.setVariant((*C.Display)(x.Display), C.Window(x.Window), dark)
	}
}
