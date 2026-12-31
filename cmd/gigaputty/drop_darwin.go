//go:build darwin && !ios && cgo

package main

/*
#cgo CFLAGS: -fobjc-arc -x objective-c
#cgo LDFLAGS: -framework AppKit
#include <stdint.h>
void registerFileDrops(uintptr_t, uintptr_t);
void unregisterFileDrops(uintptr_t);
*/
import "C"

import (
	"image"
	"runtime/cgo"

	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
)

func attachDrops(view app.ViewEvent, t *filedrop.Target) func() {
	v, ok := view.(app.AppKitViewEvent)
	if !ok || v.View == 0 {
		return nil
	}
	h := cgo.NewHandle(t)
	C.registerFileDrops(C.uintptr_t(v.View), C.uintptr_t(h))
	return func() {
		C.unregisterFileDrops(C.uintptr_t(v.View))
		h.Delete()
	}
}

//export finderDrag
func finderDrag(token C.uintptr_t, x, y, count C.int, a, b *C.char) C.int {
	if token == 0 {
		return 0
	}
	t := cgo.Handle(token).Value().(*filedrop.Target)
	p := image.Pt(int(x), int(y))
	switch count {
	case -2:
		t.Leave()
		return 0
	case -1:
		if t.Move(p) {
			return 1
		}
		return 0
	}
	send := t.Take(p)
	if send == nil {
		return 0
	}
	if count < 1 || count > 2 {
		send(nil, filedrop.ErrCount)
		return 0
	}
	paths := []string{C.GoString(a)}
	if count == 2 {
		paths = append(paths, C.GoString(b))
	}
	err := filedrop.Validate(paths)
	send(paths, err)
	if err != nil {
		return 0
	}
	return 1
}
