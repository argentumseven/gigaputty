package vault

import (
	"os"
)

// NewTemporary creates an isolated workspace with no persisted private key.
// Even an interrupted shutdown leaves no way to reopen its sealed records.
func NewTemporary() (*Profile, error) {
	priv, err := profileKEM.GenerateKey()
	if err != nil {
		return nil, err
	}
	secret, err := priv.Bytes()
	if err != nil {
		return nil, err
	}
	defer clear(secret)
	dir, err := os.MkdirTemp("", "gigaputty-session-")
	if err != nil {
		return nil, err
	}
	p := &Profile{dir: dir, temporary: true, private: hide(secret), public: priv.PublicKey()}
	p.automatic.Store(true)
	return p, nil
}

func (p *Profile) Temporary() bool   { return p != nil && p.temporary }
func (p *Profile) Directory() string { return p.dir }
