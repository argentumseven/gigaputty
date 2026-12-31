//go:build linux && !android && cgo && !nox11

package main

/*
#cgo pkg-config: xcb
#include <stdlib.h>
#include <string.h>
#include <xcb/xcb.h>

static xcb_atom_t atom(xcb_connection_t *c, const char *name) {
 xcb_intern_atom_reply_t *r=xcb_intern_atom_reply(c,xcb_intern_atom(c,0,strlen(name),name),NULL);
 if (!r) return 0;
 xcb_atom_t id=r->atom;
 free(r);
 return id;
}
static xcb_window_t proxyWindow(xcb_connection_t *c,xcb_window_t win,xcb_atom_t proxy,xcb_atom_t aware) {
 xcb_window_t root=xcb_setup_roots_iterator(xcb_get_setup(c)).data->root;
 xcb_window_t id=xcb_generate_id(c);
 xcb_create_window(c,0,id,root,0,0,1,1,0,XCB_WINDOW_CLASS_INPUT_ONLY,XCB_COPY_FROM_PARENT,0,NULL);
 uint32_t version=5;
 xcb_window_t windows[]={id,win};
 for (int i=0;i<2;i++) {
  xcb_change_property(c,XCB_PROP_MODE_REPLACE,windows[i],proxy,XCB_ATOM_WINDOW,32,1,&id);
  xcb_change_property(c,XCB_PROP_MODE_REPLACE,windows[i],aware,XCB_ATOM_ATOM,32,1,&version);
 }
 xcb_flush(c);
 return id;
}
static void dropReply(xcb_connection_t *c, uint32_t src,uint32_t type,uint32_t win,uint32_t flags,uint32_t action,int finish) {
 xcb_client_message_event_t e={0};
 e.response_type=XCB_CLIENT_MESSAGE; e.format=32; e.window=src; e.type=type;
 e.data.data32[0]=win;
 e.data.data32[1]=flags;
 e.data.data32[finish?2:4]=action;
 xcb_send_event(c,0,src,XCB_EVENT_MASK_NO_EVENT,(const char*)&e);
 xcb_flush(c);
}
static int offersFiles(xcb_connection_t *c,xcb_window_t src,xcb_atom_t types,xcb_atom_t uri){
 xcb_get_property_reply_t *r=xcb_get_property_reply(c,xcb_get_property(c,0,src,types,XCB_ATOM_ATOM,0,256),NULL);
 if(!r)return 0;
 int ok=0;
 if(r->format==32 && r->type==XCB_ATOM_ATOM){
  uint32_t *a=xcb_get_property_value(r);
  for(uint32_t i=0;i<r->value_len;i++) if(a[i]==uri)ok=1;
 }
 free(r);
 return ok;
}
*/
import "C"

import (
	"image"
	"os"
	"time"
	"unsafe"

	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
	"golang.org/x/sys/unix"
)

func init() { x11Drop = attachX11 }

