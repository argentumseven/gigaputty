package desktop

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gioui.org/font"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Pages of the settings about passwords, keys and what stays on this computer.

// ---- vault

type vaultPage struct {
	p     *protect
	now   string
	open  bool
	list  loaded[[]app.SavedSecret]
	items int
	find  string
}

// state is the box on top of a page that says how things are.
func (f *form) state(title string, fn func(*form)) {
	f.box(func(f *form) {
		y := f.next(21)
		f.canvas.label(f.x, y, f.w, 21, 15, f.fg, title, font.Medium)
		f.gap = 6
		fn(f)
	})
}

func (p *vaultPage) draw(f *form) {
	u := f.UI
	v := u.state.Vault
	if u.security.Volatile {
		f.head("Temporary credentials only", "The active security preset blocks access to stored passwords, enable passwords and tokens. Existing vault entries are unchanged. Temporary credentials expire when you lock or exit GigaPuTTY.")
		f.button(btn{name: "Profile security", icon: "shield", fn: func() { u.settings("Profile security") }})
		return
	}
	if u.profileKey != nil {
		switch {
		case v.Error != "":
			f.fails(sentence(v.Error))
		case u.isOff("savedPasswords"):
			f.note("Saving passwords is disabled by policy.")
		default:
			if u.profileKey.Temporary() {
				f.head("Temporary passwords", "Saved passwords disappear when this workspace closes.")
			} else if u.profileKey.Automatic() {
				f.head("Encrypted · No passphrase", "Anyone who can open this profile can use its saved passwords. Add a master passphrase in Profile security.")
			} else {
				f.head("Protected by your master passphrase", "Saved passwords unlock with this profile. Manage the app lock in Profile security.")
			}
			if v.Mode == vault.ModeNone || v.Items == 0 {
				f.note("No saved passwords yet. Choose Save password when connecting to keep one here.")
			}
		}
	} else {
		p.standalone(f)
	}
	if v.Mode != "" && !v.Locked {
		p.saved(f, v.Items)
	}
	if v.Mode != "" {
		f.space(4)
		f.button(btn{name: "Delete all passwords…", danger: true, fn: func() {
			u.confirmDanger("Delete all saved passwords?", "They cannot be brought back. Sessions stay.", "Delete", func() { u.task(u.a.VaultReset) })
		}})
	}
}

// There is one timeout, for the whole app in protected profiles and
// for the standalone password vault in unencrypted profiles.
func (f *form) lockTimeout(label string) {
	u := f.UI
	f.row(fix(270, func(f *form) {
		f.choose(label, digits(u.state.Settings.VaultLockMin), options("1", "After 1 minute", "5", "After 5 minutes", "15", "After 15 minutes", "30", "After 30 minutes", "60", "After an hour", "0", "Never"), func(n string) {
			u.set(func(s *model.Settings) { s.VaultLockMin, _ = strconv.Atoi(n) })
			u.activeNow()
		})
	}))
}

