package desktop

import (
	"fmt"
	"strings"
	"unicode/utf8"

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

// Keep the requirements visible while typing. Neither the guidance nor
// the disabled button's tooltip includes any part of the user's input.
func (f *form) passphraseFeedback(r vault.Rating, pass, again string, made bool) {
	n := utf8.RuneCountInString(pass)
	const minChars = vault.MinPassphraseLength
	enough := n >= minChars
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
		length := fmt.Sprintf("At least %d characters", minChars)
		if n > 0 && !enough {
			length = fmt.Sprintf("%d of %d characters", n, minChars)
		} else if enough {
			length = fmt.Sprintf("%d characters (min. %d)", n, minChars)
		}
		strength := firstIf(r.OK, "Strength passed", firstIf(enough, "Strength too low", "Strength check"))
		f.row(
			check(length, enough, false),
			check(strength, r.OK, enough && !r.OK),
			check(firstIf(match, "Entries match", firstIf(mismatch, "Entries differ", "Repeat exactly")), match, mismatch),
		)
		y := f.next(4)
		f.canvas.box(f.x, y, f.w, 4, 2, blend(f.panel, f.fg, .15))
		f.canvas.box(f.x, y, int(float64(f.w)*r.Share), 4, 2, firstInk(r.OK, f.up, f.warn))
		switch {
		case made:
			f.plain("Save the suggestion in your password manager, then type it again.")
		case pass == "":
			f.plain("Use unrelated words. Avoid common passwords, dates, sequences and repeats.")
		case !r.OK:
			f.warns(r.Text)
		case mismatch:
			f.warns("The two passphrases do not match.")
		case !match && again != "":
			f.plain("Finish typing the second passphrase.")
		case !match:
			f.plain("Repeat the passphrase below to confirm it.")
		default:
			f.says(f.up, "All requirements met.")
		}
		const more = "How strength works"
		f.row(
			flex(1, 220, func(f *form) { f.note("Spaces are allowed. No specific mix of character types is required.") }),
			fix(f.textW(more)+2, func(f *form) { f.link(more, f.UI.passphraseHelp) }),
		)
	})
}

func (u *UI) passphraseHelp() {
	d := u.show("How passphrase strength works")
	d.width, d.accept = 560, "Done"
	d.body = func(f *form) {
		f.head("Length and confirmation", "")
		f.plain(fmt.Sprintf("Enter at least %d characters, then repeat them exactly. Spaces count. Uppercase letters, numbers and symbols are optional.", vault.MinPassphraseLength))
		f.head("Offline strength check", "")
		f.plain("GigaPuTTY checks for common passwords, names, networking terms, dates, keyboard patterns, sequences and repeated text. Changing the capitalization or swapping letters for symbols can leave a recognizable pattern.")
		f.plain("A random string with no detected pattern can pass at 12 characters. When a pattern is detected, the checker requires an estimate of at least 100 trillion guesses. The estimate can be wrong.")
		f.head("Choosing a passphrase", "")
		f.plain("Try four or five unrelated words, or use a password manager to generate a unique password. For very long entries the checker samples both ends. Encryption uses the entire passphrase.")
	}
}
