//go:build !windows

package transport

import (
	"crypto/x509"
	"errors"
	"io"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// StoreCertificates lists nothing: only Windows has such a store. Smart cards
// work through the SSH agent here.
func StoreCertificates() ([]StoreCertificate, error) { return []StoreCertificate{}, nil }

func storeSigner(string) (ssh.Signer, *x509.Certificate, io.Closer, error) {
	return nil, nil, nil, errors.New("certificates of the Windows store need Windows. Elsewhere add the smart card to the SSH agent")
}

func systemTrust() (roots *x509.CertPool, intermediates []*x509.Certificate, distrusted map[string]bool, err error) {
	roots, err = x509.SystemCertPool()
	return roots, nil, nil, err
}
