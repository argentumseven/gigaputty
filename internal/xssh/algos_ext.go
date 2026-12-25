package ssh

import (
	"crypto/fips140"
	"fmt"
	"slices"
	"strings"
)

// GexLegacyMinBits may be used as Config.GexMinBits to accept the 1024-bit
// groups that very old servers hand out.
const GexLegacyMinBits = 1024

// UnsupportedVersionError is returned when the server does not speak SSH-2.
type UnsupportedVersionError struct{ Version string }

func (e *UnsupportedVersionError) Error() string {
	return fmt.Sprintf("ssh: server only supports protocol version 1 (%q)", e.Version)
}

// checkServerVersion accepts "SSH-2.0-" and the "SSH-1.99-" compatibility form.
func checkServerVersion(v []byte) error {
	s := string(v)
	if strings.HasPrefix(s, "SSH-1.") && !strings.HasPrefix(s, "SSH-1.99-") {
		return &UnsupportedVersionError{Version: s}
	}
	return nil
}

func init() {
	if fips140.Enabled() {
		return
	}
	registerKexExt()
	registerCiphersExt()
	registerMACsExt()

	supportedKexAlgos = []string{
		KeyExchangeMLKEM768X25519,
		KeyExchangeSNTRUP761X25519,
		KeyExchangeSNTRUP761X25519OpenSSH,
		KeyExchangeMLKEM1024P384,
		KeyExchangeMLKEM768P256,
		KeyExchangeCurve25519,
		KeyExchangeCurve448,
		KeyExchangeECDHP256,
		KeyExchangeECDHP384,
		KeyExchangeECDHP521,
		KeyExchangeDH16SHA512,
		KeyExchangeDH18SHA512,
		KeyExchangeDH17SHA512,
		KeyExchangeDH15SHA512,
		KeyExchangeDHGEXSHA256,
		KeyExchangeDH14SHA256,
	}
	defaultKexAlgos = supportedKexAlgos
	insecureKexAlgos = []string{
		InsecureKeyExchangeDHGEXSHA1,
		InsecureKeyExchangeDH14SHA1,
		InsecureKeyExchangeDH1SHA1,
	}
	supportedCiphers = []string{
		CipherChaCha20Poly1305,
		CipherAES256GCM,
		CipherAES128GCM,
		CipherAES256CTR,
		CipherAES192CTR,
		CipherAES128CTR,
	}
	defaultCiphers = supportedCiphers
	insecureCiphers = []string{
		InsecureCipherAES256CBC, InsecureCipherRijndaelCBC, InsecureCipherAES192CBC, InsecureCipherAES128CBC,
		InsecureCipherTwofish256CTR, InsecureCipherTwofish192CTR, InsecureCipherTwofish128CTR,
		InsecureCipherTwofish256CBC, InsecureCipherTwofishCBC, InsecureCipherTwofish192CBC, InsecureCipherTwofish128CBC,
		InsecureCipherTripleDESCTR, InsecureCipherTripleDESCBC,
		InsecureCipherBlowfishCTR, InsecureCipherBlowfishCBC,
		InsecureCipherCAST128CTR, InsecureCipherCAST128CBC,
		InsecureCipherRC4256, InsecureCipherRC4128, InsecureCipherRC4,
		InsecureCipherDESCBC, InsecureCipherDESCBCSSH,
	}
	supportedMACs = []string{
		HMACSHA256ETM, HMACSHA512ETM, UMAC128ETM,
		HMACSHA256, HMACSHA512, UMAC128,
	}
	defaultMACs = supportedMACs
	insecureMACs = []string{
		HMACSHA1ETM, HMACSHA1, UMAC64ETM, UMAC64,
		InsecureHMACRIPEMD160ETM, InsecureHMACRIPEMD160, InsecureHMACRIPEMD160Old,
		InsecureHMACSHA196ETM, InsecureHMACSHA196,
		InsecureHMACMD5ETM, InsecureHMACMD5, InsecureHMACMD596ETM, InsecureHMACMD596,
	}
	supportedHostKeyAlgos = append(supportedHostKeyAlgos, KeyAlgoED448, X509AlgoECDSA256, X509AlgoECDSA384, X509AlgoECDSA521, X509AlgoRSA2048)
	defaultHostKeyAlgos = append(defaultHostKeyAlgos, KeyAlgoED448)
	insecureHostKeyAlgos = append(insecureHostKeyAlgos, InsecureKeyAlgoDSA, InsecureX509AlgoRSA)
	supportedPubKeyAuthAlgos = append(supportedPubKeyAuthAlgos, KeyAlgoED448)
	defaultPubKeyAuthAlgos = append(defaultPubKeyAuthAlgos, KeyAlgoED448)
	insecurePubKeyAuthAlgos = append(insecurePubKeyAuthAlgos, InsecureKeyAlgoDSA)
}

// withPeer adds the whole offer of the other side to a negotiation error.
func withPeer(err error, m *kexInitMsg) {
	e, ok := err.(*AlgorithmNegotiationError)
	if !ok {
		return
	}
	both := func(a, b []string) []string {
		out := slices.Clone(a)
		for _, x := range b {
			if !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
		return out
	}
	e.Peer = Algorithms{
		KeyExchanges: slices.Clone(m.KexAlgos), HostKeys: slices.Clone(m.ServerHostKeyAlgos),
		Ciphers: both(m.CiphersClientServer, m.CiphersServerClient), MACs: both(m.MACsClientServer, m.MACsServerClient),
	}
}

// NeedsMAC reports whether a cipher does not protect the data by itself.
func NeedsMAC(cipher string) bool { return !aeadCiphers[cipher] }
