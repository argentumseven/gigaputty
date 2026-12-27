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
	MinPassphraseLength = 12
	leastGuesses        = 14 // as a power of ten for combinations of recognized patterns
)

// Rate is used for both the live guidance and the final check on a new
// passphrase. Only generic advice leaves this function, never matched text.
func Rate(pass string) Rating {
	if !utf8.ValidString(pass) {
		return Rating{Text: "Invalid text. Retype the passphrase or paste it as UTF-8."}
	}
	n := utf8.RuneCountInString(pass)
	if n == 0 {
		return Rating{Text: fmt.Sprintf("Enter a passphrase of at least %d characters. Try four or five unrelated words.", MinPassphraseLength)}
	}
	if n < MinPassphraseLength {
		more := MinPassphraseLength - n
		unit := "characters"
		if more == 1 {
			unit = "character"
		}
		return Rating{
			Share: float64(n) / MinPassphraseLength * .5,
			Text:  fmt.Sprintf("Add %d more %s to the passphrase. The minimum is %d.", more, unit, MinPassphraseLength),
		}
	}

	// Bound the estimator's work without splitting UTF-8 characters. For
	// long pastes, also consider a strong ending after a predictable prefix.
	// Encryption always uses the full passphrase.
	const limit = 100
	if len(pass) <= limit {
		return strength(pass)
	}
	end := limit
	for !utf8.RuneStart(pass[end]) {
		end--
	}
	r := strength(pass[:end])
	if !r.OK {
		start := len(pass) - limit
		for !utf8.RuneStart(pass[start]) {
			start++
		}
		if tail := strength(pass[start:]); tail.Share > r.Share {
			return tail
		}
	}
	return r
}

func strength(pass string) Rating {
	result := zxcvbn.PasswordStrength(pass, []string{"gigaputty", "putty", "vault", "passphrase", "cisco", "juniper", "admin", "network", "switch", "router"})
	power := math.Log10(max(1, result.Guesses))
	// zxcvbn assigns only one decimal digit per character to an unmatched
	// string. A fixed 10^14 cutoff made our stated minimum impossible at
	// 12 or 13 characters, even at the library's highest strength rating.
	unmatched := len(result.Sequence) == 1 && result.Sequence[0].Pattern == "bruteforce"
	if power >= leastGuesses || (unmatched && result.Score == 4) {
		return Rating{OK: true, Share: 1, Text: "Length and strength requirements met."}
	}
	return Rating{Share: .5 + .49*power/leastGuesses, Text: strengthAdvice(result)}
}

// Explain the most prominent recognized pattern without exposing any
// passphrase fragments in a message, tooltip or log.
func strengthAdvice(result zxcvbn.Result) string {
	why := "Add another unrelated word or more random characters."
	longest := 0
	for _, m := range result.Sequence {
		n := utf8.RuneCountInString(m.Token)
		if n <= longest || m.Pattern == "bruteforce" {
			continue
		}
		longest = n
		switch m.Pattern {
		case "repeat":
			why = "Repeated text is predictable. Replace a repetition with an unrelated word."
		case "sequence":
			why = "Consecutive letters or digits are predictable. Replace the sequence with unrelated text."
		case "spatial":
			why = "A keyboard pattern was detected. Use unrelated words or random characters."
		case "date", "regex":
			why = "A date or year was detected. Replace it with an unrelated word."
		case "dictionary":
			switch m.DictionaryName {
			case "user_inputs":
				why = "A common app or networking term was detected. Add an unrelated word."
			case "passwords":
				why = "Part of this matches a common password. Add an unrelated word or more random characters."
			case "male_names", "female_names", "surnames":
				why = "A common name was detected. Add an unrelated word."
			default:
				why = "Common words make this predictable. Add another unrelated word."
			}
		}
	}
	return why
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
