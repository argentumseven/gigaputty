package desktop

import (
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/vault"
)

// Only new passphrases use these checks. An existing profile can always
// be unlocked with the passphrase used to protect it.
func passphraseProblem(r vault.Rating, pass, again string) string {
	switch {
	case !r.OK:
		return r.Text
	case again == "":
		return "Repeat the passphrase to confirm it."
	case pass != again:
		return "The two passphrases do not match."
	default:
		return ""
	}
}

// Rate a new passphrase by the rules in force. STIG hardening needs a longer one.
func (u *UI) rate(pass string) vault.Rating { return vault.RateFor(pass, u.leastPassphrase()) }
func (u *UI) leastPassphrase() int {
	if u.security.Strict() {
		return vault.StrictLength
	}
	return vault.MinPassphraseLength
}

// Keep the requirements visible while typing. Neither the guidance nor
// the disabled button's tooltip includes any part of the user's input.
func (f *form) passphraseFeedback(r vault.Rating, pass, again string, made bool) {
	has, least := vault.MakeupOf(pass), f.UI.leastPassphrase()
	match := pass != "" && pass == again
	mismatch := again != "" && !strings.HasPrefix(pass, again)
	f.box(func(f *form) {
		f.gap = 6
		check := func(text string, ok, warn bool) cell {
			return flex(1, 138, func(f *form) {
				y := f.next(18)
				col := f.sub
				switch {
				case ok:
					col = f.up
					f.icon("check", f.x, y+1, 16, col)
				case warn:
					col = f.warn
					f.icon("x", f.x, y+1, 16, col)
				default:
					f.outline(f.x+3, y+4, 10, 10, 5, f.base, f.border)
				}
				f.small(f.x+19, y, f.w-19, 18, col, text)
			})
		}
		length := fmt.Sprintf("At least %d characters", least)
		if has.Length >= least {
			length = fmt.Sprintf("%d characters (min. %d)", has.Length, least)
		} else if has.Length > 0 {
			length = fmt.Sprintf("%d of %d characters", has.Length, least)
		}
		f.row(
			check(length, has.Length >= least, false),
			check("Uppercase letter", has.Upper, false),
			check("Lowercase letter", has.Lower, false),
		)
		f.row(
			check("Number", has.Number, false),
			check("Symbol", has.Symbol, false),
			check(firstIf(match, "Entries match", firstIf(mismatch, "Entries differ", "Repeat exactly")), match, mismatch),
		)
		switch { // one line, so that the fields below stay where they are
		case made:
			f.plain("Save the suggestion in your password manager, then type it again.")
		case pass == "":
			f.plain("Words, names and spaces are allowed. A space does not count as a symbol.")
		case !r.OK:
			f.plain(r.Text)
		case mismatch:
			f.warns("The two passphrases do not match.")
		case !match && again != "":
			f.plain("Finish typing the second passphrase.")
		case !match && r.Hint != "":
			f.plain(r.Hint)
		case !match:
			f.plain("Repeat the passphrase below to confirm it.")
		default:
			f.says(f.up, "All requirements met.")
		}
	})
}