func (p *vaultPage) standalone(f *form) {
	f.profileWarning("Outside the password vault, buttons and notes are")
	u := f.UI
	if p.p == nil {
		p.p = u.protection()
	}
	v := u.state.Vault
	off := u.isOff("savedPasswords")
	where := app.StoreName()
	title, text := plural(v.Items, "One password is saved", "passwords are saved"), ""
	switch {
	case v.Error != "":
		title = "The vault has a problem"
	case v.Mode == "":
		title = "No vault yet"
	case v.Locked:
		title = "The vault is locked"
	}
	switch {
	case v.Mode == "" && off:
		text = "The administrator of this computer does not allow saving passwords. What you type is kept until the program ends."
	case v.Mode == "":
		text = "It is made when you save the first password. You can also set it up now."
	case v.Mode == "passphrase":
		text = "Encrypted with your passphrase" + firstIf(v.Bound, " and with a key in the "+where, "") + "."
	default:
		text = "Encrypted with a key in the " + where + ". Every program that you start can read that key."
	}
	f.state(title, func(f *form) {
		f.note(text)
		f.fails(sentence(v.Error))
		if v.Weak {
			f.warns("Your passphrase is easy to guess. Choose a stronger one.")
		}
		var list []btn
		if v.Mode == "passphrase" && v.Locked {
			list = append(list, btn{name: "Unlock…", pri: true, fn: u.unlock})
		} else if v.Mode == "passphrase" {
			list = append(list, btn{name: "Lock it now", icon: "lock", fn: func() { u.task(u.a.VaultLock) }})
		}
		if !p.open && v.Error == "" && !(off && v.Mode == "") {
			list = append(list, btn{name: firstIf(v.Mode == "", "Set it up…", "Change the protection…"), pri: v.Mode == "", fn: func() { p.open = true }})
		}
		if len(list) > 0 {
			f.gap = 11
			f.buttons(list...)
		}
	})
	done := func() { p.now, p.open, p.p = "", false, u.protection() }
	if p.open {
		if v.Mode == "passphrase" {
			f.text("Passphrase in use now", &p.now, opt{secret: true, focus: true})
		}
		p.p.draw(f)
		why := p.p.missing()
		if v.Mode == "passphrase" && p.now == "" {
			why = "Enter the passphrase that is in use now first."
		}
		f.buttons(btn{name: "Use this", pri: true, why: why, fn: func() {
			now, value, kind := strings.Clone(p.now), p.p.value(), p.p.kind
			fetch(u, func() (bool, error) { return true, u.a.VaultProtect(now, value) }, func(bool) {
				done()
				u.toast(firstIf(kind == "passphrase", "The passphrase is set", "The "+where+" protects the vault now"))
			})
		}}, btn{name: "Cancel", fn: done})
	}
	if v.Mode == "passphrase" {
		f.lockTimeout("Lock the vault after inactivity")
	}
	if !p.open && !(off && v.Mode == "") {
		s := p.p.store
		f.box(func(f *form) {
			text, state, col := firstIf(v.Mode == "keyring" || v.Bound, "It holds one random key of the vault, never your passwords.", "The vault does not use it now."), "", f.sub
			switch {
			case s == nil:
			case s.Works:
				state, col = "works", f.up
				text = "A test entry was written, read and deleted. " + text
			default:
				state, col, text = "does not work", f.warn, sentence(s.Problem)+"."
			}
			f.row(flex(1, 100, func(f *form) {
				name := capital(where)
				at := f.next(20)
				f.strong(f.x, at, f.w, 20, f.fg, name)
				w, _ := f.measureFont(name, 13, "", 0)
				f.text1(f.x+w+12, at, 120, 20, col, state)
				f.gap = 2
				f.note(text)
			}), fix(96, func(f *form) {
				f.space(6)
				f.buttons(btn{right: true, name: firstIf(s == nil, "Test it", "Test again"), tip: "Writes, reads and deletes a test entry. The system may ask you to unlock the store.", off: p.p.testing, fn: p.p.test})
			}))
		})
	}
}