// An XdndProxy owns a separate connection so file drags cannot consume Gio
// events or get mistaken for a clipboard selection. Both windows advertise
// the same proxy, as required by the Xdnd protocol.
func attachX11(v app.X11ViewEvent, t *filedrop.Target) func() {
	c := C.xcb_connect(nil, nil)
	if c == nil {
		return nil
	}
	if C.xcb_connection_has_error(c) != 0 {
		C.xcb_disconnect(c)
		return nil
	}
	r, w, err := os.Pipe()
	if err != nil {
		C.xcb_disconnect(c)
		return nil
	}
	intern := func(name string) C.xcb_atom_t {
		s := C.CString(name)
		defer C.free(unsafe.Pointer(s))
		return C.atom(c, s)
	}
	win := C.xcb_window_t(v.Window)
	proxy, aware := intern("XdndProxy"), intern("XdndAware")
	enter, leave, pos, drop := intern("XdndEnter"), intern("XdndLeave"), intern("XdndPosition"), intern("XdndDrop")
	status, finished, action := intern("XdndStatus"), intern("XdndFinished"), intern("XdndActionCopy")
	types, uri, selection, prop := intern("XdndTypeList"), intern("text/uri-list"), intern("XdndSelection"), intern("_GIGAPUTTY_FILES")
	id := C.proxyWindow(c, win, proxy, aware)
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer r.Close()
		defer C.xcb_disconnect(c)
		defer t.Leave()
		fd := []unix.PollFd{{Fd: int32(C.xcb_get_file_descriptor(c)), Events: unix.POLLIN}, {Fd: int32(r.Fd()), Events: unix.POLLIN}}
		var src C.uint32_t
		var last image.Point
		var files, accepted bool
		var pending filedrop.Receive
		var deadline time.Time
		finish := func(good bool) {
			if src != 0 {
				if good {
					C.dropReply(c, src, finished, win, 1, action, 1)
				} else {
					C.dropReply(c, src, finished, win, 0, 0, 1)
				}
			}
			t.Leave()
			src, pending, files, accepted = 0, nil, false, false
		}
		handle := func(ev *C.xcb_generic_event_t) {
			defer C.free(unsafe.Pointer(ev))
			switch ev.response_type & 0x7f {
			case C.XCB_CLIENT_MESSAGE:
				m := (*C.xcb_client_message_event_t)(unsafe.Pointer(ev))
				if m.format != 32 || (m.window != win && m.window != id) {
					return
				}
				a := *(*[5]C.uint32_t)(unsafe.Pointer(&m.data))
				if m._type == enter {
					if pending != nil {
						finish(false)
					}
					t.Leave()
					src, files, accepted = a[0], false, false
					if src == 0 || a[1]>>24 < 3 {
						return
					}
					if a[1]&1 != 0 {
						files = C.offersFiles(c, src, types, uri) != 0
					} else {
						files = a[2] == uri || a[3] == uri || a[4] == uri
					}
					return
				}
				if src == 0 || src != a[0] || pending != nil {
					return
				}
				switch m._type {
				case leave:
					src = 0
					t.Leave()
				case pos:
					root := C.xcb_setup_roots_iterator(C.xcb_get_setup(c)).data.root
					cr := C.xcb_translate_coordinates_reply(c, C.xcb_translate_coordinates(c, root, win, C.int16_t(a[2]>>16), C.int16_t(a[2])), nil)
					accepted = false
					if cr != nil {
						last = image.Pt(int(cr.dst_x), int(cr.dst_y))
						accepted = files && cr.same_screen != 0 && t.Move(last)
						C.free(unsafe.Pointer(cr))
					}
					if accepted {
						C.dropReply(c, src, status, win, 3, action, 0)
					} else {
						t.Leave()
						C.dropReply(c, src, status, win, 2, 0, 0)
					}
				case drop:
					if accepted {
						pending = t.Take(last)
					}
					if pending == nil {
						finish(false)
						return
					}
					deadline = time.Now().Add(5 * time.Second)
					C.xcb_delete_property(c, id, prop)
					C.xcb_convert_selection(c, id, selection, uri, prop, a[2])
					C.xcb_flush(c)
				}
			case C.XCB_SELECTION_NOTIFY:
				e := (*C.xcb_selection_notify_event_t)(unsafe.Pointer(ev))
				if pending == nil || e.requestor != id || e.selection != selection || e.target != uri {
					return
				}
				var paths []string
				err := filedrop.ErrLocal
				if e.property == prop {
					data := C.xcb_get_property_reply(c, C.xcb_get_property(c, 1, id, prop, uri, 0, filedrop.MaxPayload/4), nil)
					if data != nil {
						if data._type == uri && data.format == 8 && data.bytes_after == 0 {
							paths, err = filedrop.URIs(C.GoBytes(C.xcb_get_property_value(data), C.xcb_get_property_value_length(data)))
						}
						C.free(unsafe.Pointer(data))
					}
				}
				pending(paths, err)
				finish(err == nil)
			}
		}
		for C.xcb_connection_has_error(c) == 0 {
			timeout := -1
			if pending != nil {
				timeout = int(time.Until(deadline).Milliseconds())
				if timeout <= 0 {
					pending(nil, filedrop.ErrLocal)
					finish(false)
					continue
				}
			}
			if ev := C.xcb_poll_for_event(c); ev != nil {
				handle(ev)
				continue
			}
			_, err := unix.Poll(fd, timeout)
			if err == unix.EINTR {
				continue
			}
			if err != nil || fd[1].Revents != 0 || fd[0].Revents&(unix.POLLHUP|unix.POLLERR) != 0 {
				return
			}
		}
	}()
	return func() { w.Close(); <-done }
}
