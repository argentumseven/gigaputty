package vault

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"

	"github.com/trustelem/zxcvbn"
)

// Rating tells what a new passphrase still needs.
type Rating struct {
	OK    bool    `json:"ok"`
	Share float64 `json:"share"` // of what is needed, up to 1
	Text  string  `json:"text"`
	Hint  string  `json:"hint,omitempty"` // why it can be guessed, which is no reason to refuse it
}

const (
	MinPassphraseLength = 15 // as STIG hardening needs, which comes after the passphrase
	leastGuesses        = 14 // as a power of ten; with fewer there is a hint
)

// meets is the check on a new passphrase: a length and four kinds of characters.
// Unlike the estimate it makes no copies. The text has no part of the passphrase.
func meets(pass string) error {
	if !utf8.ValidString(pass) {
		return errors.New("Invalid text. Retype the passphrase or paste it as UTF-8.")
	}
	if pass == "" {
		return fmt.Errorf("Enter a passphrase of at least %d characters with an uppercase letter, a lowercase letter, a number and a symbol.", MinPassphraseLength)
	}
	if why := MakeupOf(pass).lacks(); why != "" {
		return errors.New(why)
	}
	return nil
}

// Rate is the guidance while typing. It has the same rules, and a hint about a
// passphrase that is easy to guess.
func Rate(pass string) Rating {
	if err := meets(pass); err != nil {
		m := MakeupOf(pass)
		if !utf8.ValidString(pass) {
			m = Makeup{}
		}
		return Rating{Share: .495 * (min(1, float64(m.Length)/MinPassphraseLength) + float64(m.kinds())/4), Text: err.Error()}
	}
	r := Rating{OK: true, Share: 1, Text: "Length and character requirements met."}
	apart(func() { // the estimate makes copies of parts of it
		if ok, why := hardToGuess(pass); !ok {
			r.Hint = why
		}
	})
	return r
}

// hardToGuess is an estimate, for advice. It says what makes a passphrase
// predictable.
func hardToGuess(pass string) (ok bool, why string) {
	// Bound the estimator's work without splitting UTF-8 characters. For
	// long pastes, also consider a strong ending after a predictable prefix.
	// Encryption always uses the full passphrase.
	const limit = 100
	if len(pass) <= limit {
		ok, why, _ = strength(pass)
		return ok, why
	}
	end := limit
	for !utf8.RuneStart(pass[end]) {
		end--
	}
	ok, why, power := strength(pass[:end])
	if !ok {
		start := len(pass) - limit
		for !utf8.RuneStart(pass[start]) {
			start++
		}
		if tailOK, tail, more := strength(pass[start:]); tailOK || more > power {
			return tailOK, tail
		}
	}
	return ok, why
}

func strength(pass string) (ok bool, why string, power float64) {
	result := zxcvbn.PasswordStrength(pass, []string{"gigaputty", "putty", "vault", "passphrase", "cisco", "juniper", "admin", "network", "switch", "router"})
	power = math.Log10(max(1, result.Guesses))
	// zxcvbn assigns only one decimal digit per character to an unmatched
	// string. A fixed 10^14 cutoff would warn about every random string of
	// 12 or 13 characters, even at the library's highest strength rating.
	unmatched := len(result.Sequence) == 1 && result.Sequence[0].Pattern == "bruteforce"
	if power >= leastGuesses || (unmatched && result.Score == 4) {
		return true, "", power
	}
	return false, strengthAdvice(result), power
}

// Explain the most prominent recognized pattern without exposing any
// passphrase fragments in a message, tooltip or log.
func strengthAdvice(result zxcvbn.Result) string {
	what := ""
	longest := 0
	for _, m := range result.Sequence {
		n := utf8.RuneCountInString(m.Token)
		if n <= longest || m.Pattern == "bruteforce" {
			continue
		}
		longest = n
		switch m.Pattern {
		case "repeat":
			what = "repeated text"
		case "sequence":
			what = "consecutive letters or digits"
		case "spatial":
			what = "a keyboard pattern"
		case "date", "regex":
			what = "a date or year"
		case "dictionary":
			switch m.DictionaryName {
			case "user_inputs":
				what = "a networking term"
			case "passwords":
				what = "a common password"
			case "male_names", "female_names", "surnames":
				what = "a common name"
			default:
				what = "common words"
			}
		}
	}
	if what == "" {
		return "Allowed. A longer one is harder to guess."
	}
	return "Allowed, but " + what + " can make it easier to guess. Longer is safer."
}

// Suggest makes a passphrase of 100 random bits, without characters that look
// alike. All kinds of characters are in it, and most of it types without Shift.
func Suggest() string {
	const letters = "abcdefghijkmnpqrstuvwxyz23456789" // 32 of them
	b := make([]byte, 20)
	for {
		rand.Read(b)
		out := make([]byte, 0, 24)
		upper := false
		for i, c := range b {
			if i > 0 && i%5 == 0 {
				out = append(out, '-')
			}
			c = letters[c&31]
			if !upper && c >= 'a' && c != 'i' { // I looks like l
				c, upper = c-'a'+'A', true
			}
			out = append(out, c)
		}
		if s := string(out); StrongEnough(s) {
			return s
		}
	}
}
