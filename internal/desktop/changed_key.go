package desktop

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/xssh/knownhosts"
)

// plainHost is an address that means nothing to a shell.
var plainHost = regexp.MustCompile(`^[\w.:\[\]-]+$`)

func (f *form) shownCertificate(x *transport.ServerCertificate) {
	if x == nil {
		return
	}
	f.box(func(f *form) {
		day := func(n int64) string { return time.Unix(n, 0).Format("Jan 2, 2006") }
		f.plain(fmt.Sprintf("It shows a certificate for %s, signed by %s, valid from %s to %s.", first(strings.Join(x.Names, ", "), x.Subject), x.Issuer, day(x.From), day(x.Until)))
		f.warns(sentence(x.Problem))
	})
}

// changedKey warns about a server with another key than the trusted one. The old
// and the new key stand below each other. Going on takes a statement that the
// change is expected, and then a button. App refuses an answer that does not
// name the key on screen.
func (u *UI) changedKey(d *dialog, v transport.HostKeyQuestion, whose func(*form), reply func(any) error) {
	// A key of another type does not take the place of the old one.
	// One in the OpenSSH file of the user stays there.
	same := func(k string) bool { return strings.HasPrefix(k, v.KeyType+" ") }
	replaces := slices.ContainsFunc(v.Known, func(k string) bool { return same(k) && !slices.Contains(v.Outside, k) })
	outside := slices.ContainsFunc(v.Outside, same)
	d.title = "The key of " + v.Host + " has changed"
	d.safe = true
	expected, help := false, false
	d.foot = []btn{{name: "Connect once", needs: true, tip: "Keeps the old key and does not save the new one", fn: func() {
		if err := reply(app.KeyAnswer{Decision: transport.Once, Fingerprint: v.SHA256}); err != nil {
			d.problem = err.Error()
			return
		}
		u.finish(d)
	}}}
	d.ok(firstIf(replaces, "Replace old key", "Trust new key"), func() error {
		return reply(app.KeyAnswer{Decision: transport.Always, Fingerprint: v.SHA256})
	})
	d.ready = func() string {
		return firstIf(expected, "", "Say first that you know why the key changed.")
	}
	d.body = func(f *form) {
		whose(f)
		f.plain("The connection stopped before sign-in. No password was sent.")
		f.frameBox(f.border, func(f *form) {
			f.gap = 6
			for _, k := range v.Known {
				kind, sum, _ := strings.Cut(k, " ")
				f.tagged("OLD KEY", f.sub, "Trusted until now, "+kind+firstIf(slices.Contains(v.Outside, k), ", in ~/.ssh/known_hosts", ""))
				f.codeIn(f.sub, sum)
			}
		})
		f.frameBox(f.warn, func(f *form) {
			f.gap = 6
			f.tagged("NEW KEY", f.warn, "Shown by the server now, "+v.KeyType+firstIf(v.Bits > 0, " with "+digits(v.Bits)+" bits", ""))
			f.code(v.SHA256)
		})
		f.shownCertificate(v.Certificate)
		f.warns(v.Weak)
		f.plain("This is normal after a device was replaced, reset or reinstalled. Otherwise something else may be answering in its place.")
		f.toggled("I know why this key changed", expected, func(on bool) { expected, d.sure = on, on })
		switch {
		case !expected:
			f.note("Leave this off if you are not sure, and ask whoever looks after the device.")
		case outside:
			f.note(firstIf(replaces, "Replace old key", "Trust new key") + " saves the new key in your profile. Connect once changes nothing.")
			f.note("GigaPuTTY does not change your ~/.ssh/known_hosts. The old key stays trusted until you remove it there" + firstIf(plainHost.MatchString(v.Host), ":", "."))
			if plainHost.MatchString(v.Host) {
				f.code(`ssh-keygen -R "` + knownhosts.Normalize(v.Host) + `"`)
			}
		case replaces:
			f.note("Replace old key saves the new key in your profile and deletes the old one. Connect once changes nothing.")
		default:
			f.note("Trust new key saves it in your profile. The old key is of another type and stays. Connect once changes nothing.")
		}
		f.fold("How to check the new key", help, func() { help = !help })
		if help {
			f.note("Compare the new key with the fingerprint on the device's own console, or ask its owner over another channel.")
			if v.Show != "" {
				f.note("On a server with OpenSSH, this command shows it:")
				f.code(v.Show)
			}
			if v.MD5 != "" {
				f.note("Older devices show the MD5 fingerprint instead:")
				f.code(v.MD5)
			}
		}
	}
}

// tagged is a line with a colored label in front.
func (f *form) tagged(tag string, col ink, text string) {
	y := f.next(20)
	w := f.textW(tag) + 14
	f.canvas.box(f.x, y, w, 20, 4, blend(f.panel, col, .28))
	f.strong(f.x+7, y, w, 20, blend(col, f.fg, .55), tag)
	f.small(f.x+w+10, y, f.w-w-10, 20, f.sub, text)
}
