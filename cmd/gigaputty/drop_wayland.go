//go:build linux && !android && cgo && !nowayland

package main

/*
#cgo pkg-config: wayland-client
#include <stdint.h>
#include <stdlib.h>
#include <wayland-client.h>
struct drop_watch;
struct drop_watch *watch_drops(struct wl_display *, struct wl_surface *, uintptr_t);
void stop_drops(struct drop_watch *);
static void read_offer(struct wl_data_offer *offer, int fd) {
	wl_data_offer_receive(offer, "text/uri-list", fd);
}
*/
import "C"

import (
	"context"
	"image"
	"io"
	"os"
	"runtime/cgo"
	"sync"
	"time"
	"unsafe"

	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
)

func init() { waylandDrop = attachWayland }

type waylandReceiver struct {
	target  *filedrop.Target
	display *C.struct_wl_display
	ctx     context.Context
	reads   sync.WaitGroup
	ready   chan func()
}

func attachWayland(v app.WaylandViewEvent, t *filedrop.Target) func() {
	ctx, cancel := context.WithCancel(context.Background())
	d := &waylandReceiver{target: t, display: (*C.struct_wl_display)(v.Display), ctx: ctx, ready: make(chan func(), 4)}
	h := cgo.NewHandle(d)
	w := C.watch_drops(d.display, (*C.struct_wl_surface)(v.Surface), C.uintptr_t(h))
	if w == nil {
		cancel()
		h.Delete()
		return nil
	}
	// Wayland callbacks and the display are owned by the event loop. An
	// invalid view may be delivered after Gio disconnected the display.
	t.Frame = func() {
		for {
			select {
			case finish := <-d.ready:
				finish()
			default:
				return
			}
		}
	}
	return func() {
		cancel()
		d.reads.Wait()
		if t.Closing {
			t.Frame()
			C.stop_drops(w)
		} else {
			C.free(unsafe.Pointer(w))
		}
		h.Delete()
	}
}

//export waylandFileMotion
func waylandFileMotion(token C.uintptr_t, x, y C.int, offer *C.struct_wl_data_offer) C.int {
	d := cgo.Handle(token).Value().(*waylandReceiver)
	t := d.target
	p := t.SurfacePoint(image.Pt(int(x), int(y)))
	if offer == nil {
		if t.Move(p) {
			return 1
		}
		return 0
	}
	send := t.Take(p)
	if send == nil {
		return 0
	}
	r, w, err := os.Pipe()
	if err != nil {
		send(nil, err)
		return 0
	}
	C.read_offer(offer, C.int(w.Fd()))
	w.Close()
	// Let the source service the request without blocking Gio's event loop.
	d.reads.Add(1)
	go func() {
		defer d.reads.Done()
		defer r.Close()
		stop := context.AfterFunc(d.ctx, func() { r.Close() })
		defer stop()
		// A source may stop writing as soon as it receives finish. Keep the
		// offer alive until the pipe drains, including across a device leave.
		valid := false
		defer func() {
			select {
			case d.ready <- func() {
				if valid {
					C.wl_data_offer_finish(offer)
				}
				C.wl_data_offer_destroy(offer)
				C.wl_display_flush(d.display)
			}:
				t.Wake()
			case <-d.ctx.Done():
			}
		}()
		if err := r.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			send(nil, err)
			return
		}
		data, err := io.ReadAll(io.LimitReader(r, filedrop.MaxPayload+1))
		if err != nil {
			send(nil, filedrop.ErrLocal)
			return
		}
		paths, err := filedrop.URIs(data)
		valid = err == nil
		send(paths, err)
	}()
	return 1
}

//export waylandFileLeave
func waylandFileLeave(token C.uintptr_t) {
	cgo.Handle(token).Value().(*waylandReceiver).target.Leave()
}
