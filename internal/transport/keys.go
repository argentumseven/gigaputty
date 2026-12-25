package transport

import (
	"bytes"
	"crypto/dsa" //nolint:staticcheck // legacy keys
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

// loadRaw reads an OpenSSH, PEM, PKCS #8 or PPK private key.
func loadRaw(path string, passphrase func(retry bool) (string, error)) (any, error) {
	data, err := os.ReadFile(expandHome(path))
	if err != nil {
		return nil, err
	}
	data = privatePEM(data)
	parse := func(pass string) (any, error) {
		if isPPK(data) {
			return parsePPK(data, pass)
		}
		if pass == "" {
			return ssh.ParseRawPrivateKey(data)
		}
		return ssh.ParseRawPrivateKeyWithPassphrase(data, []byte(pass))
	}
	key, err := parse("")
	for i := 0; i < 3 && needsPassphrase(err); i++ {
		if passphrase == nil {
			return nil, errors.New("the key is encrypted")
		}
		pass, perr := passphrase(i > 0)
		if perr != nil {
			return nil, perr
		}
		key, err = parse(pass)
	}
	return key, err
}

// privatePEM leaves out what can come before the key in a PEM file, such as its
// certificate.
func privatePEM(data []byte) []byte {
	for rest := data; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			return data
		}
		if strings.HasSuffix(b.Type, "PRIVATE KEY") {
			return pem.EncodeToMemory(b)
		}
	}
}

func needsPassphrase(err error) bool {
	var pm *ssh.PassphraseMissingError
	return errors.As(err, &pm) || errors.Is(err, errPPKPassphrase) || err != nil && strings.Contains(err.Error(), "decryption password incorrect")
}

// lazySigner asks for the passphrase only once the server accepts the key.
type lazySigner struct {
	pub  ssh.PublicKey
	load func() (ssh.Signer, error)
	once sync.Once
	s    ssh.Signer
	err  error
}

func (l *lazySigner) get() (ssh.Signer, error) {
	l.once.Do(func() { l.s, l.err = l.load() })
	return l.s, l.err
}

func (l *lazySigner) PublicKey() ssh.PublicKey { return l.pub }

func (l *lazySigner) Sign(r io.Reader, data []byte) (*ssh.Signature, error) {
	s, err := l.get()
	if err != nil {
		return nil, err
	}
	return s.Sign(r, data)
}

func (l *lazySigner) SignWithAlgorithm(r io.Reader, data []byte, algo string) (*ssh.Signature, error) {
	s, err := l.get()
	if err != nil {
		return nil, err
	}
	if as, ok := s.(ssh.AlgorithmSigner); ok {
		return as.SignWithAlgorithm(r, data, algo)
	}
	return s.Sign(r, data)
}

// LoadIdentity returns a signer for a private key file. An OpenSSH certificate
// next to it (<file>-cert.pub) is used when present. device makes the signer
// when the private key is on a security key.
func LoadIdentity(path string, passphrase func(retry bool) (string, error), device func(*ssh.SecurityKey) ssh.Signer) (ssh.Signer, error) {
	full := expandHome(path)
	data, err := os.ReadFile(full)
	if err != nil {
		return nil, err
	}
	load := func() (ssh.Signer, error) {
		key, err := loadRaw(path, passphrase)
		if err != nil {
			return nil, err
		}
		if k, ok := key.(*ssh.SecurityKey); ok {
			if device == nil {
				return noDevice{k}, nil
			}
			return device(k), nil
		}
		return ssh.NewSignerFromKey(key)
	}
	var signer ssh.Signer
	if pub := publicPart(full, data); pub != nil {
		signer = &lazySigner{pub: pub, load: load}
	} else if signer, err = load(); err != nil {
		return nil, err
	}
	if raw, err := os.ReadFile(full + "-cert.pub"); err == nil {
		if pub, _, _, _, err := ssh.ParseAuthorizedKey(raw); err == nil {
			if cert, ok := pub.(*ssh.Certificate); ok {
				if cs, err := ssh.NewCertSigner(cert, signer); err == nil {
					return cs, nil
				}
			}
		}
	}
	return signer, nil
}

