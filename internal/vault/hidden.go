package vault

import (
	"crypto/cipher"
	"crypto/subtle"
	"reflect"
	"runtime"
	"runtime/debug"
	"sync/atomic"
	"unsafe"

	"golang.org/x/crypto/argon2"
)

var degradedMemory atomic.Bool

// MemoryWarning records a failure for the rest of this process, including
// a failure on an earlier key whose page has already been wiped.
func MemoryWarning() string {
	if degradedMemory.Load() {
		return "The system could not fully protect key memory. Key material may reach swap or a crash dump. Check memory locking limits and disk encryption before handling sensitive credentials."
	}
	return ""
}

// hidden uses a dedicated page when possible and wipes it on release.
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

// apart runs fn on a stack of its own and wipes that afterwards. Go moves a stack
// that grows, and one that is mostly empty when it collects, and leaves the old
// one behind as it was. So this stack is made large first, and full enough.
func apart(fn func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		steady(fn)
	}()
	<-done
}

// steady has more than a quarter of the 256 KB on the stack that the two of them
// need, as Go halves one with less. What fn uses comes after that and is wiped.
//
//go:noinline
func steady(fn func()) {
	var b [80 << 10]byte
	wipeStack()
	fn()
	wipeStack()
	runtime.KeepAlive(&b)
}

// derive makes a key from a passphrase, apart: the hash has the passphrase on
// its stack, and Go keeps the stacks of what has ended as they were.
func derive(pass string, salt []byte, time, memory uint32, threads uint8) (key []byte) {
	apart(func() {
		p := []byte(pass)
		key = argon2.IDKey(p, salt, time, memory, threads, 32)
		clear(p)
	})
	return key
}

//go:noinline
func wipeStack() {
	var b [120 << 10]byte
	clear(b[:])
	runtime.KeepAlive(&b)
}

// Scrub wipes what freed objects have left in memory. Go does not do that when
// it frees something, only when it hands out the same place again. So this
// takes all free places and drops them. While other threads are busy, some free
// places belong to another processor and are out of reach. Most of them are not
// the second time. This lowers the odds and guarantees nothing.
func Scrub() {
	scrub()
	scrub()
}

func scrub() {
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
