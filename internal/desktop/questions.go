package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// ask shows a question of a connection, a macro or a script.
func (u *UI) ask(m map[string]any) {
	kind, id := m["kind"].(string), m["id"].(string)
	q := m["question"]
	name := ""
	if t := u.tabs[fmt.Sprint(m["tab"])]; t != nil {
		name = t.title()
	}
	reply := func(x any) error {
		raw, err := json.Marshal(x)
		if err != nil {
			return err
		}
		return u.a.Answer(id, raw)
	}
	d := u.show(name)
	d.askID = id
	d.cancel = func() { _ = reply(nil) }
	// give answers with a button beside the usual ones.
	give := func(name string, x any) btn {
		return btn{name: name, fn: func() {
			if d == u.top() {
				d.problem = ""
				if err := reply(x); err != nil {
					d.problem = err.Error()
					return
				}
				u.finish(d)
			}
		}}
	}
	// whose names the session unless the title does. The question can be about
	// a server on the way to it.
	whose := func(f *form) {
		if name != "" && !strings.Contains(d.title, name) {
			f.plain("For " + name)
		}
	}
	switch kind {
	case "hostkey":
		var v transport.HostKeyQuestion
		decode(q, &v)
		d.width, d.no = 650, "Do not connect"
		block := give("Revoke key", transport.Revoke)
		d.left = []btn{{name: "Block key…", danger: true, fn: func() {
			q := u.confirmDanger("Block the presented key?", blockScope+" This connection will be refused.", "Block and disconnect", block.fn)
			q.width, q.safe = 560, true
			q.body = withFingerprint(q.body, v.SHA256)
		}}}
		d.title = "First connection to " + v.Host
		text := "Verify the device fingerprint independently. Trust and connect saves this key in the current profile. Just this once leaves it unsaved."
		if v.Changed {
			d.title = "The key of " + v.Host + " has changed"
			text = "Verify the new fingerprint independently. Saving replaces the matching host, port and key type. Other key types stay trusted. Block key applies to the presented key."
			d.safe = true
			d.foot = []btn{give("Trust the new key", transport.Always), give("Just this once", transport.Once)}
		} else {
			d.foot = []btn{give("Just this once", transport.Once)}
			d.ok("Trust and connect", func() error { return reply(transport.Always) })
		}
		d.body = func(f *form) {
			whose(f)
			f.plain(text)
			f.box(func(f *form) {
				f.gap = 5
				f.code(strings.TrimSpace(v.KeyType + "  " + firstIf(v.Bits > 0, digits(v.Bits)+" bits", "")))
				f.code(v.SHA256)
				f.buttons(btn{name: "Copy fingerprint", fn: func() { u.copy(v.SHA256) }})
				if v.MD5 != "" {
					f.codeIn(f.sub, "MD5 "+v.MD5)
				}
				for _, k := range v.Known {
					f.codeIn(f.canvas.bad, "Before: "+k)
				}
			})
			if x := v.Certificate; x != nil {
				f.box(func(f *form) {
					day := func(n int64) string { return time.Unix(n, 0).Format("Jan 2, 2006") }
					f.plain(fmt.Sprintf("It shows a certificate for %s, signed by %s, valid from %s to %s.", first(strings.Join(x.Names, ", "), x.Subject), x.Issuer, day(x.From), day(x.Until)))
					f.warns(sentence(x.Problem))
				})
			}
			f.warns(v.Weak)
		}
	case "weak":
		var v transport.WeakQuestion
		decode(q, &v)
		d.width, d.no, d.safe = 560, "Do not connect", true
		d.title = v.Host + " needs " + firstIf(v.What == "obsolete encryption", v.What, "an obsolete "+v.What)
		if u.security.Strict() {
			d.title = "SSH maintenance exception"
			allow := give("Allow once", transport.Once)
			allow.danger = true
			d.foot = append(d.foot, allow)
		} else {
			if v.CanSave {
				d.foot = append(d.foot, give("Always for this session", transport.Always))
			}
			d.foot = append(d.foot, give("Just this once", transport.Once))
		}
		d.body = func(f *form) {
			if u.security.Strict() {
				f.code(v.Host)
				f.warns("This connection would use obsolete SSH algorithms outside the hardening preset. An attacker could read or change traffic, including passwords.")
				f.plain("Proceed only on a trusted maintenance network. The device must still prove its host key before sign-in. Approval applies to this terminal once. File transfers stay disabled.")
				f.caption("Requested algorithms")
			} else {
				f.plain("It offers nothing newer. Someone on the network between could read or change what is sent, passwords included. Nothing more than this is allowed:")
			}
			f.box(func(f *form) {
				f.gap = 4
				for _, x := range v.Offered {
					f.codeIn(f.warn, x)
				}
			})
		}
	case "secret":
		var v transport.SecretQuestion
		decode(q, &v)
		d.title = first(v.Title, name, "Sign in")
		value, save := "", false
		d.body = func(f *form) {
			whose(f)
			for _, n := range v.Notes {
				f.warns(n)
			}
			if v.Retry {
				f.fails(first(v.Wrong, "That was not accepted. Try again."))
			}
			f.text(firstIf(v.Prompt == d.title, "", first(v.Prompt, "Password")), &value, opt{secret: true})
			if v.CanSave {
				f.toggle(firstIf(u.profileKey != nil, "Save in this encrypted profile", "Keep it in the vault"), &save)
			}
		}
		d.ok("OK", func() error { return reply(map[string]any{"value": value, "save": save}) })
	case "login":
		var v transport.LoginQuestion
		decode(q, &v)
		d.title = "Sign in to " + first(name, v.Host)
		a := transport.LoginAnswer{Username: v.Suggest}
		d.body = func(f *form) {
			if name != "" && name != v.Host {
				f.codeIn(f.sub, v.Host)
			}
			f.text("User name", &a.Username, opt{mono: true})
			if v.Password {
				f.text("Password", &a.Password, opt{secret: true, hint: "Leave empty to use a key"})
			}
			if v.CanSave {
				f.toggle("Save the user name in this session", &a.SaveName)
			}
			if v.Password && a.Password != "" {
				f.toggle(firstIf(u.profileKey != nil, "Save password in this encrypted profile", "Keep the password in the vault"), &a.SavePassword)
			}
		}
		d.ready = func() string { return firstIf(strings.TrimSpace(a.Username) == "", "Enter a user name first.", "") }
		d.ok("Sign in", func() error { a.SavePassword = a.SavePassword && a.Password != ""; return reply(a) })
	case "challenge":
		var v transport.ChallengeQuestion
		decode(q, &v)
		d.title = first(v.Title, name, "Sign in")
		values := make([]string, len(v.Prompts))
		for i, p := range v.Prompts {
			values[i] = p.Value
		}
		d.body = func(f *form) {
			whose(f)
			for _, n := range v.Notes {
				f.warns(n)
			}
			f.plain(v.Instruction)
			for i, p := range v.Prompts {
				f.text(p.Text, &values[i], opt{secret: !p.Echo && p.Value == "", mono: p.Value != "", hint: firstIf(p.Stored, "The saved password", "")})
				if p.Value != "" {
					f.note("From the vault. A new one is taken when this one runs out.")
				}
			}
		}
		d.ok("OK", func() error { return reply(values) })
	case "macro":
		var list []macro.Question
		decode(q, &list)
		d.title = "Values for " + name
		if len(list) == 1 {
			d.title = list[0].Label
		}
		values, wrong := make([]string, len(list)), make([]string, len(list))
		for i, x := range list {
			values[i] = x.Default
			if values[i] == "" && len(x.Choices) > 0 {
				values[i] = x.Choices[0]
			}
		}
		d.body = func(f *form) {
			for i, x := range list {
				if len(list) == 1 {
					x.Label = "" // the title says it
				}
				if len(x.Choices) > 0 {
					var opts []option
					for _, c := range x.Choices {
						opts = append(opts, option{value: c, name: c})
					}
					f.pick(x.Label, &values[i], opts)
				} else {
					f.text(x.Label, &values[i], opt{secret: x.Secret, mono: true})
				}
				f.fails(wrong[i])
			}
		}
		d.ok("Send", func() error {
			out, bad := map[string]string{}, false
			for i, x := range list {
				wrong[i] = ""
				if x.Pattern != "" {
					wrong[i] = u.a.CheckAnswer(x.Pattern, values[i])
				}
				bad = bad || wrong[i] != ""
				out[x.Label] = values[i]
			}
			if bad {
				return errors.New("Look at the marked values again.")
			}
			return reply(out)
		})
	case "vault":
		var v struct{ Why, Problem string }
		decode(q, &v)
		u.unlockBody(d, v.Why, v.Problem, func(pass string) error { return reply(pass) })
	case "vault-new":
		var v struct{ Why, Problem string }
		decode(q, &v)
		d.title = firstIf(v.Why != "", "What protects the vault?", "What protects saved passwords?")
		d.width = 540
		p := u.protection()
		d.foot = []btn{give(firstIf(v.Why != "", "Not now", "Do not save the password"), map[string]bool{"no": true})}
		d.body = func(f *form) {
			f.plain(v.Why)
			f.fails(sentence(v.Problem))
			p.draw(f)
		}
		d.ready = p.missing
		d.ok("Create the vault", func() error { return reply(p.value()) })
	case "confirm":
		var v struct {
			Title, Text, Code, Ok, Template string
			Danger, Safe                    bool
		}
		decode(q, &v)
		d.title = first(v.Title, name, "Go on?")
		d.no, d.danger, d.safe = "No", v.Danger, v.Safe
		if v.Code != "" || v.Template != "" {
			d.width = 560
		}
		show := false
		d.body = func(f *form) {
			f.plain(v.Text)
			if v.Template != "" {
				f.toggle("Show saved macro", &show)
				if show {
					f.view("", v.Template, 110)
				}
			}
			if v.Code != "" {
				f.view("", v.Code, min(260, 30+18*(1+strings.Count(v.Code, "\n"))))
			}
		}
		d.cancel = func() { _ = reply(false) }
		d.ok(first(v.Ok, "Yes"), func() error { return reply(true) })
	case "wrong-line":
		var w app.Wrong
		decode(q, &w)
		u.wrongLine(d, name, w, give, reply)
	case "receive":
		var v struct{ Dir string }
		decode(q, &v)
		d.title, d.no = name+" sends files", "Refuse"
		d.body = func(f *form) {
			f.path("Save in", &v.Dir, "Save files in", pathDir)
		}
		d.ok("Receive", func() error { return reply(v.Dir) })
	case "send":
		d.title = name + " waits for files"
		d.body = func(f *form) { f.plain("The program on the other side asks for files over ZMODEM.") }
		d.stay = true
		d.ok("Choose files…", func() error {
			u.picker("Send files", "", false, true, false, func(paths []string) {
				if len(paths) > 0 {
					u.problem(reply(paths))
					u.finish(d)
				}
			})
			return nil
		})
	default:
		u.cancel()
	}
}