// publicPart finds the public key without decrypting the private one.
func publicPart(path string, data []byte) ssh.PublicKey {
	if isPPK(data) {
		if f, err := readPPK(data); err == nil {
			if pub, err := ssh.ParsePublicKey(f.public); err == nil {
				return pub
			}
		}
		return nil
	}
	_, err := ssh.ParseRawPrivateKey(privatePEM(data))
	var pm *ssh.PassphraseMissingError
	if errors.As(err, &pm) && pm.PublicKey != nil {
		return pm.PublicKey
	}
	if err == nil {
		return nil // not encrypted, loading is free
	}
	if raw, err := os.ReadFile(path + ".pub"); err == nil {
		if pub, _, _, _, err := ssh.ParseAuthorizedKey(raw); err == nil {
			return pub
		}
	}
	return nil
}

// GeneratedKey is the result of GenerateKey.
type GeneratedKey struct {
	Path        string `json:"path"`
	PublicKey   string `json:"publicKey"`
	Fingerprint string `json:"fingerprint"`
}

// newKeyPath refuses to write over a key.
func newKeyPath(path string) (string, error) {
	path = expandHome(path)
	for _, p := range []string{path, path + ".pub"} {
		if _, err := os.Lstat(p); err == nil {
			return "", fmt.Errorf("%s already exists", p)
		}
	}
	return path, os.MkdirAll(filepath.Dir(path), 0o700)
}

// writeNew never writes over a file, also not one that came up in between.
func writeNew(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(path)
	}
	return err
}

// GenerateKey writes a new key pair in OpenSSH format to path and path.pub.
func GenerateKey(path, kind, comment, passphrase string) (*GeneratedKey, error) {
	path, err := newKeyPath(path)
	if err != nil {
		return nil, err
	}
	var key any
	switch kind {
	case "ed25519":
		_, key, err = ed25519.GenerateKey(rand.Reader)
	case "ecdsa256":
		key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	case "ecdsa384":
		key, err = ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	case "ecdsa521":
		key, err = ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	case "rsa2048":
		key, err = rsa.GenerateKey(rand.Reader, 2048)
	case "rsa3072":
		key, err = rsa.GenerateKey(rand.Reader, 3072)
	case "rsa4096":
		key, err = rsa.GenerateKey(rand.Reader, 4096)
	default:
		err = fmt.Errorf("unknown key type %q", kind)
	}
	if err != nil {
		return nil, err
	}
	return writeKey(path, key, comment, passphrase)
}

func writeKey(path string, key any, comment, passphrase string) (*GeneratedKey, error) {
	var block *pem.Block
	var err error
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(key, comment)
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(key, comment, []byte(passphrase))
	}
	if err != nil {
		return nil, err
	}
	var public ssh.PublicKey
	if k, ok := key.(*ssh.SecurityKey); ok {
		public = k.PublicKey()
	} else if signer, err := ssh.NewSignerFromKey(key); err != nil {
		return nil, err
	} else {
		public = signer.PublicKey()
	}
	pub := string(bytes.TrimSpace(ssh.MarshalAuthorizedKey(public)))
	if comment != "" {
		pub += " " + comment
	}
	if err := writeNew(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return nil, err
	}
	if err := writeNew(path+".pub", []byte(pub+"\n"), 0o644); err != nil {
		os.Remove(path)
		return nil, err
	}
	return &GeneratedKey{Path: path, PublicKey: pub, Fingerprint: fingerprintSHA256(public.Marshal())}, nil
}

// ConvertKey rewrites any supported private key (for example a PPK) as OpenSSH.
func ConvertKey(src, dst, passphrase, comment string) (*GeneratedKey, error) {
	dst, err := newKeyPath(dst)
	if err != nil {
		return nil, err
	}
	key, err := loadRaw(src, func(retry bool) (string, error) {
		if retry || passphrase == "" {
			return "", errors.New("wrong or missing passphrase")
		}
		return passphrase, nil
	})
	if err != nil {
		return nil, err
	}
	if _, ok := key.(*dsa.PrivateKey); ok {
		return nil, errors.New("DSA keys cannot be converted")
	}
	return writeKey(dst, key, comment, passphrase)
}

// PublicKeyOf returns the authorized_keys line of a private or public key file.
func PublicKeyOf(path string) (string, error) {
	full := expandHome(path)
	if raw, err := os.ReadFile(strings.TrimSuffix(full, ".pub") + ".pub"); err == nil {
		if _, _, _, _, err := ssh.ParseAuthorizedKey(raw); err == nil {
			return strings.TrimSpace(string(raw)), nil
		}
	}
	s, err := LoadIdentity(path, nil, nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey()))), nil
}
