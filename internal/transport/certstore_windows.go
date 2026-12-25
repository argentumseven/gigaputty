package transport

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"fmt"
	"io"
	"math/big"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

var (
	crypt32         = windows.NewLazySystemDLL("crypt32.dll")
	ncrypt          = windows.NewLazySystemDLL("ncrypt.dll")
	getCertProperty = crypt32.NewProc("CertGetCertificateContextProperty")
	signHash        = ncrypt.NewProc("NCryptSignHash")
	setProperty     = ncrypt.NewProc("NCryptSetProperty")
	freeObject      = ncrypt.NewProc("NCryptFreeObject")
)

// eachCertificate goes through a store of the user, which includes what the
// computer has, until fn returns false. MY holds the personal certificates.
func eachCertificate(store string, fn func(c *windows.CertContext, x *x509.Certificate) bool) error {
	name, _ := windows.UTF16PtrFromString(store)
	h, err := windows.CertOpenStore(windows.CERT_STORE_PROV_SYSTEM, 0, 0,
		windows.CERT_SYSTEM_STORE_CURRENT_USER|windows.CERT_STORE_READONLY_FLAG|windows.CERT_STORE_OPEN_EXISTING_FLAG, uintptr(unsafe.Pointer(name)))
	if err != nil {
		return err
	}
	defer windows.CertCloseStore(h, 0)
	var c *windows.CertContext
	for {
		// Each step frees the certificate before it.
		if c, err = windows.CertEnumCertificatesInStore(h, c); err != nil || c == nil {
			return nil
		}
		x, err := x509.ParseCertificate(slices.Clone(unsafe.Slice(c.EncodedCert, c.Length)))
		if err != nil {
			continue
		}
		if !fn(c, x) {
			windows.CertFreeCertificateContext(c)
			return nil
		}
	}
}

// keyProvider names the software or card that holds the private key. There is
// none for a certificate without one.
func keyProvider(c *windows.CertContext) (string, bool) {
	const keyProvInfo = 2
	var n uint32
	if r, _, _ := getCertProperty.Call(uintptr(unsafe.Pointer(c)), keyProvInfo, 0, uintptr(unsafe.Pointer(&n))); r == 0 || n < uint32(unsafe.Sizeof([2]uintptr{})) {
		return "", false
	}
	buf := make([]uintptr, n/uint32(unsafe.Sizeof(uintptr(0)))+1)
	if r, _, _ := getCertProperty.Call(uintptr(unsafe.Pointer(c)), keyProvInfo, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return "", false
	}
	// The second field points to the name, which is inside the same buffer.
	name := ""
	if off := buf[1] - uintptr(unsafe.Pointer(&buf[0])); buf[1] != 0 && off < uintptr(n) {
		wide := unsafe.Slice((*uint16)(unsafe.Pointer(&buf[0])), len(buf)*int(unsafe.Sizeof(buf[0]))/2)
		name = windows.UTF16ToString(wide[off/2:])
	}
	return name, true
}

// systemTrust reads the stores instead of leaving the decision to Windows,
// which would try to fetch missing certificates from the network.
func systemTrust() (roots *x509.CertPool, intermediates []*x509.Certificate, distrusted map[string]bool, err error) {
	roots, distrusted = x509.NewCertPool(), map[string]bool{}
	for _, s := range []struct {
		name string
		use  func(*x509.Certificate)
	}{
		{"ROOT", roots.AddCert},
		{"CA", func(c *x509.Certificate) { intermediates = append(intermediates, c) }},
		{"Disallowed", func(c *x509.Certificate) { distrusted[certID(c)] = true }},
	} {
		if err := eachCertificate(s.name, func(_ *windows.CertContext, x *x509.Certificate) bool { s.use(x); return true }); err != nil {
			return nil, nil, nil, err
		}
	}
	return roots, intermediates, distrusted, nil
}

// StoreCertificates lists the certificates of the user that have a private key,
// the ones that last longest first.
func StoreCertificates() ([]StoreCertificate, error) {
	out := []StoreCertificate{}
	now := time.Now()
	err := eachCertificate("MY", func(c *windows.CertContext, x *x509.Certificate) bool {
		provider, ok := keyProvider(c)
		if !ok {
			return true
		}
		pub, err := ssh.NewPublicKey(x.PublicKey)
		if err != nil {
			return true
		}
		subject, issuer := subjectOf(x), issuerOf(x)
		out = append(out, StoreCertificate{
			ID: certID(x), Subject: subject, Issuer: issuer, Until: x.NotAfter.Unix(), Expired: now.After(x.NotAfter) || now.Before(x.NotBefore),
			KeyType: pub.Type(), PublicKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pub))) + " " + strings.ReplaceAll(subject, " ", "-"),
			Card: strings.Contains(provider, "Smart Card"),
			X509: (x.KeyUsage == 0 || x.KeyUsage&x509.KeyUsageDigitalSignature != 0) && len(ssh.X509Algorithms(x)) > 0,
		})
		return true
	})
	slices.SortStableFunc(out, func(a, b StoreCertificate) int { return int(max(-1, min(1, b.Until-a.Until))) })
	return out, err
}

