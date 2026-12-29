package transport

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/dsa" //nolint:staticcheck // legacy keys
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math/big"
	"strconv"
	"strings"

	"github.com/cloudflare/circl/sign/ed448"
	"golang.org/x/crypto/argon2"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

var errPPKPassphrase = errors.New("wrong passphrase")

const ppkMagic = "PuTTY-User-Key-File-"

func isPPK(data []byte) bool { return bytes.HasPrefix(data, []byte(ppkMagic)) }

type ppkFile struct {
	version          int
	algo, encryption string
	comment          string
	public, private  []byte
	mac              []byte
	kdf              string
	memory, passes   int
	parallelism      int
	salt             []byte
}

func readPPK(data []byte) (*ppkFile, error) {
	f := &ppkFile{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	blob := func(n string) ([]byte, error) {
		count, err := strconv.Atoi(n)
		if err != nil || count < 0 || count > 1000 {
			return nil, errors.New("invalid PPK file")
		}
		var b strings.Builder
		for i := 0; i < count && sc.Scan(); i++ {
			b.WriteString(strings.TrimSpace(sc.Text()))
		}
		return base64.StdEncoding.DecodeString(b.String())
	}
	var err error
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimRight(sc.Text(), "\r"), ": ")
		if !ok {
			continue
		}
		switch k {
		case ppkMagic + "2", ppkMagic + "3":
			f.version = int(k[len(k)-1] - '0')
			f.algo = v
		case "Encryption":
			f.encryption = v
		case "Comment":
			f.comment = v
		case "Public-Lines":
			f.public, err = blob(v)
		case "Private-Lines":
			f.private, err = blob(v)
		case "Private-MAC":
			f.mac, err = hex.DecodeString(v)
		case "Key-Derivation":
			f.kdf = v
		case "Argon2-Memory":
			f.memory, err = strconv.Atoi(v)
		case "Argon2-Passes":
			f.passes, err = strconv.Atoi(v)
		case "Argon2-Parallelism":
			f.parallelism, err = strconv.Atoi(v)
		case "Argon2-Salt":
			f.salt, err = hex.DecodeString(v)
		}
		if err != nil {
			return nil, fmt.Errorf("invalid PPK file: %w", err)
		}
	}
	if f.version == 0 {
		return nil, errors.New("unsupported PPK version")
	}
	return f, nil
}

const (
	maxPPKMemory = 1 << 18 // KiB, 256 MiB
	maxPPKWork   = 1 << 22 // KiB times passes
)

// Bound peak allocations when several sessions open the same key together.
var ppkSlot = make(chan struct{}, 1)

// checkWork refuses a file that would take all memory or run for ages. The
// numbers come from the file, and a negative one would turn into a huge one.
func (f *ppkFile) checkWork() error {
	if f.parallelism < 1 || f.parallelism > 32 || f.passes < 1 || f.passes > 1000 ||
		f.memory < 8*f.parallelism || f.memory > maxPPKMemory || f.passes > maxPPKWork/f.memory {
		return errors.New("unreasonable PPK key derivation parameters")
	}
	return nil
}

