package vault

import (
	"fmt"
	"strings"
	"unicode"
)

// StrictLength is for the stricter preset. The kinds of characters are the same.
const StrictLength = 15

// Makeup is what the rules for a new passphrase go by. Words and names are not
// among them.
type Makeup struct {
	Length                       int
	Upper, Lower, Number, Symbol bool
}

func MakeupOf(pass string) (m Makeup) {
	for _, r := range pass {
		m.Length++
		switch {
		case unicode.IsUpper(r):
			m.Upper = true
		case unicode.IsLower(r):
			m.Lower = true
		case unicode.IsDigit(r):
			m.Number = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			m.Symbol = true
		}
	}
	return m
}

func (m Makeup) kinds() (n int) {
	for _, has := range []bool{m.Upper, m.Lower, m.Number, m.Symbol} {
		if has {
			n++
		}
	}
	return n
}

// lacks tells what is missing, or nothing.
func (m Makeup) lacks(least int) string {
	var list []string
	switch n := least - m.Length; {
	case n == 1:
		list = append(list, "1 more character")
	case n > 1:
		list = append(list, fmt.Sprintf("%d more characters", n))
	}
	for _, k := range []struct {
		has  bool
		name string
	}{{m.Upper, "an uppercase letter"}, {m.Lower, "a lowercase letter"}, {m.Number, "a number"}, {m.Symbol, "a symbol"}} {
		if !k.has {
			list = append(list, k.name)
		}
	}
	if len(list) == 0 {
		return ""
	}
	text := list[len(list)-1]
	if len(list) > 1 {
		text = strings.Join(list[:len(list)-1], ", ") + " and " + text
	}
	return "The passphrase needs " + text + "."
}

// Check composition only for the stricter preset. Do not retain a password
// verifier, the actual length or individual character classes.
func StrongEnough(pass string) bool       { return MakeupOf(pass).lacks(StrictLength) == "" }
func (p *Profile) StrongPassphrase() bool { return p.HasPassphrase() && p.strong.Load() }