// saved lists what is in the vault by name. The secrets are never shown.
func (p *vaultPage) saved(f *form, count int) {
	u := f.UI
	if p.items != count {
		p.items = count
		p.list.again()
	}
	list, ok := p.list.get(u, u.a.SavedSecrets)
	if !ok || len(list) == 0 {
		return
	}
	var hits []app.SavedSecret
	var gone []string
	for _, x := range list {
		if matches(x.Kind+" "+x.For, p.find) {
			hits = append(hits, x)
		}
		if x.Gone {
			gone = append(gone, x.Key)
		}
	}
	y := f.next(31)
	f.canvas.label(f.x, y, 300, 31, 15, f.fg, "What is saved", font.Medium)
	if len(list) > 6 {
		b := f.bind(&p.find, false, opt{})
		f.field(b.ed, f.x+f.w-200, y, 200, 31, opt{hint: "Filter", icon: "search"})
		f.sync(b, &p.find)
	}
	drop := func(keys []string) {
		u.task(func() error { err := u.a.DeleteSecrets(keys); u.post(p.list.again); return err })
	}
	f.table("saved", len(hits), table{height: 270, none: "Nothing found.", tip: func(i int) string { return hits[i].For }},
		col{name: "Belongs to", w: 160, fr: 1, text: func(i int) string { return hits[i].For }, by: byText(func(i int) string { return hits[i].For })},
		col{name: "What it is", w: 200, dim: true, text: func(i int) string { return hits[i].Kind }, by: byText(func(i int) string { return hits[i].Kind })},
		col{w: 64, draw: func(c canvas, i, w int) {
			x := hits[i]
			c.acts("sv"+x.Key, w, btn{name: "Delete", fn: func() {
				u.confirmDanger("Delete this?", sentence(x.Kind)+" of "+x.For+". It is asked for again when it is needed.", "Delete", func() { drop([]string{x.Key}) })
			}})
		}})
	if len(gone) > 0 {
		f.button(btn{name: firstIf(len(gone) == 1, "Delete one entry of something that was deleted", "Delete "+digits(len(gone))+" entries of things that were deleted"), fn: func() { drop(gone) }})
	}
}

// ---- logins

type loginsPage struct {
	c     *model.Credential
	pass  string
	saved bool // a password is there
	wipe  bool
	cert  certPick
}

func (p *loginsPage) draw(f *form) {
	u := f.UI
	list := u.state.Credentials
	edit := func(c model.Credential) { p.c, p.pass, p.wipe = &c, "", false }
	if c := p.c; c != nil {
		f.row(flex(1, 190, func(f *form) { f.text("Name", &c.Name, opt{hint: c.Username, focus: true}) }),
			flex(1, 190, func(f *form) { f.text("User name", &c.Username, opt{mono: true}) }))
		f.text("Password", &p.pass, opt{secret: true, hint: firstIf(c.ID != "", "Unchanged", "Asked for when needed")})
		f.path("Key file", &c.IdentityFile, "Key file", pathFile, opt{hint: "The usual ones and the key agent"})
		p.cert.draw(f, &c.StoreKey)
		f.buttons(btn{name: "Save login", pri: true, why: firstIf(c.Username == "", "Enter a user name first.", ""), fn: func() {
			next := *c
			next.Name = first(strings.TrimSpace(c.Name), c.Username)
			var pass *string
			if p.pass != "" {
				s := strings.Clone(p.pass)
				pass = &s
			}
			fetch(u, func() (model.Credential, error) { return u.a.SaveCredential(next, pass) }, func(model.Credential) { p.c, p.pass = nil, ""; u.changed() })
		}}, btn{name: "Cancel", fn: func() { p.c, p.pass = nil, "" }})
		return
	}
	f.note("A login that many sessions share. Change its password, key or certificate once and all of them use the new one. Choose it in the settings of a session, or right-click sessions or a folder in the list.")
	used := func(i int) int {
		n := 0
		for _, s := range u.state.Sessions {
			if s.CredentialID == list[i].ID {
				n++
			}
		}
		return n
	}
	keyOf := func(i int) string {
		c := list[i]
		return strings.Trim(firstIf(c.StoreKey != "", "certificate of Windows, ", "")+c.IdentityFile, ", ")
	}
	if len(list) > 0 {
		f.table("logins", len(list), table{double: func(i int) { edit(list[i]) }, tip: func(i int) string { return list[i].IdentityFile }},
			col{name: "Name", w: 110, fr: 1, text: func(i int) string { return list[i].Name }, by: byText(func(i int) string { return list[i].Name })},
			col{name: "User name", w: 110, fr: 1, mono: true, dim: true, text: func(i int) string { return list[i].Username }, by: byText(func(i int) string { return list[i].Username })},
			col{name: "Key", w: 90, fr: 1, dim: true, text: keyOf, by: byText(keyOf)},
			col{name: "Sessions", w: 58, num: true, text: func(i int) string { return digits(used(i)) }, by: byNumber(used)},
			col{w: 112, draw: func(c canvas, i, w int) {
				x := list[i]
				c.acts("lg"+x.ID, w, btn{name: "Edit", fn: func() { edit(x) }}, btn{name: "Delete", fn: func() {
					u.confirmDanger("Delete "+x.Name+"?", firstIf(used(i) > 0, "Sessions that use it ask for the user name and password again.", "Its saved password is removed too."), "Delete", func() {
						u.task(func() error { return u.a.DeleteCredential(x.ID) })
					})
				}})
			}})
	}
	f.button(btn{name: "Login", icon: "plus", fn: func() { edit(model.Credential{}) }})
}

