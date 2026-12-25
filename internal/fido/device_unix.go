//go:build cgo && !windows

package fido

/*
#cgo linux LDFLAGS: -ldl
#include <dlfcn.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// The parts of libfido2 that are used, all there since version 1.5. The library
// is loaded when it is needed, so the program starts without it.
#define FUNCTIONS(X) \
	X(void, fido_init, (int a), (a)) \
	X(void *, fido_dev_info_new, (size_t a), (a)) \
	X(int, fido_dev_info_manifest, (void *a, size_t b, size_t *c), (a, b, c)) \
	X(const void *, fido_dev_info_ptr, (const void *a, size_t b), (a, b)) \
	X(const char *, fido_dev_info_path, (const void *a), (a)) \
	X(void, fido_dev_info_free, (void **a, size_t b), (a, b)) \
	X(void *, fido_dev_new, (void), ()) \
	X(int, fido_dev_open, (void *a, const char *b), (a, b)) \
	X(int, fido_dev_close, (void *a), (a)) \
	X(void, fido_dev_free, (void **a), (a)) \
	X(int, fido_dev_cancel, (void *a), (a)) \
	X(bool, fido_dev_is_fido2, (const void *a), (a)) \
	X(bool, fido_dev_supports_cred_prot, (const void *a), (a)) \
	X(int, fido_dev_get_touch_begin, (void *a), (a)) \
	X(int, fido_dev_get_touch_status, (void *a, int *b, int c), (a, b, c)) \
	X(int, fido_dev_get_retry_count, (void *a, int *b), (a, b)) \
	X(int, fido_dev_get_cbor_info, (void *a, void *b), (a, b)) \
	X(void *, fido_cbor_info_new, (void), ()) \
	X(void, fido_cbor_info_free, (void **a), (a)) \
	X(char **, fido_cbor_info_options_name_ptr, (const void *a), (a)) \
	X(const bool *, fido_cbor_info_options_value_ptr, (const void *a), (a)) \
	X(size_t, fido_cbor_info_options_len, (const void *a), (a)) \
	X(int, fido_dev_get_assert, (void *a, void *b, const char *c), (a, b, c)) \
	X(void *, fido_assert_new, (void), ()) \
	X(void, fido_assert_free, (void **a), (a)) \
	X(int, fido_assert_set_clientdata_hash, (void *a, const unsigned char *b, size_t c), (a, b, c)) \
	X(int, fido_assert_set_rp, (void *a, const char *b), (a, b)) \
	X(int, fido_assert_allow_cred, (void *a, const unsigned char *b, size_t c), (a, b, c)) \
	X(int, fido_assert_set_up, (void *a, int b), (a, b)) \
	X(int, fido_assert_set_uv, (void *a, int b), (a, b)) \
	X(size_t, fido_assert_count, (const void *a), (a)) \
	X(uint8_t, fido_assert_flags, (const void *a, size_t b), (a, b)) \
	X(uint32_t, fido_assert_sigcount, (const void *a, size_t b), (a, b)) \
	X(const unsigned char *, fido_assert_sig_ptr, (const void *a, size_t b), (a, b)) \
	X(size_t, fido_assert_sig_len, (const void *a, size_t b), (a, b)) \
	X(int, fido_dev_make_cred, (void *a, void *b, const char *c), (a, b, c)) \
	X(void *, fido_cred_new, (void), ()) \
	X(void, fido_cred_free, (void **a), (a)) \
	X(int, fido_cred_set_type, (void *a, int b), (a, b)) \
	X(int, fido_cred_set_clientdata_hash, (void *a, const unsigned char *b, size_t c), (a, b, c)) \
	X(int, fido_cred_set_rp, (void *a, const char *b, const char *c), (a, b, c)) \
	X(int, fido_cred_set_user, (void *a, const unsigned char *b, size_t c, const char *d, const char *e, const char *f), (a, b, c, d, e, f)) \
	X(int, fido_cred_set_uv, (void *a, int b), (a, b)) \
	X(int, fido_cred_set_prot, (void *a, int b), (a, b)) \
	X(int, fido_cred_verify, (const void *a), (a)) \
	X(int, fido_cred_verify_self, (const void *a), (a)) \
	X(const unsigned char *, fido_cred_x5c_ptr, (const void *a), (a)) \
	X(const unsigned char *, fido_cred_pubkey_ptr, (const void *a), (a)) \
	X(size_t, fido_cred_pubkey_len, (const void *a), (a)) \
	X(const unsigned char *, fido_cred_id_ptr, (const void *a), (a)) \
	X(size_t, fido_cred_id_len, (const void *a), (a)) \
	X(const char *, fido_strerr, (int a), (a))

#define DECLARE(type, name, args, call) \
	static type (*p_##name) args; \
	static type gp_##name args { return p_##name call; }
FUNCTIONS(DECLARE)

// Newer versions let a device be asked for a limited time only.
static int (*p_fido_dev_set_timeout)(void *, int);
static void gp_timeout(void *dev, int ms) {
	if (p_fido_dev_set_timeout != NULL)
		p_fido_dev_set_timeout(dev, ms);
}

// gp_load returns NULL, or what went wrong.
static const char *gp_load(const char *path) {
	void *lib = dlopen(path, RTLD_NOW | RTLD_LOCAL);
	if (lib == NULL)
		return dlerror();
#define LOAD(type, name, args, call) \
	if ((*(void **)&p_##name = dlsym(lib, #name)) == NULL) \
		return "-" #name;
	FUNCTIONS(LOAD)
	*(void **)&p_fido_dev_set_timeout = dlsym(lib, "fido_dev_set_timeout");
	return NULL;
}

static void gp_wipe(char *s) {
	volatile char *p = s;
	while (*p)
		*p++ = 0;
	free(s);
}
*/
import "C"

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

