package ssh

import (
	"crypto"
	stdecdh "crypto/ecdh"
	"crypto/mlkem"
	"errors"
	"fmt"
	"io"
	"math/big"

	"github.com/cloudflare/circl/dh/x448"
)

// Additional key exchange methods.
const (
	KeyExchangeDH15SHA512             = "diffie-hellman-group15-sha512"
	KeyExchangeDH17SHA512             = "diffie-hellman-group17-sha512"
	KeyExchangeDH18SHA512             = "diffie-hellman-group18-sha512"
	KeyExchangeCurve448               = "curve448-sha512"
	KeyExchangeSNTRUP761X25519        = "sntrup761x25519-sha512"
	KeyExchangeSNTRUP761X25519OpenSSH = "sntrup761x25519-sha512@openssh.com"
	KeyExchangeMLKEM768P256           = "mlkem768nistp256-sha256"
	KeyExchangeMLKEM1024P384          = "mlkem1024nistp384-sha384"
)

func registerKexExt() {
	for name, hexP := range map[string]string{
		KeyExchangeDH15SHA512: oakleyGroup15,
		KeyExchangeDH17SHA512: oakleyGroup17,
		KeyExchangeDH18SHA512: oakleyGroup18,
	} {
		p, _ := new(big.Int).SetString(hexP, 16)
		kexAlgoMap[name] = &dhGroup{g: big.NewInt(2), p: p, pMinus1: new(big.Int).Sub(p, bigOne), hashFunc: crypto.SHA512}
	}
	kexAlgoMap[KeyExchangeCurve448] = &exchangeKex{hash: crypto.SHA512, classical: x448Exchange{}}
	sntrup := &exchangeKex{hash: crypto.SHA512, kem: sntrupKEM{}, classical: ecdhExchange{stdecdh.X25519()}}
	kexAlgoMap[KeyExchangeSNTRUP761X25519] = sntrup
	kexAlgoMap[KeyExchangeSNTRUP761X25519OpenSSH] = sntrup
	kexAlgoMap[KeyExchangeMLKEM768P256] = &exchangeKex{hash: crypto.SHA256, kem: mlkem768KEM{}, classical: ecdhExchange{stdecdh.P256()}}
	kexAlgoMap[KeyExchangeMLKEM1024P384] = &exchangeKex{hash: crypto.SHA384, kem: mlkem1024KEM{}, classical: ecdhExchange{stdecdh.P384()}}
}

// classicalExchange is an elliptic curve exchange with fixed size shares.
type classicalExchange interface {
	generate(rand io.Reader) (pub []byte, shared func(peer []byte) ([]byte, error), err error)
	publicSize() int
}

type ecdhExchange struct{ curve stdecdh.Curve }

func (e ecdhExchange) generate(rand io.Reader) ([]byte, func([]byte) ([]byte, error), error) {
	priv, err := e.curve.GenerateKey(rand)
	if err != nil {
		return nil, nil, err
	}
	return priv.PublicKey().Bytes(), func(peer []byte) ([]byte, error) {
		pub, err := e.curve.NewPublicKey(peer)
		if err != nil {
			return nil, err
		}
		return priv.ECDH(pub)
	}, nil
}

func (e ecdhExchange) publicSize() int {
	switch e.curve {
	case stdecdh.P256():
		return 65
	case stdecdh.P384():
		return 97
	}
	return 32
}

type x448Exchange struct{}

func (x448Exchange) generate(rand io.Reader) ([]byte, func([]byte) ([]byte, error), error) {
	var pub, priv x448.Key
	if _, err := io.ReadFull(rand, priv[:]); err != nil {
		return nil, nil, err
	}
	x448.KeyGen(&pub, &priv)
	return pub[:], func(peer []byte) ([]byte, error) {
		var p, shared x448.Key
		copy(p[:], peer)
		if !x448.Shared(&shared, &priv, &p) {
			return nil, errors.New("ssh: peer's curve448 public value has low order")
		}
		return shared[:], nil
	}, nil
}

func (x448Exchange) publicSize() int { return x448.Size }

// kemScheme is a post-quantum key encapsulation mechanism.
type kemScheme interface {
	generate(rand io.Reader) (pub []byte, decapsulate func([]byte) ([]byte, error), err error)
	encapsulate(rand io.Reader, pub []byte) (ciphertext, shared []byte, err error)
	publicSize() int
	ciphertextSize() int
}

type sntrupKEM struct{}

func (sntrupKEM) generate(rand io.Reader) ([]byte, func([]byte) ([]byte, error), error) {
	sk, err := sntrupGenerateKey(rand)
	if err != nil {
		return nil, nil, err
	}
	return sk.publicKey(), sk.decapsulate, nil
}
func (sntrupKEM) encapsulate(rand io.Reader, pub []byte) ([]byte, []byte, error) {
	return sntrupEncapsulate(rand, pub)
}
func (sntrupKEM) publicSize() int     { return sntrupPublicKeySize }
func (sntrupKEM) ciphertextSize() int { return sntrupCiphertextSize }

type mlkem768KEM struct{}

func (mlkem768KEM) generate(io.Reader) ([]byte, func([]byte) ([]byte, error), error) {
	dk, err := mlkem.GenerateKey768()
	if err != nil {
		return nil, nil, err
	}
	return dk.EncapsulationKey().Bytes(), dk.Decapsulate, nil
}
func (mlkem768KEM) encapsulate(_ io.Reader, pub []byte) ([]byte, []byte, error) {
	ek, err := mlkem.NewEncapsulationKey768(pub)
	if err != nil {
		return nil, nil, err
	}
	k, c := ek.Encapsulate()
	return c, k, nil
}
func (mlkem768KEM) publicSize() int     { return mlkem.EncapsulationKeySize768 }
func (mlkem768KEM) ciphertextSize() int { return mlkem.CiphertextSize768 }