// certPick chooses a certificate of the Windows store, where there is one.
type certPick struct {
	list loadedQuiet[[]transport.StoreCertificate]
}

// loadedQuiet is loaded, but the reason why nothing came stays on the page.
type loadedQuiet[T any] struct {
	v     T
	ok    bool
	asked bool
	bad   string
}

func (l *loadedQuiet[T]) get(u *UI, read func() (T, error)) T {
	if !l.asked {
		l.asked = true
		go func() {
			v, err := read()
			u.post(func() {
				l.v, l.ok, l.bad = v, true, ""
				if err != nil {
					l.bad = sentence(err.Error())
				}
			})
		}()
	}
	return l.v
}

func (p *certPick) draw(f *form, value *string) {
	list := p.list.get(f.UI, f.UI.a.Certificates)
	if len(list) == 0 && *value == "" && p.list.bad == "" {
		return // no store on this system, or nothing in it
	}
	opts := options("", "None")
	for _, c := range list {
		opts = append(opts, option{value: c.ID, name: c.Subject + ", " + c.KeyType + firstIf(c.Card, ", smart card", "") + ", " + firstIf(c.Expired, "expired", "until "+onDay(c.Until))})
	}
	f.choose("Certificate of the Windows store, also on a smart card", *value, opts, func(v string) { *value = v })
	f.warns(p.list.bad)
	if *value != "" {
		f.note("The private key stays in Windows. The server has to trust the authority of the certificate, or to know its public key.")
		for _, c := range list {
			if c.ID == *value {
				f.link("Copy its public key", func() { f.UI.copy(c.PublicKey) })
			}
		}
	}
}

// ---- SSH keys

var keyKinds = options("ed25519", "Ed25519, the usual choice", "ed25519-sk", "Ed25519 on a security key", "ecdsa-sk", "ECDSA on a security key, also older ones", "ecdsa256", "ECDSA 256", "ecdsa384", "ECDSA 384", "ecdsa521", "ECDSA 521", "rsa3072", "RSA 3072", "rsa4096", "RSA 4096, for old devices", "rsa2048", "RSA 2048, for very old devices")
var usualKey = regexp.MustCompile(`id_(ed25519|ecdsa|rsa)(_sk)?$`)
var kindSize = regexp.MustCompile(`^(ecdsa|rsa)\d+`)

type sshKeysPage struct {
	kind, path, comment string
	pass, again         string
	from, old           string
	pin, busy           bool
	key                 *transport.GeneratedKey
}