// Where the library is. Only names that the system resolves itself, and the
// places of the usual package managers of macOS.
var names = map[string][]string{
	"linux":  {"libfido2.so.1"},
	"darwin": {"/opt/homebrew/lib/libfido2.1.dylib", "/usr/local/lib/libfido2.1.dylib", "/opt/local/lib/libfido2.1.dylib"},
}[runtime.GOOS]

var load = sync.OnceValue(func() error {
	runtime.LockOSThread() // for dlerror
	defer runtime.UnlockOSThread()
	for _, n := range names {
		c := C.CString(n)
		msg := C.gp_load(c)
		C.free(unsafe.Pointer(c))
		if msg == nil {
			return nil
		}
		if strings.HasPrefix(C.GoString(msg), "-") {
			return errors.New("the library libfido2 of this computer is too old for security keys")
		}
	}
	how := "sudo apt install libfido2-1, or libfido2 with dnf"
	if runtime.GOOS == "darwin" {
		how = "brew install libfido2"
	}
	return fmt.Errorf("security keys need the library libfido2: %s", how)
})

const (
	most = 16 // devices

	omit = 0 // options are left out, false or true
	no   = 1
	yes  = 2

	errUnsupportedAlgorithm = 0x26
	errOperationDenied      = 0x27
	errKeepaliveCancel      = 0x2d
	errNoCredentials        = 0x2e
	errUserActionTimeout    = 0x2f
	errPINInvalid           = 0x31
	errPINBlocked           = 0x32
	errPINAuthInvalid       = 0x33
	errPINAuthBlocked       = 0x34
	errPINNotSet            = 0x35
	errPINRequired          = 0x36
	errActionTimeout        = 0x3a
	errUVBlocked            = 0x3c
	errUVInvalid            = 0x3f
	errTX                   = -1
	errRX                   = -2
	errInvalidArgument      = -7
	errPresence             = -8
)

func problem(r C.int) error {
	switch r {
	case errUnsupportedAlgorithm:
		return ErrKind
	case errOperationDenied:
		return ErrDeclined
	case errKeepaliveCancel, errUserActionTimeout, errActionTimeout:
		return ErrTouch
	case errNoCredentials:
		return ErrOther
	case errPINBlocked:
		return ErrBlocked
	case errPINAuthBlocked:
		return ErrLocked
	case errPINNotSet:
		return ErrNoPIN
	case errTX, errRX:
		return errors.New("the security key does not answer, or was taken out")
	}
	return fmt.Errorf("the security key says %s", strings.ToLower(strings.TrimPrefix(C.GoString(C.gp_fido_strerr(r)), "FIDO_ERR_")))
}

