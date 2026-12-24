package ssh

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/des"

	"golang.org/x/crypto/blowfish"
	"golang.org/x/crypto/cast5"
	"golang.org/x/crypto/twofish"
)

// Legacy ciphers. None of these are offered unless explicitly configured.
const (
	InsecureCipherAES192CBC     = "aes192-cbc"
	InsecureCipherAES256CBC     = "aes256-cbc"
	InsecureCipherRijndaelCBC   = "rijndael-cbc@lysator.liu.se"
	InsecureCipherTripleDESCTR  = "3des-ctr"
	InsecureCipherBlowfishCBC   = "blowfish-cbc"
	InsecureCipherBlowfishCTR   = "blowfish-ctr"
	InsecureCipherCAST128CBC    = "cast128-cbc"
	InsecureCipherCAST128CTR    = "cast128-ctr"
	InsecureCipherTwofishCBC    = "twofish-cbc"
	InsecureCipherTwofish128CBC = "twofish128-cbc"
	InsecureCipherTwofish192CBC = "twofish192-cbc"
	InsecureCipherTwofish256CBC = "twofish256-cbc"
	InsecureCipherTwofish128CTR = "twofish128-ctr"
	InsecureCipherTwofish192CTR = "twofish192-ctr"
	InsecureCipherTwofish256CTR = "twofish256-ctr"
	InsecureCipherDESCBC        = "des-cbc"
	InsecureCipherDESCBCSSH     = "des-cbc@ssh.com"
)

type blockFunc func(key []byte) (cipher.Block, error)

func cbcMode(newBlock blockFunc) func(key, iv, macKey []byte, algs DirectionAlgorithms) (packetCipher, error) {
	return func(key, iv, macKey []byte, algs DirectionAlgorithms) (packetCipher, error) {
		b, err := newBlock(key)
		if err != nil {
			return nil, err
		}
		return newCBCCipher(b, key, iv, macKey, algs)
	}
}

func ctrMode(newBlock blockFunc) func(key, iv, macKey []byte, algs DirectionAlgorithms) (packetCipher, error) {
	return streamCipherMode(0, func(key, iv []byte) (cipher.Stream, error) {
		b, err := newBlock(key)
		if err != nil {
			return nil, err
		}
		return cipher.NewCTR(b, iv), nil
	})
}

func registerCiphersExt() {
	bf := func(k []byte) (cipher.Block, error) { return blowfish.NewCipher(k) }
	cast := func(k []byte) (cipher.Block, error) { return cast5.NewCipher(k) }
	two := func(k []byte) (cipher.Block, error) { return twofish.NewCipher(k) }
	for name, m := range map[string]*cipherMode{
		InsecureCipherAES192CBC:     {24, aes.BlockSize, cbcMode(aes.NewCipher)},
		InsecureCipherAES256CBC:     {32, aes.BlockSize, cbcMode(aes.NewCipher)},
		InsecureCipherRijndaelCBC:   {32, aes.BlockSize, cbcMode(aes.NewCipher)},
		InsecureCipherTripleDESCTR:  {24, des.BlockSize, ctrMode(des.NewTripleDESCipher)},
		InsecureCipherBlowfishCBC:   {16, blowfish.BlockSize, cbcMode(bf)},
		InsecureCipherBlowfishCTR:   {32, blowfish.BlockSize, ctrMode(bf)},
		InsecureCipherCAST128CBC:    {16, cast5.BlockSize, cbcMode(cast)},
		InsecureCipherCAST128CTR:    {16, cast5.BlockSize, ctrMode(cast)},
		InsecureCipherTwofishCBC:    {32, twofish.BlockSize, cbcMode(two)},
		InsecureCipherTwofish128CBC: {16, twofish.BlockSize, cbcMode(two)},
		InsecureCipherTwofish192CBC: {24, twofish.BlockSize, cbcMode(two)},
		InsecureCipherTwofish256CBC: {32, twofish.BlockSize, cbcMode(two)},
		InsecureCipherTwofish128CTR: {16, twofish.BlockSize, ctrMode(two)},
		InsecureCipherTwofish192CTR: {24, twofish.BlockSize, ctrMode(two)},
		InsecureCipherTwofish256CTR: {32, twofish.BlockSize, ctrMode(two)},
		InsecureCipherDESCBC:        {8, des.BlockSize, cbcMode(des.NewCipher)},
		InsecureCipherDESCBCSSH:     {8, des.BlockSize, cbcMode(des.NewCipher)},
	} {
		cipherModes[name] = m
	}
}
