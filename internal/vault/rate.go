package vault

import (
	"crypto/rand"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/trustelem/zxcvbn"
)

// Rating tells how well a passphrase withstands guessing.
type Rating struct {
	OK    bool    `json:"ok"`
	Share float64 `json:"share"` // of what is needed, up to 1
	Text  string  `json:"text"`
}

const (
	leastLength  = 12
	leastGuesses = 14 // as a power of ten
)

// Rate estimates how many guesses a passphrase needs from someone who knows
// common passwords, names, words, dates and keyboard patterns.
func Rate(pass string) Rating {
	n := utf8.RuneCountInString(pass)
	if n == 0 {
		return Rating{Text: fmt.Sprintf("Four or five words that do not belong together are good, %d characters or more.", leastLength)}
	}
	look := pass
	if len(look) > 100 { // the estimate takes long for long texts
		look = look[:100]
	}
	power := math.Log10(max(1, zxcvbn.PasswordStrength(look, []string{"gigaputty", "putty", "vault", "passphrase", "cisco", "juniper", "admin", "network", "switch", "router"}).Guesses))
	r := Rating{Share: min(1, power/leastGuesses)}
	switch {
	case n < leastLength:
		r.Share = min(r.Share, 0.9*float64(n)/leastLength)
		r.Text = fmt.Sprintf("Too short. It needs %d characters or more.", leastLength)
	case power < leastGuesses:
		r.Text = "Too easy to guess. Add a word that does not belong to the others."
	default:
		r.OK, r.Text = true, "Hard to guess."
	}
	return r
}

// Suggest makes a passphrase of 100 random bits, without characters that look
// alike.
func Suggest() string {
	const letters = "abcdefghijkmnpqrstuvwxyz23456789" // 32 of them
	b := make([]byte, 20)
	rand.Read(b)
	out := make([]byte, 0, 24)
	for i, c := range b {
		if i > 0 && i%5 == 0 {
			out = append(out, '-')
		}
		out = append(out, letters[c&31])
	}
	return string(out)
}
