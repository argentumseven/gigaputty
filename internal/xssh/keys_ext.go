package ssh

import (
	"crypto"
	"crypto/dsa" //nolint:staticcheck // needed for old equipment
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/cloudflare/circl/sign/ed448"
)

const (
	KeyAlgoED448 = "ssh-ed448"
)

type dsaPublicKey dsa.PublicKey

func parseDSA(in []byte) (PublicKey, []byte, error) {
	var w struct {
		P, Q, G, Y *big.Int
		Rest       []byte `ssh:"rest"`
	}
	if err := Unmarshal(in, &w); err != nil {
		return nil, nil, err
	}
	// Bound the work an attacker-supplied key can cause.
	if l := w.P.BitLen(); l < 512 || l > 4096 || w.Q.BitLen() != 160 {
		return nil, nil, errors.New("ssh: unsupported DSA key size")
	}
	for _, v := range []*big.Int{w.G, w.Y} {
		if v.Cmp(bigOne) <= 0 || v.Cmp(w.P) >= 0 {
			return nil, nil, errors.New("ssh: invalid DSA key")
		}
	}
	return &dsaPublicKey{Parameters: dsa.Parameters{P: w.P, Q: w.Q, G: w.G}, Y: w.Y}, w.Rest, nil
}

func (k *dsaPublicKey) Type() string { return InsecureKeyAlgoDSA }

func (k *dsaPublicKey) Marshal() []byte {
	return Marshal(&struct {
		Name       string
		P, Q, G, Y *big.Int
	}{InsecureKeyAlgoDSA, k.P, k.Q, k.G, k.Y})
}

func (k *dsaPublicKey) Verify(data []byte, sig *Signature) error {
	if sig.Format != InsecureKeyAlgoDSA {
		return fmt.Errorf("ssh: signature type %q for key type %q", sig.Format, k.Type())
	}
	if len(sig.Blob) != 40 {
		return errors.New("ssh: DSA signature parse error")
	}
	digest := sha1.Sum(data)
	r, s := new(big.Int).SetBytes(sig.Blob[:20]), new(big.Int).SetBytes(sig.Blob[20:])
	if dsa.Verify((*dsa.PublicKey)(k), digest[:], r, s) {
		return nil
	}
	return errors.New("ssh: signature did not verify")
}

func (k *dsaPublicKey) CryptoPublicKey() crypto.PublicKey { return (*dsa.PublicKey)(k) }

type dsaSigner struct{ key *dsa.PrivateKey }

// NewDSASigner wraps a DSA private key for user authentication.
func NewDSASigner(key *dsa.PrivateKey) Signer { return dsaSigner{key} }

func (s dsaSigner) PublicKey() PublicKey { return (*dsaPublicKey)(&s.key.PublicKey) }

func (s dsaSigner) Sign(rand io.Reader, data []byte) (*Signature, error) {
	digest := sha1.Sum(data)
	r, v, err := dsa.Sign(rand, s.key, digest[:])
	if err != nil {
		return nil, err
	}
	blob := make([]byte, 40)
	r.FillBytes(blob[:20])
	v.FillBytes(blob[20:])
	return &Signature{Format: InsecureKeyAlgoDSA, Blob: blob}, nil
}

func (s dsaSigner) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*Signature, error) {
	if algorithm != "" && algorithm != InsecureKeyAlgoDSA {
		return nil, fmt.Errorf("ssh: unsupported signature algorithm %q", algorithm)
	}
	return s.Sign(rand, data)
}

func (s dsaSigner) Algorithms() []string { return []string{InsecureKeyAlgoDSA} }

type ed448PublicKey ed448.PublicKey

func parseED448(in []byte) (PublicKey, []byte, error) {
	var w struct {
		KeyBytes []byte
		Rest     []byte `ssh:"rest"`
	}
	if err := Unmarshal(in, &w); err != nil {
		return nil, nil, err
	}
	if len(w.KeyBytes) != ed448.PublicKeySize {
		return nil, nil, errors.New("ssh: invalid size for Ed448 public key")
	}
	return ed448PublicKey(w.KeyBytes), w.Rest, nil
}

func (k ed448PublicKey) Type() string { return KeyAlgoED448 }

func (k ed448PublicKey) Marshal() []byte {
	return Marshal(&struct {
		Name     string
		KeyBytes []byte
	}{KeyAlgoED448, k})
}

func (k ed448PublicKey) Verify(data []byte, sig *Signature) error {
	if sig.Format != KeyAlgoED448 {
		return fmt.Errorf("ssh: signature type %q for key type %q", sig.Format, k.Type())
	}
	if ed448.Verify(ed448.PublicKey(k), data, sig.Blob, "") {
		return nil
	}
	return errors.New("ssh: signature did not verify")
}

func (k ed448PublicKey) CryptoPublicKey() crypto.PublicKey { return ed448.PublicKey(k) }

type ed448Signer struct{ key ed448.PrivateKey }

// NewED448Signer wraps an Ed448 private key for user authentication.
func NewED448Signer(key ed448.PrivateKey) Signer { return ed448Signer{key} }

func (s ed448Signer) PublicKey() PublicKey {
	return ed448PublicKey(s.key.Public().(ed448.PublicKey))
}

func (s ed448Signer) Sign(_ io.Reader, data []byte) (*Signature, error) {
	return &Signature{Format: KeyAlgoED448, Blob: ed448.Sign(s.key, data, "")}, nil
}

func (s ed448Signer) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*Signature, error) {
	if algorithm != "" && algorithm != KeyAlgoED448 {
		return nil, fmt.Errorf("ssh: unsupported signature algorithm %q", algorithm)
	}
	return s.Sign(rand, data)
}

func (s ed448Signer) Algorithms() []string { return []string{KeyAlgoED448} }
