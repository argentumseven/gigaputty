package vault

import (
	"crypto/cipher"
	"crypto/subtle"
	"reflect"
	"runtime"
	"runtime/debug"
	"unsafe"
)

// hidden is a key outside of the memory that Go manages: it is never moved or
// copied there, not swapped to disk, not part of a crash dump, and wiped when
// it is not needed any more.
type hidden struct {
	page []byte
	drop func()
	n    int
}

// hide moves a key and wipes where it was.
func hide(key []byte) *hidden {
	h := &hidden{n: len(key)}
	h.page, h.drop = getPage()
	copy(h.page, key)
	clear(key)
	return h
}

func (h *hidden) bytes() []byte { return h.page[:h.n:h.n] }

func (h *hidden) free() {
	if h != nil && h.page != nil {
		clear(h.page)
		h.drop()
		h.page = nil
	}
}

// wipeCipher wipes the copy of the key that a cipher keeps. The cipher has no
// way to do that, so this looks where it is and touches only that.
func wipeCipher(c cipher.AEAD, key []byte) {
	t := reflect.TypeOf(c)
	if t.Kind() != reflect.Pointer || t.Elem().Size() < uintptr(len(key)) {
		return
	}
	b := unsafe.Slice((*byte)(reflect.ValueOf(c).UnsafePointer()), len(key))
	if subtle.ConstantTimeCompare(b, key) == 1 {
		clear(b)
	}
}

// apart runs fn on a stack of its own and wipes that afterwards. The stack is
// made large first: Go moves one that grows and leaves the old one behind as
// it was. One that shrinks was large enough to be given back by Scrub.
func apart(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		wipeStack()
		fn()
		wipeStack()
	}()
	<-done
}

//go:noinline
func wipeStack() {
	var b [120 << 10]byte
	clear(b[:])
	runtime.KeepAlive(&b)
}

// Scrub wipes what freed objects have left in memory. Go does not do that when
// it frees something, only when it hands out the same place again. So this
// takes all free places and drops them.
func Scrub() {
	debug.FreeOSMemory() // collects, and gives large blocks back to the system
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	free := min(m.HeapInuse-min(m.HeapAlloc, m.HeapInuse), 8<<20)
	for _, c := range m.BySize {
		if c.Size == 0 || c.Size > 1024 {
			continue
		}
		taken := make([][]byte, free/uint64(c.Size)+1)
		for i := range taken {
			taken[i] = make([]byte, c.Size)
		}
		runtime.KeepAlive(taken)
	}
}