func parsePPK(data []byte, pass string) (any, error) {
	f, err := readPPK(data)
	if err != nil {
		return nil, err
	}
	priv := bytes.Clone(f.private)
	var macKey []byte
	newHash := func() hash.Hash { return sha256.New() }
	if f.version == 2 {
		newHash = func() hash.Hash { return sha1.New() }
		h := sha1.Sum([]byte("putty-private-key-file-mac-key" + pass))
		macKey = h[:]
	}
	switch f.encryption {
	case "none":
	case "aes256-cbc":
		if pass == "" {
			return nil, errPPKPassphrase
		}
		if len(priv)%aes.BlockSize != 0 {
			return nil, errors.New("invalid PPK file")
		}
		var key, iv []byte
		if f.version == 2 {
			for i := byte(0); i < 2; i++ {
				h := sha1.Sum(append([]byte{0, 0, 0, i}, pass...))
				key = append(key, h[:]...)
			}
			key, iv = key[:32], make([]byte, 16)
		} else {
			if err := f.checkWork(); err != nil {
				return nil, err
			}
			ppkSlot <- struct{}{}
			defer func() { <-ppkSlot }()
			var d []byte
			switch f.kdf {
			case "Argon2id":
				d = argon2.IDKey([]byte(pass), f.salt, uint32(f.passes), uint32(f.memory), uint8(f.parallelism), 80)
			case "Argon2i":
				d = argon2.Key([]byte(pass), f.salt, uint32(f.passes), uint32(f.memory), uint8(f.parallelism), 80)
			default:
				return nil, fmt.Errorf("PPK key derivation %q is not supported", f.kdf)
			}
			defer clear(d)
			key, iv, macKey = d[:32], d[32:48], d[48:]
		}
		b, err := aes.NewCipher(key)
		if err != nil {
			return nil, err
		}
		cipher.NewCBCDecrypter(b, iv).CryptBlocks(priv, priv)
	default:
		return nil, fmt.Errorf("PPK encryption %q is not supported", f.encryption)
	}
	mac := hmac.New(newHash, macKey)
	for _, p := range [][]byte{[]byte(f.algo), []byte(f.encryption), []byte(f.comment), f.public, priv} {
		mac.Write(binary.BigEndian.AppendUint32(nil, uint32(len(p))))
		mac.Write(p)
	}
	if !hmac.Equal(mac.Sum(nil), f.mac) {
		if f.encryption != "none" {
			return nil, errPPKPassphrase
		}
		return nil, errors.New("the PPK file is damaged")
	}
	return f.key(priv)
}

func (f *ppkFile) key(priv []byte) (any, error) {
	pub, err := ssh.ParsePublicKey(f.public)
	if err != nil {
		return nil, err
	}
	ck, ok := pub.(ssh.CryptoPublicKey)
	if !ok {
		return nil, errors.New("unsupported PPK key type")
	}
	switch p := ck.CryptoPublicKey().(type) {
	case *rsa.PublicKey:
		var w struct {
			D, P, Q, Iqmp *big.Int
			Rest          []byte `ssh:"rest"`
		}
		if err := ssh.Unmarshal(priv, &w); err != nil {
			return nil, err
		}
		k := &rsa.PrivateKey{PublicKey: *p, D: w.D, Primes: []*big.Int{w.P, w.Q}}
		if err := k.Validate(); err != nil {
			return nil, err
		}
		k.Precompute()
		return k, nil
	case *dsa.PublicKey:
		var w struct {
			X    *big.Int
			Rest []byte `ssh:"rest"`
		}
		if err := ssh.Unmarshal(priv, &w); err != nil {
			return nil, err
		}
		return &dsa.PrivateKey{PublicKey: *p, X: w.X}, nil
	case *ecdsa.PublicKey:
		var w struct {
			D    *big.Int
			Rest []byte `ssh:"rest"`
		}
		if err := ssh.Unmarshal(priv, &w); err != nil {
			return nil, err
		}
		size := (p.Curve.Params().BitSize + 7) / 8
		if w.D.Sign() <= 0 || w.D.BitLen() > size*8 {
			return nil, errors.New("invalid PPK file")
		}
		return ecdsa.ParseRawPrivateKey(elliptic.Curve(p.Curve), w.D.FillBytes(make([]byte, size)))
	case ed25519.PublicKey:
		seed, err := ppkSeed(priv, ed25519.SeedSize)
		if err != nil {
			return nil, err
		}
		return ed25519.NewKeyFromSeed(seed), nil
	case ed448.PublicKey:
		seed, err := ppkSeed(priv, ed448.SeedSize)
		if err != nil {
			return nil, err
		}
		return ed448.NewKeyFromSeed(seed), nil
	}
	return nil, fmt.Errorf("PPK key type %s is not supported", f.algo)
}

func ppkSeed(priv []byte, size int) ([]byte, error) {
	var w struct {
		Seed []byte
		Rest []byte `ssh:"rest"`
	}
	if err := ssh.Unmarshal(priv, &w); err != nil {
		return nil, err
	}
	if len(w.Seed) != size {
		return nil, errors.New("invalid PPK file")
	}
	return w.Seed, nil
}
