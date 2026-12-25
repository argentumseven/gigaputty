package ssh

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Public key algorithms with X.509 certificates, RFC 6187.
const (
	X509AlgoECDSA256    = "x509v3-ecdsa-sha2-nistp256"
	X509AlgoECDSA384    = "x509v3-ecdsa-sha2-nistp384"
	X509AlgoECDSA521    = "x509v3-ecdsa-sha2-nistp521"
	X509AlgoRSA2048     = "x509v3-rsa2048-sha256"
	InsecureX509AlgoRSA = "x509v3-ssh-rsa" // signs with SHA-1
)

// sigRSA2048 names the signatures of X509AlgoRSA2048. It is not used without a
// certificate.
const sigRSA2048 = "rsa2048-sha256"

// No honest chain is longer, and each certificate costs time to read.
const maxX509Chain = 10

var x509Algos = map[string]string{
	X509AlgoECDSA256:    KeyAlgoECDSA256,
	X509AlgoECDSA384:    KeyAlgoECDSA384,
	X509AlgoECDSA521:    KeyAlgoECDSA521,
	X509AlgoRSA2048:     sigRSA2048,
	InsecureX509AlgoRSA: KeyAlgoRSA,
}

// IsX509 reports whether a name stands for keys inside X.509 certificates.
func IsX509(algo string) bool {
	_, ok := x509Algos[algo]
	return ok
}

// X509Key is a public key that comes with the certificates that vouch for it.
// Whether they are to be trusted is not decided here.
type X509Key struct {
	Algo  string
	Chain []*x509.Certificate // the certificate of the key first, each one signed by the next
	OCSP  [][]byte            // signed statements about revocation

	key PublicKey
	raw []byte
}

// NewX509Key names a chain for one of the algorithms that fit its key.
func NewX509Key(algo string, chain []*x509.Certificate) (*X509Key, error) {
	if len(chain) == 0 || len(chain) > maxX509Chain {
		return nil, errors.New("ssh: a certificate chain needs 1 to 10 certificates")
	}
	key, err := x509KeyOf(algo, chain[0])
	if err != nil {
		return nil, err
	}
	k := &X509Key{Algo: algo, Chain: slices.Clone(chain), key: key}
	var b bytes.Buffer
	b.Write(Marshal(struct {
		Name  string
		Count uint32
	}{algo, uint32(len(chain))}))
	for _, c := range chain {
		b.Write(Marshal(struct{ DER []byte }{c.Raw}))
	}
	b.Write(Marshal(struct{ OCSP uint32 }{0}))
	k.raw = b.Bytes()
	return k, nil
}

// X509Algorithms lists the algorithms that fit the key of a certificate, the
// strongest first.
func X509Algorithms(c *x509.Certificate) (out []string) {
	for _, algo := range []string{X509AlgoECDSA256, X509AlgoECDSA384, X509AlgoECDSA521, X509AlgoRSA2048, InsecureX509AlgoRSA} {
		if _, err := x509KeyOf(algo, c); err == nil {
			out = append(out, algo)
		}
	}
	return out
}

func x509KeyOf(algo string, c *x509.Certificate) (PublicKey, error) {
	switch pub := c.PublicKey.(type) {
	case *rsa.PublicKey, *ecdsa.PublicKey:
		k, err := NewPublicKey(pub)
		if err != nil {
			return nil, err
		}
		// Reading it again applies the limits for keys from the network.
		if k, err = ParsePublicKey(k.Marshal()); err != nil {
			return nil, err
		}
		if r, ok := pub.(*rsa.PublicKey); ok && algo == X509AlgoRSA2048 && r.N.BitLen() < 2048 {
			return nil, errors.New("ssh: " + algo + " needs an RSA key of at least 2048 bits")
		}
		want := x509Algos[algo]
		if want == sigRSA2048 {
			want = KeyAlgoRSA
		}
		if want != k.Type() {
			return nil, fmt.Errorf("ssh: the certificate holds a key of type %s, which does not fit %s", k.Type(), algo)
		}
		return k, nil
	}
	return nil, errors.New("ssh: the key type of the certificate is not supported")
}