func (p *sshKeysPage) draw(f *form) {
	u := f.UI
	if p.kind == "" {
		p.kind, p.path = "ed25519", "~/.ssh/id_ed25519"
	}
	run := func(work func() (*transport.GeneratedKey, error)) {
		p.busy = true
		go func() {
			k, err := work()
			u.post(func() {
				p.busy, u.hint = false, ""
				if err != nil {
					u.problem(err)
				} else if k != nil {
					p.key, p.pass, p.again, p.old = k, "", "", ""
				}
			})
		}()
	}
	if k := p.key; k != nil {
		f.box(func(f *form) {
			f.strong(f.x, f.next(20), f.w, 20, f.fg, "Public key of "+k.Path)
			f.view("", strings.TrimSpace(k.PublicKey), 74)
			if k.Fingerprint != "" {
				f.code(k.Fingerprint)
			}
			t := u.front()
			name, why := "Allow it on a server", "Open a session to the server first."
			if u.security.Strict() {
				why = "STIG hardening blocks automatic key installation"
			} else if t != nil && t.info.Session.Protocol == model.ProtoSSH && t.online() {
				name, why = "Allow it on "+t.title(), ""
			}
			f.buttons(btn{name: "Copy", icon: "copy", fn: func() { u.copy(k.PublicKey) }}, btn{name: name, why: why, fn: func() {
				id, path := t.info.ID, k.Path
				fetch(u, func() (bool, error) { return true, u.a.InstallKey(id, path) }, func(bool) { u.toast("The key opens " + t.title() + " now") })
			}}, btn{name: "Hide", fn: func() { p.key = nil }})
		})
	}
	f.head("New key", "")
	if u.security.Strict() {
		f.note("New and converted private keys require at least 15 characters with uppercase, lowercase, a number and a symbol. Installing keys on a server is disabled.")
	}
	f.row(flex(1, 230, func(f *form) {
		f.choose("Kind", p.kind, keyKinds, func(k string) {
			p.kind = k
			p.path = usualKey.ReplaceAllLiteralString(p.path, "id_"+strings.Replace(kindSize.ReplaceAllString(k, "$1"), "-", "_", 1))
		})
	}), flex(1, 200, func(f *form) { f.text("File", &p.path, opt{mono: true}) }),
		flex(1, 150, func(f *form) { f.text("Comment", &p.comment, opt{hint: "Whose key it is"}) }))
	device := strings.HasSuffix(p.kind, "-sk")
	why := firstIf(p.path == "", "Enter a file for the key first.", firstIf(p.pass != p.again, "The two passphrases are not the same.", ""))
	f.row(flex(1, 180, func(f *form) { f.text("Passphrase, empty for none", &p.pass, opt{secret: true}) }),
		flex(1, 180, func(f *form) { f.text("Passphrase again", &p.again, opt{secret: true}) }),
		fix(110, func(f *form) {
			f.press(btn{name: "Make the key", pri: true, off: p.busy, why: why, fn: func() {
				path, kind, comment, pass, pin := p.path, p.kind, p.comment, strings.Clone(p.pass), p.pin
				run(func() (*transport.GeneratedKey, error) {
					if device {
						return u.a.GenerateSecurityKey(path, kind, comment, pass, pin)
					}
					return u.a.GenerateKey(path, kind, comment, pass)
				})
			}}, f.x, f.next(53)+22, f.w, 31)
		}))
	if !device && p.pass == "" {
		f.warns("SSH private keys are separate files. Set a key passphrase or anyone with a copy can use the key, even with profile encryption on.")
	}
	if device {
		f.toggle("Ask for the PIN of the security key at every use", &p.pin)
		f.note("For YubiKeys and others with FIDO2 or U2F. The private key never leaves the device. The file only names it, and is of no use without the device.")
	}
	if p.busy && u.hint != "" {
		f.box(func(f *form) {
			f.row(flex(1, 120, func(f *form) { f.plain(u.hint) }), fix(56, func(f *form) { f.button(btn{name: "Stop", fn: func() { go u.a.StopSecurityKey() }}) }))
		})
	}
	f.head("Use a PuTTY key elsewhere", "This program reads .ppk files as they are. Convert one to use it with OpenSSH.")
	f.row(flex(2, 260, func(f *form) { f.path("Key file", &p.from, "Key file", pathFile, opt{hint: "key.ppk"}) }),
		flex(1, 130, func(f *form) { f.text("Its passphrase", &p.old, opt{secret: true}) }),
		fix(80, func(f *form) {
			f.press(btn{name: "Convert", off: p.busy, why: firstIf(p.from == "", "Choose the key file first.", ""), fn: func() {
				from, old := p.from, strings.Clone(p.old)
				to := from + "-openssh"
				if strings.EqualFold(filepath.Ext(from), ".ppk") {
					to = from[:len(from)-4]
				}
				run(func() (*transport.GeneratedKey, error) { return u.a.ConvertKey(from, to, old, "") })
			}}, f.x, f.next(53)+22, f.w, 31)
		}))
	f.button(btn{name: "Show the public key of a file…", fn: func() {
		u.picker("Key file", "~/.ssh", false, false, false, func(l []string) {
			if len(l) == 0 {
				return
			}
			fetch(u, func() (string, error) { return u.a.PublicKey(l[0]) }, func(s string) { p.key = &transport.GeneratedKey{Path: l[0], PublicKey: s} })
		})
	}})
}