func (u *UI) dismissAsk(id string) {
	for _, d := range u.modal {
		if d.askID == id {
			u.finish(d)
			return
		}
	}
}

// parting tells where two texts are different: what is the same before and
// after, and the middle of each.
func parting(a, b string) (same, x, y, end string) {
	p, q := []rune(a), []rune(b)
	i := 0
	for i < len(p) && i < len(q) && p[i] == q[i] {
		i++
	}
	k := 0
	for k < len(p)-i && k < len(q)-i && p[len(p)-1-k] == q[len(q)-1-k] {
		k++
	}
	return string(p[:i]), string(p[i : len(p)-k]), string(q[i : len(q)-k]), string(p[len(p)-k:])
}

// wrongLine shows a line that has not come back as it was sent. The device has
// not run it, because Enter was not sent.
func (u *UI) wrongLine(d *dialog, name string, w app.Wrong, give func(string, any) btn, reply func(any) error) {
	silent := w.Came == ""
	d.width = 660
	d.cancel = func() { _ = reply("stop") }
	switch {
	case w.Unsent:
		d.title = "Confirm input to " + name + " that cannot be checked"
	case silent:
		d.title = name + " does not answer"
	default:
		d.title = fmt.Sprintf("Line %d of %d did not arrive whole", w.Line, w.Lines)
	}
	d.no, d.safe = "Stop here", true
	d.foot = []btn{give(firstIf(w.Strict, "Send this line unchecked", firstIf(silent, "Go on without checking", "Send it as shown")), "on")}
	if !w.Unsent {
		d.foot = append(d.foot, give("Erase it, send it again", "again"))
	}
	same, sent, came, end := parting(w.Sent, w.Came)
	d.body = func(f *form) {
		switch {
		case w.Unsent:
			f.plain("This prompt may hide input, or this line holds only Enter. Nothing of this line was sent. Look at the device for earlier input before you go on.")
		case silent:
			f.plain(fmt.Sprintf("Nothing has come back of line %d of %d. It has not been sent off, and neither has anything after it.", w.Line, w.Lines))
		default:
			f.plain("Enter was held back. Look at the prompt before you go on.")
		}
		show := func(label, middle string) {
			f.caption(label)
			f.box(func(f *form) {
				if silent {
					f.code(w.Sent)
				} else {
					f.marked(same, middle, end)
				}
			})
		}
		if !w.Unsent {
			show("Sent", sent)
		}
		if !silent {
			show("Came back", came)
		}
		if !w.Unsent {
			f.note("Sending it again starts with Ctrl+U and types more slowly. Check that Ctrl+U clears the line on this device.")
		}
	}
}

