//go:build linux && !android && cgo && !nox11

package main

/*
#cgo pkg-config: x11
#include <X11/Xlib.h>
#include <X11/Xatom.h>
#include <string.h>

static void setCaption(Display *display, Window window, int dark, unsigned long *icon, int n) {
    if (n > 0) {
        Atom prop = XInternAtom(display, "_NET_WM_ICON", False);
        XChangeProperty(display, window, prop, XA_CARDINAL, 32, PropModeReplace,
            (const unsigned char *)icon, n);
    }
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
	"bytes"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/image/draw"

	"github.com/argentumseven/gigaputty/internal/desktop"
)

// An unpacked portable app has no installed icon theme. Publish its
// bundled launcher PNG directly as EWMH ARGB pixels, with a size for the
// caption and one for the task switcher. Xlib uses longs for format 32.
var windowIcon = sync.OnceValue(func() []C.ulong {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return loadWindowIcon(filepath.Join(filepath.Dir(exe), "gigaputty.png"))
})

func loadWindowIcon(path string) []C.ulong {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 1024 || cfg.Height != 1024 {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	var icon []C.ulong
	for _, size := range []int{16, 32, 64, 128} {
		dst := image.NewNRGBA(image.Rect(0, 0, size, size))
		draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		icon = append(icon, C.ulong(size), C.ulong(size))
		for i := 0; i < len(dst.Pix); i += 4 {
			p := dst.Pix[i : i+4]
			icon = append(icon, C.ulong(p[3])<<24|C.ulong(p[0])<<16|C.ulong(p[1])<<8|C.ulong(p[2]))
		}
	}
	return icon
}

// X11 window managers can opt into the per-window theme hint. Wayland
// server decorations are controlled by the compositor.
func applyCaption(view app.ViewEvent, theme desktop.Caption) {
	if x, ok := view.(app.X11ViewEvent); ok && x.Display != nil && x.Window != 0 {
		var dark C.int
		if theme.Dark {
			dark = 1
		}
		icon := windowIcon()
		C.setCaption((*C.Display)(x.Display), C.Window(x.Window), dark, unsafe.SliceData(icon), C.int(len(icon)))
	}
}