// ---- storage

type keptKind struct {
	name, limit string
	ask         string // question before it is emptied
	page        string // or the page where that is done
}

var keptKinds = map[string]keptKind{
	"logs":        {name: "Logs of sessions", limit: "Until you delete them", page: "Logs"},
	"configs":     {name: "Saved configurations", limit: "Yours"},
	"activity":    {name: "Activity log of other tools", limit: "4 MB, then the oldest goes", ask: "Who started which job, plan or change from here is forgotten."},
	"crashes":     {name: "Reports of crashes", limit: "The last five", ask: "They only help to find out why the program ended on its own."},
	"hosts":       {name: "Known hosts", limit: "Until you forget them", page: "Known hosts"},
	"authorities": {name: "Trusted authorities", limit: "Until you forget them", page: "Certificates"},
	"vault":       {name: "Saved passwords", limit: "Gone with their session", page: "Passwords"},
	"sessions":    {name: "Sessions and logins", limit: "Until you delete them"},
	"commands":    {name: "Commands of devices", limit: "Until you purge them", ask: "Every command that is remembered is destroyed, also in the open sessions, with the key for the files."},
	"recent":      {name: "Recently opened, and the window", limit: "The last 30 of each kind", ask: "The list of what you connected to last is forgotten. Saved sessions stay."},
	"other":       {name: "Settings, buttons, rules", limit: "Until you delete them"},
	"python":      {name: "Libraries for Python", limit: "Until you remove them", page: "scripts"},
	"scripts":     {name: "Your scripts", limit: "Yours"},
	"shared":      {name: "Files of the built-in servers", limit: "Yours"},
	"window":      {name: "Cache of the window", limit: "Fonts of this computer", ask: "It is made again when it is needed."},
}

type storagePage struct{ list loaded[[]app.Kept] }