func (u *UI) unlockBody(d *dialog, why, problem string, answer func(string) error) {
	d.title, d.no = "Unlock the vault", "Leave it locked"
	pass := ""
	d.body = func(f *form) {
		f.plain(first(why, "Saved passwords are encrypted with your passphrase."))
		f.fails(sentence(problem))
		f.text("Passphrase", &pass, opt{secret: true})
	}
	d.ready = func() string { return firstIf(pass == "", "Enter the passphrase first.", "") }
	d.ok("Unlock", func() error { return answer(pass) })
}

// unlock opens the vault from the session list.
func (u *UI) unlock() {
	d := u.show("")
	u.unlockBody(d, "", "", func(pass string) error {
		p := strings.Clone(pass)
		d.stay = true
		u.work(d, func() error { return u.a.VaultUnlock(p) }, func() { u.finish(d) })
		return nil
	})
}

// protect is the choice of what protects saved passwords.
type protect struct {
	u           *UI
	kind        string
	pass, again string
	made, bound bool
	store       *app.CredentialStore // nil until it was tested
	testing     bool
	rating      vault.Rating
}

func (u *UI) protection() *protect { return &protect{u: u, kind: "passphrase", rating: vault.Rate("")} }

// test tries the credential store. The system may ask for its password, so it
// only happens when someone wants to use the store.
func (p *protect) test() {
	if p.testing {
		return
	}
	p.testing = true
	fetch(p.u, func() (app.CredentialStore, error) { return p.u.a.VaultStore(), nil }, func(s app.CredentialStore) {
		p.testing, p.store = false, &s
		p.bound = p.bound && s.Works
	})
}