func ok(r C.int) error {
	if r != 0 {
		return problem(r)
	}
	return nil
}

func ptr(b []byte) *C.uchar {
	if len(b) == 0 {
		return nil
	}
	return (*C.uchar)(unsafe.Pointer(&b[0]))
}

// bytesOf copies what the library owns.
func bytesOf(p *C.uchar, n C.size_t) []byte {
	if p == nil {
		return nil
	}
	return C.GoBytes(unsafe.Pointer(p), C.int(n))
}

type device struct {
	mu   sync.Mutex // cancel comes from another thread
	dev  unsafe.Pointer
	opts map[string]bool
}

func open(path string) (*device, error) {
	d := &device{dev: C.gp_fido_dev_new()}
	if d.dev == nil {
		return nil, errors.New("out of memory")
	}
	c := C.CString(path)
	defer C.free(unsafe.Pointer(c))
	if r := C.gp_fido_dev_open(d.dev, c); r != 0 {
		C.gp_fido_dev_free(&d.dev)
		return nil, problem(r)
	}
	// Devices give up after half a minute themselves. Old ones never do.
	C.gp_timeout(d.dev, 60000)
	d.opts = map[string]bool{}
	if !C.gp_fido_dev_is_fido2(d.dev) {
		return d, nil
	}
	info := C.gp_fido_cbor_info_new()
	if info == nil {
		return d, nil
	}
	defer C.gp_fido_cbor_info_free(&info)
	if C.gp_fido_dev_get_cbor_info(d.dev, info) == 0 {
		if n := int(C.gp_fido_cbor_info_options_len(info)); n > 0 {
			names, values := unsafe.Slice(C.gp_fido_cbor_info_options_name_ptr(info), n), unsafe.Slice(C.gp_fido_cbor_info_options_value_ptr(info), n)
			for i := range names {
				d.opts[C.GoString(names[i])] = bool(values[i])
			}
		}
	}
	return d, nil
}

func (d *device) cancel() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dev != nil {
		C.gp_fido_dev_cancel(d.dev)
	}
}

func (d *device) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dev != nil {
		C.gp_fido_dev_close(d.dev)
		C.gp_fido_dev_free(&d.dev)
		d.dev = nil
	}
}

// openAll opens every security key that is plugged in.
func openAll() ([]*device, error) {
	list := C.gp_fido_dev_info_new(most)
	if list == nil {
		return nil, errors.New("out of memory")
	}
	defer C.gp_fido_dev_info_free(&list, most)
	var n C.size_t
	if err := ok(C.gp_fido_dev_info_manifest(list, most, &n)); err != nil {
		return nil, err
	}
	var out []*device
	for i := C.size_t(0); i < n; i++ {
		if d, err := open(C.GoString(C.gp_fido_dev_info_path(C.gp_fido_dev_info_ptr(list, i)))); err == nil {
			out = append(out, d)
		}
	}
	if len(out) == 0 && n > 0 {
		if runtime.GOOS == "linux" {
			return nil, errors.New("this user may not use the security key that is plugged in, or another program is using it. The rules for that come with libfido2, take the key out and put it back in after they are installed")
		}
		return nil, errors.New("the security key that is plugged in cannot be opened, another program may be using it")
	}
	if len(out) == 0 {
		return nil, ErrMissing
	}
	return out, nil
}

// find waits for a security key and settles which one it is.
func find(ctx context.Context, h Hands, patience time.Duration, k *Key) (*device, error) {
	end := time.Now().Add(patience)
	list, err := openAll()
	for errors.Is(err, ErrMissing) && time.Now().Before(end) {
		h.Hint("Plug in your security key")
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
		list, err = openAll()
	}
	if err != nil {
		return nil, err
	}
	var chosen *device
	defer func() {
		for _, d := range list {
			if d != chosen {
				d.close()
			}
		}
	}()
	if len(list) == 1 {
		chosen = list[0]
		return chosen, nil
	}
	// A device tells without a touch whether it holds a key, unless the key
	// wants a PIN.
	if k != nil && !k.PIN {
		for _, d := range list {
			if d.holds(k) {
				chosen = d
				return chosen, nil
			}
		}
		return nil, ErrOther
	}
	h.Hint("Touch the security key to use, there are several")
	if chosen, err = touched(ctx, list); err != nil {
		return nil, err
	}
	return chosen, nil
}

