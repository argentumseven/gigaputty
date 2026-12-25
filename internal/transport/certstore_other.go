//go:build !windows

package transport

import (
	"errors"
	"io"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// StoreCertificates lists nothing: only Windows has such a store. Smart cards
// work through the SSH agent here.
func StoreCertificates() ([]StoreCertificate, error) { return []StoreCertificate{}, nil }

func storeSigner(string) (ssh.Signer, io.Closer, error) {
	return nil, nil, errors.New("certificates of the Windows store need Windows. Elsewhere add the smart card to the SSH agent")
}