func (p *protect) works() bool { return p.store != nil && p.store.Works }

func (p *protect) missing() string {
	switch {
	case p.kind == "keyring":
		return firstIf(p.works(), "", firstIf(p.testing, "The credential store is being tested.", "The credential store does not work here."))
	case p.pass == "":
		return "Enter a passphrase first, or let one be made."
	case !p.rating.OK || p.pass != p.again:
		return passphraseProblem(p.rating, p.pass, p.again)
	case p.bound && !p.works():
		return "The credential store is being tested."
	}
	return ""
}

func (p *protect) value() vault.Protection {
	if p.kind == "keyring" {
		return vault.Protection{}
	}
	return vault.Protection{Passphrase: strings.Clone(p.pass), Bound: p.bound && p.works()}
}

func (p *protect) draw(f *form) {
	f.card("A passphrase", "Recommended. Nobody can open the vault without it, not even with a copy of your disk. You enter it once each time the program starts and after it has locked itself.", p.kind == "passphrase", func() { p.kind = "passphrase" })
	f.card("The "+app.StoreName(), "Nothing to enter: the key lies there, and your sign-in to this computer opens it. But every program that you start can read it as well, so it does not protect against malicious software.", p.kind == "keyring", func() {
		p.kind = "keyring"
		if !p.works() {
			p.test()
		}
	})
	switch {
	case p.testing:
		f.note("Testing the credential store. The system may ask you to unlock it.")
	case p.store != nil && !p.store.Works:
		f.warns("The credential store does not work here: " + p.store.Problem + ".")
	}
	if p.kind == "keyring" {
		return
	}
	f.row(
		flex(1, 180, func(f *form) {
			before := p.pass
			f.text("New passphrase", &p.pass, opt{secret: !p.made, mono: p.made, focus: true})
			if p.pass != before {
				p.made = false
				p.rating = vault.Rate(p.pass)
			}
		}),
		fix(94, func(f *form) {
			f.space(22)
			f.press(btn{name: "Make one", fn: func() {
				p.pass, p.again, p.made = p.u.a.SuggestPassphrase(), "", true
				p.rating = vault.Rate(p.pass)
			}}, f.x, f.next(31), f.w, 31)
		}),
	)
	f.passphraseFeedback(p.rating, p.pass, p.again, p.made)
	f.text("The same again", &p.again, opt{secret: true})
	f.toggled("Also tie it to this computer", p.bound, func(on bool) {
		if p.bound = on; on && !p.works() {
			p.test()
		}
	})
	if p.bound {
		f.note("A copy of the vault is of no use elsewhere, even with the passphrase. If this computer or your account on it is lost, the saved passwords are lost as well.")
	}
	f.note("There is no way to get the passwords back when you forget the passphrase.")
}