// touched makes all devices blink and returns the one that is touched.
func touched(ctx context.Context, list []*device) (*device, error) {
	var on []*device
	for _, d := range list {
		if C.gp_fido_dev_get_touch_begin(d.dev) == 0 {
			on = append(on, d)
		}
	}
	for end := time.Now().Add(30 * time.Second); len(on) > 0 && time.Now().Before(end) && ctx.Err() == nil; {
		for i := 0; i < len(on); i++ {
			var is C.int
			if C.gp_fido_dev_get_touch_status(on[i].dev, &is, 50) != 0 {
				on = append(on[:i], on[i+1:]...)
				i--
			} else if is != 0 {
				for _, d := range on {
					if d != on[i] {
						d.cancel()
					}
				}
				return on[i], nil
			}
		}
	}
	for _, d := range on {
		d.cancel()
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, ErrTouch
}

// assertion prepares what the device signs.
func assertion(k *Key, hash []byte, touch C.int) (unsafe.Pointer, error) {
	a := C.gp_fido_assert_new()
	if a == nil {
		return nil, errors.New("out of memory")
	}
	rp := C.CString(k.Application)
	defer C.free(unsafe.Pointer(rp))
	for _, r := range []C.int{
		C.gp_fido_assert_set_clientdata_hash(a, ptr(hash), C.size_t(len(hash))),
		C.gp_fido_assert_set_rp(a, rp),
		C.gp_fido_assert_allow_cred(a, ptr(k.Handle), C.size_t(len(k.Handle))),
		C.gp_fido_assert_set_up(a, touch),
	} {
		if r != 0 {
			C.gp_fido_assert_free(&a)
			return nil, problem(r)
		}
	}
	return a, nil
}

func (d *device) holds(k *Key) bool {
	a, err := assertion(k, make([]byte, 32), no) // a signature of no use
	if err != nil {
		return false
	}
	defer C.gp_fido_assert_free(&a)
	r := C.gp_fido_dev_get_assert(d.dev, a, nil)
	return r == 0 || r == errPresence
}

// unlock runs do with the PIN of the device when it is needed. A device that
// reads fingers is asked without one first.
func (d *device) unlock(ctx context.Context, h Hands, need bool, hint string, finger func(bool) error, do func(pin *C.char) C.int) error {
	run := func(pin *C.char, hint string) C.int {
		if ctx.Err() != nil {
			return errKeepaliveCancel
		}
		if hint != "" {
			h.Hint(hint)
		}
		stop := make(chan struct{})
		var over sync.WaitGroup
		over.Go(func() {
			select {
			case <-stop:
				return
			case <-ctx.Done():
			}
			for { // the request may only be on its way
				d.cancel()
				select {
				case <-stop:
					return
				case <-time.After(200 * time.Millisecond):
				}
			}
		})
		r := do(pin)
		close(stop)
		over.Wait()
		return r
	}
	r := C.int(errPINRequired)
	switch {
	case need && d.opts["uv"]:
		if err := finger(true); err != nil {
			return err
		}
		r = run(nil, "Touch the sensor of your security key with your finger")
		if err := finger(false); err != nil {
			return err
		}
		if r == errUVBlocked || r == errUVInvalid || r == errOperationDenied {
			r = errPINRequired
		}
	case !need:
		r = run(nil, hint)
	}
	if r == errPINRequired {
		if !d.opts["clientPin"] {
			return ErrNoPIN
		}
		for wrong := false; ; wrong = true {
			left := C.int(-1)
			if C.gp_fido_dev_get_retry_count(d.dev, &left) != 0 {
				left = -1
			}
			if left == 0 {
				return ErrBlocked
			}
			text, err := h.PIN(ctx, wrong, int(left))
			if err != nil {
				return err
			}
			if len(text) < 4 || len(text) > 63 || strings.ContainsRune(text, 0) {
				continue // no PIN is like that, and a try would count
			}
			pin := C.CString(text)
			r = run(pin, hint)
			C.gp_wipe(pin)
			if r != errPINInvalid && r != errPINAuthInvalid {
				break
			}
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return ok(r)
}

// thread starts using the library, whose settings belong to a thread.
func thread() (func(), error) {
	if err := load(); err != nil {
		return nil, err
	}
	runtime.LockOSThread()
	C.gp_fido_init(0)
	return runtime.UnlockOSThread, nil
}

const touchHint = "Touch your security key"

func sign(ctx context.Context, h Hands, k Key, message []byte, patience time.Duration) (*Signature, error) {
	leave, err := thread()
	if err != nil {
		return nil, err
	}
	defer leave()
	d, err := find(ctx, h, patience, &k)
	if err != nil {
		return nil, err
	}
	defer d.close()
	hash, touch, hint := sha256.Sum256(message), C.int(no), ""
	if k.Touch {
		touch, hint = yes, touchHint
	}
	a, err := assertion(&k, hash[:], touch)
	if err != nil {
		return nil, err
	}
	defer C.gp_fido_assert_free(&a)
	err = d.unlock(ctx, h, k.PIN, hint, func(on bool) error { return ok(C.gp_fido_assert_set_uv(a, option(on))) }, func(pin *C.char) C.int {
		return C.gp_fido_dev_get_assert(d.dev, a, pin)
	})
	if err != nil {
		return nil, err
	}
	if C.gp_fido_assert_count(a) != 1 {
		return nil, ErrOther
	}
	return &Signature{
		Flags: byte(C.gp_fido_assert_flags(a, 0)), Counter: uint32(C.gp_fido_assert_sigcount(a, 0)),
		Raw: bytesOf(C.gp_fido_assert_sig_ptr(a, 0), C.gp_fido_assert_sig_len(a, 0)),
	}, nil
}

func option(on bool) C.int {
	if on {
		return yes
	}
	return omit
}

func create(ctx context.Context, h Hands, application string, algorithm int, pin bool) (*Credential, error) {
	leave, err := thread()
	if err != nil {
		return nil, err
	}
	defer leave()
	d, err := find(ctx, h, 30*time.Second, nil)
	if err != nil {
		return nil, err
	}
	defer d.close()
	if pin && !bool(C.gp_fido_dev_supports_cred_prot(d.dev)) {
		return nil, ErrOld
	}
	c := C.gp_fido_cred_new()
	if c == nil {
		return nil, errors.New("out of memory")
	}
	defer C.gp_fido_cred_free(&c)
	hash := make([]byte, 32)
	random(hash)
	rp, name := C.CString(application), C.CString("openssh")
	defer C.free(unsafe.Pointer(rp))
	defer C.free(unsafe.Pointer(name))
	steps := []C.int{
		C.gp_fido_cred_set_type(c, C.int(algorithm)),
		C.gp_fido_cred_set_clientdata_hash(c, ptr(hash), C.size_t(len(hash))),
		C.gp_fido_cred_set_user(c, ptr(make([]byte, 32)), 32, name, name, nil),
		C.gp_fido_cred_set_rp(c, rp, nil),
	}
	if pin {
		steps = append(steps, C.gp_fido_cred_set_prot(c, 3)) // the device insists on the PIN itself
	}
	for _, r := range steps {
		if r != 0 {
			return nil, problem(r)
		}
	}
	err = d.unlock(ctx, h, pin, touchHint, func(on bool) error { return ok(C.gp_fido_cred_set_uv(c, option(on))) }, func(p *C.char) C.int {
		r := C.gp_fido_dev_make_cred(d.dev, c, p)
		if r == errInvalidArgument && algorithm == EdDSA { // what the library says for U2F
			r = errUnsupportedAlgorithm
		}
		return r
	})
	if err != nil {
		return nil, err
	}
	// The device proves that the key is its own.
	if C.gp_fido_cred_x5c_ptr(c) != nil {
		err = ok(C.gp_fido_cred_verify(c))
	} else {
		err = ok(C.gp_fido_cred_verify_self(c))
	}
	if err != nil {
		return nil, err
	}
	out := &Credential{Public: bytesOf(C.gp_fido_cred_pubkey_ptr(c), C.gp_fido_cred_pubkey_len(c)), Handle: bytesOf(C.gp_fido_cred_id_ptr(c), C.gp_fido_cred_id_len(c))}
	if algorithm == ES256 {
		out.Public = append([]byte{4}, out.Public...)
	}
	return out, nil
}