type mlkem1024KEM struct{}

func (mlkem1024KEM) generate(io.Reader) ([]byte, func([]byte) ([]byte, error), error) {
	dk, err := mlkem.GenerateKey1024()
	if err != nil {
		return nil, nil, err
	}
	return dk.EncapsulationKey().Bytes(), dk.Decapsulate, nil
}
func (mlkem1024KEM) encapsulate(_ io.Reader, pub []byte) ([]byte, []byte, error) {
	ek, err := mlkem.NewEncapsulationKey1024(pub)
	if err != nil {
		return nil, nil, err
	}
	k, c := ek.Encapsulate()
	return c, k, nil
}
func (mlkem1024KEM) publicSize() int     { return mlkem.EncapsulationKeySize1024 }
func (mlkem1024KEM) ciphertextSize() int { return mlkem.CiphertextSize1024 }

// exchangeKex runs an ECDH-shaped exchange (messages 30/31). With a KEM the
// public values are the KEM share followed by the classical share, and the
// secret is HASH(kem || classical) encoded as a string; without one it is the
// classical secret encoded as an mpint.
type exchangeKex struct {
	hash      crypto.Hash
	kem       kemScheme // nil for a purely classical exchange
	classical classicalExchange
}

func (k *exchangeKex) secret(kemShared, classical []byte) []byte {
	if k.kem == nil {
		n := new(big.Int).SetBytes(classical)
		out := make([]byte, intLength(n))
		marshalInt(out, n)
		return out
	}
	h := k.hash.New()
	h.Write(kemShared)
	h.Write(classical)
	sum := h.Sum(nil)
	out := make([]byte, stringLength(len(sum)))
	marshalString(out, sum)
	return out
}

func (k *exchangeKex) exchangeHash(magics *handshakeMagics, hostKey, clientPub, serverPub, secret []byte) []byte {
	h := k.hash.New()
	magics.write(h)
	writeString(h, hostKey)
	writeString(h, clientPub)
	writeString(h, serverPub)
	h.Write(secret)
	return h.Sum(nil)
}

func (k *exchangeKex) Client(c packetConn, rand io.Reader, magics *handshakeMagics) (*kexResult, error) {
	var pub []byte
	var decapsulate func([]byte) ([]byte, error)
	kemSize := 0
	if k.kem != nil {
		p, d, err := k.kem.generate(rand)
		if err != nil {
			return nil, err
		}
		pub, decapsulate, kemSize = append(pub, p...), d, k.kem.ciphertextSize()
	}
	cPub, shared, err := k.classical.generate(rand)
	if err != nil {
		return nil, err
	}
	pub = append(pub, cPub...)
	if err := c.writePacket(Marshal(&kexECDHInitMsg{pub})); err != nil {
		return nil, err
	}
	packet, err := c.readPacket()
	if err != nil {
		return nil, err
	}
	var reply kexECDHReplyMsg
	if err = Unmarshal(packet, &reply); err != nil {
		return nil, err
	}
	if len(reply.EphemeralPubKey) != kemSize+k.classical.publicSize() {
		return nil, errors.New("ssh: peer's key exchange public value has wrong length")
	}
	var kemShared []byte
	if k.kem != nil {
		if kemShared, err = decapsulate(reply.EphemeralPubKey[:kemSize]); err != nil {
			return nil, err
		}
	}
	classical, err := shared(reply.EphemeralPubKey[kemSize:])
	if err != nil {
		return nil, fmt.Errorf("ssh: peer's key exchange public value is not valid: %w", err)
	}
	K := k.secret(kemShared, classical)
	return &kexResult{
		H:         k.exchangeHash(magics, reply.HostKey, pub, reply.EphemeralPubKey, K),
		K:         K,
		HostKey:   reply.HostKey,
		Signature: reply.Signature,
		Hash:      k.hash,
	}, nil
}

func (k *exchangeKex) Server(c packetConn, rand io.Reader, magics *handshakeMagics, priv AlgorithmSigner, algo string) (*kexResult, error) {
	packet, err := c.readPacket()
	if err != nil {
		return nil, err
	}
	var init kexECDHInitMsg
	if err = Unmarshal(packet, &init); err != nil {
		return nil, err
	}
	kemSize := 0
	if k.kem != nil {
		kemSize = k.kem.publicSize()
	}
	if len(init.ClientPubKey) != kemSize+k.classical.publicSize() {
		return nil, errors.New("ssh: peer's key exchange public value has wrong length")
	}
	var pub, kemShared []byte
	if k.kem != nil {
		ct, s, err := k.kem.encapsulate(rand, init.ClientPubKey[:kemSize])
		if err != nil {
			return nil, err
		}
		pub, kemShared = append(pub, ct...), s
	}
	cPub, shared, err := k.classical.generate(rand)
	if err != nil {
		return nil, err
	}
	pub = append(pub, cPub...)
	classical, err := shared(init.ClientPubKey[kemSize:])
	if err != nil {
		return nil, err
	}
	K := k.secret(kemShared, classical)
	hostKey := priv.PublicKey().Marshal()
	H := k.exchangeHash(magics, hostKey, init.ClientPubKey, pub, K)
	sig, err := signAndMarshal(priv, rand, H, algo)
	if err != nil {
		return nil, err
	}
	if err := c.writePacket(Marshal(&kexECDHReplyMsg{EphemeralPubKey: pub, HostKey: hostKey, Signature: sig})); err != nil {
		return nil, err
	}
	return &kexResult{H: H, K: K, HostKey: hostKey, Signature: sig, Hash: k.hash}, nil
}
