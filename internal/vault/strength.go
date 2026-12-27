package vault

import (
	"unicode"
	"unicode/utf8"
)

// Check composition only for the stricter preset. Do not retain a password
// verifier, the actual length or individual character classes.
func StrongEnough(pass string) bool {
	var upper, lower, digit, special bool
	for _, r := range pass {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			special = true
		}
	}
	return utf8.RuneCountInString(pass) >= 15 && upper && lower && digit && special
}
func (p *Profile) StrongPassphrase() bool { return p.HasPassphrase() && p.strong.Load() }
