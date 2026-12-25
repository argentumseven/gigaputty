// Package otp makes the one-time codes of authenticator apps (RFC 6238).
package otp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Key is the shared secret behind the codes.
type Key struct {
	secret []byte
	digits int
	period int64
	hash   func() hash.Hash
	Issuer string
	User   string
}

var errSecret = errors.New("this is neither a secret of letters and the digits 2 to 7, nor an otpauth:// link")

// Parse reads what a server shows next to its QR code: the secret itself, or
// the otpauth:// link in it.
func Parse(text string) (*Key, error) {
	k := &Key{digits: 6, period: 30, hash: sha1.New}
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(strings.ToLower(text), "otpauth:") {
		return k, k.setSecret(text)
	}
	u, err := url.Parse(text)
	if err != nil {
		return nil, errSecret // the error of the package would show the secret
	}
	if !strings.EqualFold(u.Host, "totp") {
		return nil, errors.New("only codes that change with the time (totp) are supported")
	}
	q := u.Query()
	k.Issuer = q.Get("issuer")
	label := strings.TrimPrefix(u.Path, "/")
	if a, b, ok := strings.Cut(label, ":"); ok {
		label = strings.TrimSpace(b)
		if k.Issuer == "" {
			k.Issuer = a
		}
	}
	k.User = label
	if v := q.Get("digits"); v != "" {
		if k.digits, err = strconv.Atoi(v); err != nil || k.digits < 6 || k.digits > 8 {
			return nil, errors.New("codes have 6 to 8 digits")
		}
	}
	if v := q.Get("period"); v != "" {
		if k.period, err = strconv.ParseInt(v, 10, 32); err != nil || k.period < 10 || k.period > 600 {
			return nil, errors.New("this period is not supported")
		}
	}
	switch strings.ToUpper(q.Get("algorithm")) {
	case "", "SHA1":
	case "SHA256":
		k.hash = sha256.New
	case "SHA512":
		k.hash = sha512.New
	default:
		return nil, errors.New("this algorithm is not supported")
	}
	return k, k.setSecret(q.Get("secret"))
}

func (k *Key) setSecret(s string) error {
	s = strings.ToUpper(strings.NewReplacer(" ", "", "-", "", "=", "").Replace(s))
	b, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(s)
	if err != nil {
		return errSecret
	}
	if len(b) < 10 {
		return errors.New("this secret is too short, copy all of it")
	}
	k.secret = b
	return nil
}

// Code is a one-time code with the number of its time slot. A server accepts
// each slot once.
type Code struct {
	Text  string
	Slot  int64
	Until time.Time
}

// At returns the code for a time.
func (k *Key) At(t time.Time) Code {
	slot := t.Unix() / k.period
	m := hmac.New(k.hash, k.secret)
	binary.Write(m, binary.BigEndian, uint64(slot))
	sum := m.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[len(sum)-1]&15:]) & 0x7fffffff
	mod := uint32(1)
	for range k.digits {
		mod *= 10
	}
	return Code{Text: fmt.Sprintf("%0*d", k.digits, n%mod), Slot: slot, Until: time.Unix((slot+1)*k.period, 0)}
}
