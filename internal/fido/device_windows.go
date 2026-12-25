package fido

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The structures of webauthn.h, in the versions that the first release of the
// library knows. Newer releases read the older versions.
type (
	entity struct { // WEBAUTHN_RP_ENTITY_INFORMATION
		version        uint32
		id, name, icon *uint16
	}
	account struct { // WEBAUTHN_USER_ENTITY_INFORMATION
		version             uint32
		size                uint32
		id                  *byte
		name, icon, display *uint16
	}
	clientData struct { // WEBAUTHN_CLIENT_DATA
		version uint32
		size    uint32
		data    *byte
		hash    *uint16
	}
	parameter struct { // WEBAUTHN_COSE_CREDENTIAL_PARAMETER
		version   uint32
		kind      *uint16
		algorithm int32
	}
	parameters struct { // WEBAUTHN_COSE_CREDENTIAL_PARAMETERS
		n    uint32
		list *parameter
	}
	credential struct { // WEBAUTHN_CREDENTIAL
		version uint32
		size    uint32
		id      *byte
		kind    *uint16
	}
	credentials struct { // WEBAUTHN_CREDENTIALS
		n    uint32
		list *credential
	}
	extension struct { // WEBAUTHN_EXTENSION
		id   *uint16
		size uint32
		data unsafe.Pointer
	}
	extensions struct { // WEBAUTHN_EXTENSIONS
		n    uint32
		list *extension
	}
	protection struct { // WEBAUTHN_CRED_PROTECT_EXTENSION_IN
		policy  uint32
		require int32
	}
	makeOptions struct { // WEBAUTHN_AUTHENTICATOR_MAKE_CREDENTIAL_OPTIONS, version 3
		version      uint32
		timeout      uint32
		exclude      credentials
		extensions   extensions
		attachment   uint32
		resident     int32
		verification uint32
		attestation  uint32
		flags        uint32
		cancel       *windows.GUID
		excludeList  unsafe.Pointer
	}
	assertOptions struct { // WEBAUTHN_AUTHENTICATOR_GET_ASSERTION_OPTIONS, version 4
		version      uint32
		timeout      uint32
		allow        credentials
		extensions   extensions
		attachment   uint32
		verification uint32
		flags        uint32
		u2fAppID     *uint16
		u2fUsed      *int32
		cancel       *windows.GUID
		allowList    unsafe.Pointer
	}
	attestation struct { // the start of WEBAUTHN_CREDENTIAL_ATTESTATION
		version    uint32
		format     *uint16
		authSize   uint32
		auth       *byte
		size       uint32
		data       *byte
		decodeType uint32
		decoded    unsafe.Pointer
		objectSize uint32
		object     *byte
		idSize     uint32
		id         *byte
	}
	answer struct { // the start of WEBAUTHN_ASSERTION
		version   uint32
		authSize  uint32
		auth      *byte
		signSize  uint32
		signature *byte
	}
)

const (
	anyDevice     = 0
	crossPlatform = 2 // not the one built into the computer

	verifyRequired    = 1
	verifyDiscouraged = 3

	attestNone = 1

	nteNotFound       = 0x80090011
	nteInvalid        = 0x80090027
	nteNotSupported   = 0x80090029
	nteDeviceNotFound = 0x80090035
	nteCanceled       = 0x80090036
	errnoCanceled     = 0x800704C7
	errnoTimeout      = 0x800705B4
)

type library interface {
	NewProc(name string) *windows.LazyProc
	Load() error
}

// webauthn comes from the folder of the system only.
var webauthn library = windows.NewLazySystemDLL("webauthn.dll")

func load() error {
	if webauthn.Load() != nil || webauthn.NewProc("WebAuthNGetApiVersionNumber").Find() != nil {
		return errors.New("this version of Windows cannot use security keys in programs, Windows 10 of 2019 can")
	}
	return nil
}

func problem(hr uintptr) error {
	switch uint32(hr) {
	case nteNotFound, nteDeviceNotFound:
		return ErrOther
	case nteCanceled, errnoCanceled:
		return ErrDeclined
	case errnoTimeout:
		return ErrTouch
	case nteNotSupported:
		return ErrKind
	}
	return fmt.Errorf("Windows could not use the security key, error %#08x", uint32(hr))
}

// There can only be so many callbacks, so this is made once. It returns the
// first window of this program that can be seen.
var ours = sync.OnceValue(func() uintptr {
	me := uint32(os.Getpid())
	return windows.NewCallback(func(w windows.HWND, found *windows.HWND) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(w, &pid)
		if pid == me && windows.IsWindowVisible(w) {
			*found = w
			return 0
		}
		return 1
	})
})

// window finds the window that Windows shows its own above.
func window() uintptr {
	var found windows.HWND
	windows.EnumWindows(ours(), unsafe.Pointer(&found))
	if found == 0 {
		found = windows.GetForegroundWindow()
	}
	if found == 0 {
		found = windows.GetDesktopWindow()
	}
	return uintptr(found)
}

func wide(s string) *uint16 {
	p, _ := windows.UTF16PtrFromString(s) // only used for names from here
	return p
}