func (p *storagePage) draw(f *form) {
	u := f.UI
	list, ok := p.list.get(u, u.a.Kept)
	if !ok || len(list) == 0 {
		return
	}
	var all int64
	for _, x := range list {
		all += x.Size
	}
	f.state(size(all)+" on this computer", func(f *form) {
		f.note("This is all that the program keeps. Key files, revocation lists and downloads are yours: it reads or writes them where you say, and keeps no copy.")
	})
	kind := func(i int) keptKind {
		k, ok := keptKinds[list[i].ID]
		if !ok {
			k.name = sentence(list[i].ID)
		}
		return k
	}
	f.table("storage", len(list), table{sort: sorting{col: -1}, tip: func(i int) string { return list[i].Path }},
		col{name: "What", w: 170, fr: 1, text: func(i int) string { return kind(i).name }, by: byText(func(i int) string { return kind(i).name })},
		col{name: "Entries", w: 52, num: true, text: func(i int) string {
			return firstIf(list[i].ID == "other" || list[i].ID == "window", "", digits(list[i].Count))
		}, by: byNumber(func(i int) int { return list[i].Count })},
		col{name: "Size", w: 62, num: true, text: func(i int) string { return firstIf(list[i].Size > 0, size(list[i].Size), "") }, by: byNumber(func(i int) int64 { return list[i].Size })},
		col{name: "How long it stays", w: 150, fr: 1.3, dim: true, text: func(i int) string {
			if list[i].Next {
				return "Emptied at the next start"
			}
			if d := u.state.Settings.KeepLogDays; list[i].ID == "logs" && d > 0 {
				return digits(d) + " days"
			}
			return kind(i).limit
		}},
		col{w: 78, draw: func(c canvas, i, w int) {
			x, k := list[i], kind(i)
			switch {
			case k.ask != "":
				c.acts("kp"+x.ID, w, btn{name: "Empty…", off: x.Next || x.ID != "commands" && x.Count == 0 && x.Size == 0, fn: func() {
					u.confirmDanger("Empty “"+k.name+"”?", k.ask, "Empty it", func() {
						fetch(u, func() (bool, error) { return true, u.a.ClearKept(x.ID) }, func(bool) {
							u.toast("It is empty now")
							p.list.again()
							u.changed()
						})
					})
				}})
			case k.page == "scripts":
				c.acts("kp"+x.ID, w, btn{name: "Show", fn: func() { u.scripts("") }})
			case k.page != "":
				c.acts("kp"+x.ID, w, btn{name: "Show", fn: func() { u.turnTo(u.top(), k.page) }})
			}
		}})
	dir := u.state.Dir
	paths := []string{dir}
	if i := slices.IndexFunc(list, func(k app.Kept) bool { return k.ID == "logs" }); i >= 0 && !strings.HasPrefix(list[i].Path, dir) {
		paths = append(paths, list[i].Path)
	}
	f.note("To remove every trace, close the program and delete this folder" + firstIf(len(paths) > 1, " and the one of the logs", "") + ".")
	f.link(firstIf(len(paths) > 1, "Copy both paths", "Copy its path"), func() { u.copy(strings.Join(paths, "\n")) })
}

// ---- encrypted sync

type syncPage struct {
	writing        string // "" or out
	commands       bool
	pass, again    string
	file, problem  string
	preview        *store.Preview
	applied, busy  bool
	find, findSame string
}

func (p *syncPage) reset() { *p = syncPage{writing: p.writing} }