func parseX509Key(in []byte, algo string) (PublicKey, []byte, error) {
	k := &X509Key{Algo: algo, raw: slices.Concat(Marshal(struct{ Name string }{algo}), in)}
	list := func(limit uint32) (out [][]byte, err error) {
		n, rest, ok := parseUint32(in)
		if !ok {
			return nil, errShortRead
		}
		if n > limit {
			return nil, errors.New("ssh: too many certificates")
		}
		in = rest
		for range n {
			var item []byte
			if item, in, ok = parseString(in); !ok {
				return nil, errShortRead
			}
			out = append(out, item)
		}
		return out, nil
	}
	certs, err := list(maxX509Chain)
	if err != nil {
		return nil, nil, err
	}
	if len(certs) == 0 {
		return nil, nil, errors.New("ssh: a key with X.509 certificates that holds none")
	}
	for _, der := range certs {
		c, err := x509.ParseCertificate(der)
		if err != nil {
			return nil, nil, fmt.Errorf("ssh: cannot read an X.509 certificate: %w", err)
		}
		k.Chain = append(k.Chain, c)
	}
	// There must not be more statements than certificates.
	if k.OCSP, err = list(uint32(len(certs))); err != nil {
		return nil, nil, err
	}
	if k.key, err = x509KeyOf(algo, k.Chain[0]); err != nil {
		return nil, nil, err
	}
	k.raw = k.raw[:len(k.raw)-len(in)]
	return k, in, nil
}

func (k *X509Key) Type() string { return k.Algo }

// Marshal returns the exact bytes that were received, as the standard demands.
func (k *X509Key) Marshal() []byte { return slices.Clone(k.raw) }

// Key is the public key alone.
func (k *X509Key) Key() PublicKey { return k.key }

func (k *X509Key) CryptoPublicKey() crypto.PublicKey { return k.Chain[0].PublicKey }

func (k *X509Key) Verify(data []byte, sig *Signature) error {
	want := x509Algos[k.Algo]
	if sig.Format != want {
		return fmt.Errorf("ssh: signature type %q for key type %q", sig.Format, k.Algo)
	}
	if want == sigRSA2048 {
		sig = &Signature{Format: KeyAlgoRSASHA256, Blob: sig.Blob, Rest: sig.Rest}
	}
	return k.key.Verify(data, sig)
}

// X509Signer signs with a key and shows its certificates.
type X509Signer struct {
	key    *X509Key
	signer AlgorithmSigner
	always bool
}

// NewX509Signer returns a signer for one of the X509Algorithms of the first
// certificate. It is left out when a server says that it does not know the
// algorithm, unless always is set.
func NewX509Signer(algo string, chain []*x509.Certificate, signer Signer, always bool) (*X509Signer, error) {
	k, err := NewX509Key(algo, chain)
	if err != nil {
		return nil, err
	}
	as, ok := signer.(AlgorithmSigner)
	if !ok {
		return nil, errors.New("ssh: this key cannot choose how it signs")
	}
	if !bytes.Equal(signer.PublicKey().Marshal(), k.key.Marshal()) {
		return nil, errors.New("ssh: the certificate belongs to another key")
	}
	return &X509Signer{key: k, signer: as, always: always}, nil
}

func (s *X509Signer) PublicKey() PublicKey { return s.key }

func (s *X509Signer) Algorithms() []string { return []string{x509Algos[s.key.Algo]} }

func (s *X509Signer) Sign(rand io.Reader, data []byte) (*Signature, error) {
	return s.SignWithAlgorithm(rand, data, x509Algos[s.key.Algo])
}

func (s *X509Signer) SignWithAlgorithm(rand io.Reader, data []byte, algorithm string) (*Signature, error) {
	if algorithm != x509Algos[s.key.Algo] {
		return nil, fmt.Errorf("ssh: unsupported signature algorithm %q", algorithm)
	}
	inner := algorithm
	if inner == sigRSA2048 {
		inner = KeyAlgoRSASHA256 // the same signature under another name
	}
	sig, err := s.signer.SignWithAlgorithm(rand, data, inner)
	if err != nil {
		return nil, err
	}
	if sig.Format != inner {
		return nil, fmt.Errorf("ssh: the key signed with %q instead of %q", sig.Format, inner)
	}
	return &Signature{Format: algorithm, Blob: sig.Blob, Rest: sig.Rest}, nil
}

// x509Unwanted tells that the server listed what it knows, and that the
// certificate of this signer is not among it. Many devices count every key that
// they are shown, so it is not worth an attempt.
func x509Unwanted(signer Signer, extensions map[string][]byte) bool {
	s, ok := signer.(*X509Signer)
	if !ok || s.always {
		return false
	}
	known, ok := extensions["server-sig-algs"]
	return ok && !slices.Contains(strings.Split(string(known), ","), s.key.Algo)
}