func first(b []byte) *byte {
	if len(b) == 0 {
		return nil
	}
	return &b[0]
}

func bytesOf(p *byte, n uint32) []byte {
	if p == nil || n == 0 || n > 1<<20 {
		return nil
	}
	return append([]byte(nil), unsafe.Slice(p, n)...)
}

// request runs a call that shows windows of Windows, and closes them when ctx
// ends.
func request(ctx context.Context, call func(id *windows.GUID) uintptr) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var id windows.GUID
	if hr, _, _ := webauthn.NewProc("WebAuthNGetCancellationId").Call(uintptr(unsafe.Pointer(&id))); int32(hr) < 0 {
		return problem(hr)
	}
	stop, over := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(over)
		select {
		case <-stop:
			return
		case <-ctx.Done():
		}
		for { // the request may only be on its way
			webauthn.NewProc("WebAuthNCancelCurrentOperation").Call(uintptr(unsafe.Pointer(&id)))
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
		}
	}()
	runtime.LockOSThread()
	hr := call(&id)
	runtime.UnlockOSThread()
	close(stop)
	<-over
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if int32(hr) < 0 {
		return problem(hr)
	}
	return nil
}

const theirs = "Windows asks for your security key"

func sign(ctx context.Context, h Hands, k Key, message []byte, _ time.Duration) (*Signature, error) {
	if err := load(); err != nil {
		return nil, err
	}
	rp, err := windows.UTF16PtrFromString(k.Application)
	if err != nil {
		return nil, err
	}
	h.Hint(theirs)
	allow := &credential{version: 1, size: uint32(len(k.Handle)), id: first(k.Handle), kind: wide("public-key")}
	data := &clientData{version: 1, size: uint32(len(message)), data: first(message), hash: wide("SHA-256")}
	o := &assertOptions{version: 4, timeout: 120000, allow: credentials{1, allow}, attachment: anyDevice, verification: verifyDiscouraged}
	if k.PIN {
		o.verification = verifyRequired
	}
	var got *answer
	err = request(ctx, func(id *windows.GUID) uintptr {
		o.cancel = id
		hr, _, _ := webauthn.NewProc("WebAuthNAuthenticatorGetAssertion").Call(window(), uintptr(unsafe.Pointer(rp)), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&got)))
		return hr
	})
	if got != nil {
		defer webauthn.NewProc("WebAuthNFreeAssertion").Call(uintptr(unsafe.Pointer(got)))
	}
	if err != nil {
		return nil, err
	}
	if got == nil {
		return nil, ErrDeclined
	}
	auth := bytesOf(got.auth, got.authSize)
	if len(auth) < 37 {
		return nil, errors.New("Windows returned an answer that makes no sense")
	}
	return &Signature{Flags: auth[32], Counter: binary.BigEndian.Uint32(auth[33:]), Raw: bytesOf(got.signature, got.signSize)}, nil
}

func create(ctx context.Context, h Hands, application string, algorithm int, pin bool) (*Credential, error) {
	if err := load(); err != nil {
		return nil, err
	}
	rp, err := windows.UTF16PtrFromString(application)
	if err != nil {
		return nil, err
	}
	h.Hint(theirs)
	kind, name := wide("public-key"), wide("openssh")
	site := &entity{version: 1, id: rp, name: rp}
	user := &account{version: 1, size: 32, id: &make([]byte, 32)[0], name: name, display: name}
	params := &parameters{1, &parameter{version: 1, kind: kind, algorithm: int32(algorithm)}}
	challenge := make([]byte, 32)
	random(challenge)
	data := &clientData{version: 1, size: 32, data: &challenge[0], hash: wide("SHA-256")}
	o := &makeOptions{version: 3, timeout: 120000, attachment: crossPlatform, verification: verifyDiscouraged, attestation: attestNone}
	if pin {
		o.verification = verifyRequired
		o.extensions = extensions{1, &extension{id: wide("credProtect"), size: uint32(unsafe.Sizeof(protection{})), data: unsafe.Pointer(&protection{policy: 3, require: 1})}}
	}
	var got *attestation
	err = request(ctx, func(id *windows.GUID) uintptr {
		o.cancel = id
		hr, _, _ := webauthn.NewProc("WebAuthNAuthenticatorMakeCredential").Call(window(), uintptr(unsafe.Pointer(site)), uintptr(unsafe.Pointer(user)), uintptr(unsafe.Pointer(params)), uintptr(unsafe.Pointer(data)), uintptr(unsafe.Pointer(o)), uintptr(unsafe.Pointer(&got)))
		return hr
	})
	if got != nil {
		defer webauthn.NewProc("WebAuthNFreeCredentialAttestation").Call(uintptr(unsafe.Pointer(got)))
	}
	if err != nil {
		if pin && errors.Is(err, ErrKind) {
			return nil, errors.New("this security key cannot make keys of this type, or is too old to insist on a PIN")
		}
		return nil, err
	}
	if got == nil {
		return nil, ErrDeclined
	}
	return parseNew(bytesOf(got.auth, got.authSize), algorithm)
}