func (p *syncPage) draw(f *form) {
	u := f.UI
	out := p.writing == "out"
	f.note("Take sessions and settings to another computer, or share them with a team, in one encrypted file. Every import or export runs once: the program never watches a folder.")
	finish := func(err error, fn func()) {
		u.post(func() {
			p.busy = false
			if err != nil {
				p.problem = sentence(err.Error())
			} else {
				fn()
			}
		})
	}
	if p.preview == nil {
		was := p.writing
		f.seg("", &p.writing, options("", "Import", "out", "Export"))
		f.later(func() {
			if p.writing != was {
				p.reset()
			}
		})
		f.plain("Included: network and serial sessions, folders, your themes, highlighting sets, button bars, appearance and font size.")
		f.note("Not included: local programs, jump and proxy profiles, keys, logins, passwords, sign-in steps, notes, logs and histories.")
		f.toggle("Include what your own buttons send", &p.commands)
		if p.commands {
			f.warns("Buttons can contain passwords and commands. Exchange such a file only with people you trust, and look at imported buttons before you use them.")
		}
		f.row(flex(1, 200, func(f *form) { f.text("Passphrase of the file", &p.pass, opt{secret: true}) }), flex(1, 200, func(f *form) {
			if out {
				f.text("The same again", &p.again, opt{secret: true})
			}
		}))
		if out {
			f.note("A new file needs at least 12 characters with an uppercase letter, a lowercase letter, a number and a symbol. To replace a file, use its present passphrase. There is no way to get it back.")
			if p.pass != "" {
				if r := vault.Rate(p.pass); !r.OK {
					f.plain("For a new file: " + r.Text)
				}
			}
		} else {
			f.note("What you have stays when both have the same entry. An import can change how the window looks.")
		}
		why := ""
		switch {
		case p.pass == "":
			why = "Enter the passphrase of the file first."
		case out && len(p.pass) < vault.MinPassphraseLength:
			why = "The passphrase needs at least 12 characters."
		case out && p.pass != p.again:
			why = "The two passphrases are not the same."
		}
		f.fails(p.problem)
		f.buttons(btn{name: "Choose the file and look at the changes…", pri: true, off: p.busy, why: why, fn: func() {
			u.picker(firstIf(out, "Save an encrypted configuration", "Open an encrypted configuration (.gpsync)"), firstIf(out, "team.gpsync", ""), false, false, out, func(l []string) {
				if len(l) == 0 {
					return
				}
				p.file = l[0]
				if out && !strings.EqualFold(filepath.Ext(p.file), ".gpsync") {
					p.file += ".gpsync"
				}
				p.busy, p.problem = true, ""
				file, pass, commands := p.file, strings.Clone(p.pass), p.commands
				go func() {
					v, err := u.a.PreviewExchange(file, pass, out, commands)
					finish(err, func() { p.preview, p.pass, p.again = &v, "", "" })
				}()
			})
		}})
		return
	}
	f.head(firstIf(p.applied, "Done", "Look at the changes"), p.file)
	if n := len(p.preview.Conflicts); n > 0 {
		f.warns(plural(n, "One entry is", "entries are") + " on both sides. Yours " + firstIf(n == 1, "stays", "stay") + " as they are:")
		f.review("conflicts", p.preview.Conflicts, &p.findSame, 150)
	}
	if len(p.preview.Items) == 0 {
		f.plain("There is nothing to change.")
	} else {
		f.caption(plural(len(p.preview.Items), "One change", "changes"))
		f.review("changes", p.preview.Items, &p.find, 260)
	}
	if p.applied {
		f.note("You can undo it as long as you stay on this page, for ten minutes, and until the vault locks.")
	}
	f.fails(p.problem)
	do := btn{name: firstIf(p.applied, "Undo", firstIf(out, "Write the file", "Apply all changes")), pri: !p.applied, off: p.busy, why: firstIf(len(p.preview.Items) == 0, "There is nothing to change.", ""), fn: func() {
		p.busy, p.problem = true, ""
		id, undo := p.preview.ID, p.applied
		go func() {
			err := u.a.ApplyExchange(id, undo)
			finish(err, func() {
				if undo {
					p.reset()
				} else {
					p.applied = true
				}
				u.toast(firstIf(undo, "The changes are undone", firstIf(out, "The encrypted file is saved", "The configuration is imported")))
			})
		}()
	}}
	f.buttons(do, btn{name: firstIf(p.applied, "Finish", "Cancel"), off: p.busy, fn: p.reset})
}

// review is a long list of changes with a search field. Searching never
// changes what will be done.
func (f *form) review(id string, rows []string, find *string, height int) {
	if len(rows) > 10 {
		f.text("", find, opt{hint: "Search this list", icon: "search"})
	}
	var hits []string
	for _, r := range rows {
		if matches(r, *find) {
			hits = append(hits, r)
		}
	}
	if *find != "" {
		f.note(digits(len(hits)) + " of " + digits(len(rows)) + ". The search does not change what is done.")
	}
	h := min(height, max(1, len(hits))*24+10)
	y := f.next(h)
	f.outline(f.x, y, f.w, h, min(f.radius, 7), f.base, f.border)
	f.canvas.list(f.k.scroll("review:"+id), f.x+1, y+5, f.w-2, h-10, len(hits), func(c canvas, i int) int {
		c.text(11, 0, f.w-24, 24, c.fg, hits[i])
		c.touch(f.k.id+id+digits(i), 0, 0, f.w-2, 24, hits[i], touch{plain: true, quiet: true})
		return 24
	})
}
