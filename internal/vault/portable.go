package vault

import (
	"bytes"
	"errors"
	"fmt"

	"golang.org/x/crypto/argon2"
)

// Portable files use a separate salt and passphrase, never the local keyring.
// The fixed costs are part of the format, not supplied by the input file.
const portableHeader = "GigaPuTTY portable 1\n"

func SealPortable(pass string, plain []byte) ([]byte, error) {
	if len(pass) < MinPassphraseLength {
		return nil, fmt.Errorf("use a passphrase of at least %d characters", MinPassphraseLength)
	}
	salt := random()
	key := argon2.IDKey([]byte(pass), salt, 3, 64*1024, 4, 32)
	defer clear(key)
	header := append([]byte(portableHeader), salt...)
	body, err := seal(key, plain, header)
	if err != nil {
		return nil, err
	}
	return append(header, body...), nil
}

func OpenPortable(pass string, data []byte) ([]byte, error) {
	const offset = len(portableHeader) + 32
	if !bytes.HasPrefix(data, []byte(portableHeader)) || len(data) < offset+40 {
		return nil, errors.New("this is not an encrypted GigaPuTTY configuration")
	}
	key := argon2.IDKey([]byte(pass), data[len(portableHeader):offset], 3, 64*1024, 4, 32)
	defer clear(key)
	plain, err := unseal(key, data[offset:], data[:offset])
	if err != nil {
		return nil, errors.New("incorrect passphrase or damaged configuration")
	}
	return plain, nil
}