// storeKey signs with a key that stays where it is. Windows asks for the PIN of
// a card itself.
type storeKey struct {
	mu   sync.Mutex
	key  windows.Handle
	cert *windows.CertContext
	free bool
	pub  crypto.PublicKey
}

func storeSigner(id string) (ssh.Signer, *x509.Certificate, io.Closer, error) {
	var k *storeKey
	var cert *x509.Certificate
	failed := errors.New("it is not in the certificate store any more. Is the smart card in the reader?")
	err := eachCertificate("MY", func(c *windows.CertContext, x *x509.Certificate) bool {
		if certID(x) != id {
			return true
		}
		if now := time.Now(); now.After(x.NotAfter) {
			failed = errors.New("it expired on " + x.NotAfter.Local().Format("2 Jan 2006"))
			return false
		} else if now.Before(x.NotBefore) {
			failed = errors.New("it is not valid before " + x.NotBefore.Local().Format("2 Jan 2006"))
			return false
		}
		own := windows.CertDuplicateCertificateContext(c)
		s := &storeKey{cert: own, pub: x.PublicKey}
		var spec uint32
		if err := windows.CryptAcquireCertificatePrivateKey(own, windows.CRYPT_ACQUIRE_ONLY_NCRYPT_KEY_FLAG|windows.CRYPT_ACQUIRE_COMPARE_KEY_FLAG, nil, &s.key, &spec, &s.free); err != nil {
			windows.CertFreeCertificateContext(own)
			failed = fmt.Errorf("Windows does not give access to its key: %w", err)
			return false
		}
		k, cert = s, x
		return false
	})
	if err != nil {
		return nil, nil, nil, err
	}
	if k == nil {
		return nil, nil, nil, failed
	}
	s, err := ssh.NewSignerFromSigner(k)
	if err != nil {
		k.Close()
		return nil, nil, nil, err
	}
	return s, cert, k, nil
}

func (k *storeKey) Public() crypto.PublicKey { return k.pub }

func (k *storeKey) Sign(_ io.Reader, digest []byte, opts crypto.SignerOpts) ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key == 0 {
		return nil, errors.New("the certificate is closed")
	}
	// The question for the PIN belongs on top of our window.
	if w := windows.GetForegroundWindow(); w != 0 {
		var pid uint32
		if windows.GetWindowThreadProcessId(w, &pid); pid == windows.GetCurrentProcessId() {
			name, _ := windows.UTF16PtrFromString("HWND Handle")
			setProperty.Call(uintptr(k.key), uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&w)), unsafe.Sizeof(w), 0)
		}
	}
	var padding unsafe.Pointer
	var flags uintptr
	if _, ok := k.pub.(*rsa.PublicKey); ok {
		name, ok := map[crypto.Hash]string{crypto.SHA1: "SHA1", crypto.SHA256: "SHA256", crypto.SHA512: "SHA512"}[opts.HashFunc()]
		if !ok {
			return nil, errors.New("this signature is not supported")
		}
		wide, _ := windows.UTF16PtrFromString(name)
		padding, flags = unsafe.Pointer(&struct{ algorithm *uint16 }{wide}), 2 // PKCS #1
	}
	sig := make([]byte, 1024)
	var n uint32
	r, _, _ := signHash.Call(uintptr(k.key), uintptr(padding), uintptr(unsafe.Pointer(&digest[0])), uintptr(len(digest)),
		uintptr(unsafe.Pointer(&sig[0])), uintptr(len(sig)), uintptr(unsafe.Pointer(&n)), flags)
	if r != 0 {
		switch uint32(r) {
		case 0x8010006E, 0x800704C7: // canceled at the PIN
			return nil, ErrCanceled
		}
		return nil, fmt.Errorf("signing with the certificate failed: %w", syscall.Errno(r))
	}
	sig = sig[:n]
	if _, ok := k.pub.(*ecdsa.PublicKey); ok {
		half := len(sig) / 2
		return asn1.Marshal(struct{ R, S *big.Int }{new(big.Int).SetBytes(sig[:half]), new(big.Int).SetBytes(sig[half:])})
	}
	return sig, nil
}

func (k *storeKey) Close() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.key != 0 && k.free {
		freeObject.Call(uintptr(k.key))
	}
	if k.key != 0 {
		windows.CertFreeCertificateContext(k.cert)
	}
	k.key = 0
	return nil
}
