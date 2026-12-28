package desktop

import (
	"errors"
	"os"
	"os/user"
	"slices"
	"strings"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// PrepareUsers is the only startup route for the native app. Never restore
// the previous workspace until its owner has been selected and authenticated.
func (u *UI) PrepareUsers(root, preferred string, force bool) error {
	u.userRoot, u.waitingProfile = root, true
	u.applyLook()
	users, err := vault.Users(root, u.instanceRing)
	if err != nil {
		return err
	}
	u.readStart(users)
	if len(users) == 0 {
		u.createUser(users)
		return nil
	}
	at := max(0, slices.IndexFunc(users, func(v vault.User) bool { return v.Dir == preferred }))
	selected := users[at]
	d := u.show("Sign in to GigaPuTTY")
	d.width, d.no = 640+sideWidth, "Quit"
	d.cancel = func() { u.quitting = true }
	var pass string
	var protected, legacy, previous, canDelete bool
	refresh := func() {
		pass = ""
		d.problem, d.missing = "", false
		d.k.clear()
		d.k = newKeep()
		d.tall, d.placed = 0, false
		u.focus = d
		protected, _, _ = vault.ProfileState(selected.Dir)
		legacy = protected && vault.LegacyProfile(selected.Dir)
		previous = vault.PreviousVault(selected.Dir)
		_, e := vault.PlanReset(selected.Dir)
		canDelete = e == nil
		d.left = []btn{u.importButton(d, users)}
		if canDelete {
			d.left = append(d.left, btn{name: "Delete profile…", tip: "Delete the selected profile with everything in it", icon: "trash", fn: func() {
				if !d.busy {
					u.confirmProfileDelete(selected.Dir, d)
				}
			}})
		}
		switch {
		case selected.Problem != "":
			d.accept = "Retry"
		case !protected && !selected.Automatic || previous:
			d.accept = "Set up…"
		case selected.Automatic:
			d.accept = "Open profile"
		default:
			d.accept = "Sign in"
		}
	}
	d.side = u.profileList(users, at, func(i int) {
		if !d.busy {
			d.side.at, selected = i, users[i]
			refresh()
		}
	})
	d.side.last.fn = func() {
		if !d.busy {
			u.finish(d)
			u.createUser(users)
			u.top().replaces(d)
		}
	}
	d.body = func(f *form) {
		if u.greeting != "" {
			f.warns(u.greeting)
		}
		f.head(selected.Name, "Security preset · "+presetOf(selected))
		switch {
		case selected.Problem != "":
			f.fails(sentence(selected.Problem))
			f.note(selected.Dir)
		case !protected && !selected.Automatic || previous:
			f.plain("Finish setting up encryption for this existing profile. Any separate vault is imported once.")
		case selected.Automatic:
			f.warns("Insecure sign-in · Anyone can open this user’s saved data. No passphrase is required.")
			if !protected {
				f.note("Opening upgrades this profile to encrypted storage. " + profileLimits)
			} else {
				u.startToggle(f, selected.Dir)
			}
		default:
			f.sideKeys(d.side, &pass)
			f.text("Master passphrase", &pass, opt{secret: true, focus: true})
			if selected.Portable {
				if selected.Preset == "" {
					f.note("Portable profile. Its name and preset are encrypted until you sign in.")
				} else {
					f.note("Portable profile · " + selected.ID + ". This computer remembers its name and preset.")
				}
				f.note(selected.Dir)
			}
			if legacy {
				f.warns("Signing in upgrades this profile to a local key. " + profileLimits)
			}
			f.note("Forgot your passphrase? Nobody can recover it. Delete profile… removes this profile only.")
		}
		if d.busy {
			f.note("Opening profile…")
		} else if selected.Problem != "" || d.problem != "" && !d.missing {
			u.temporaryButton(f, d)
		}
	}
	d.stay = true
	d.ok("Sign in", func() error {
		if selected.Problem != "" {
			u.finish(d)
			return u.PrepareUsers(root, selected.Dir, false)
		}
		if !protected && !selected.Automatic || previous {
			u.finish(d)
			return u.PrepareProfile(selected.Dir, true)
		}
		if !selected.Automatic && pass == "" {
			return errors.New("enter this user’s master passphrase")
		}
		user, value, create := selected, pass, !protected
		pass = ""
		d.k.clear()
		d.k = newKeep()
		d.next()
		var p *vault.Profile
		u.work(d, func() error {
			var e error
			p, e = vault.OpenInstance(user.Dir, value, create, u.instanceRing)
			if e == nil && !user.Matches(p) {
				p.Close()
				return errors.New("the profile changed. Reopen GigaPuTTY")
			}
			return e
		}, func() { u.enterUser(d, p) })
		return nil
	})
	refresh()
	if force && canDelete && selected.Dir == preferred {
		u.confirmProfileDelete(selected.Dir, d)
	}
	return nil
}

// presetOf is known for a local profile that was opened before.
func presetOf(v vault.User) string {
	if v.Preset == "" {
		return "unknown until sign-in"
	}
	return securityName(v.Preset)
}

// profileList has all profiles of this computer with their security presets.
func (u *UI) profileList(users []vault.User, at int, pick func(int)) *side {
	return &side{title: "Profiles on this computer", n: len(users), at: at, pick: pick, last: btn{name: "New user…", icon: "plus"}, item: func(at int) sideItem {
		v := users[at]
		i := sideItem{name: v.Name, note: securityName(v.Preset), icon: "lock", tone: func(c canvas) ink { return c.sub }}
		if v.Preset == "" {
			i.note = "Preset unknown until sign-in"
		}
		switch {
		case v.Problem != "":
			i.note, i.icon, i.tone = "Cannot be opened", "x", func(c canvas) ink { return c.bad }
		case v.Preset == app.StrictSecurity:
			if v.Portable {
				i.note += " · portable"
			}
			i.icon, i.tone = "shield", func(c canvas) ink { return c.up }
		case v.Automatic:
			i.note += firstIf(v.Dir == u.startDir, " · opens at the start", " · no passphrase")
			i.icon, i.tone = "unlock", func(c canvas) ink { return c.warn }
		case v.Portable && v.Preset != "":
			i.note += " · portable"
		}
		return i
	}}
}

// OpenAtStart signs in the user that was chosen for the start of the program.
// It is for the first window only: after a sign-out there is a choice to make.
func (u *UI) OpenAtStart(root string) error {
	if users, err := vault.Users(root, u.instanceRing); err == nil {
		if v, ok := vault.OpensAtStart(root, users); ok {
			p, err := vault.OpenInstance(v.Dir, "", false, u.instanceRing)
			if err == nil && v.Matches(p) {
				u.userRoot, u.profileKey = root, p
				u.readStart(users)
				u.applyLook()
				return nil
			}
			p.Close()
			u.greeting = firstIf(err == nil, "The profile that opens at the start has changed.", v.Name+" could not be opened by itself.")
			if err != nil {
				u.greeting += " " + sentence(err.Error())
			}
			return u.PrepareUsers(root, v.Dir, false)
		}
	}
	return u.PrepareUsers(root, "", false)
}

func (u *UI) readStart(users []vault.User) {
	v, _ := vault.OpensAtStart(u.userRoot, users)
	u.startDir = v.Dir
}

func (u *UI) setStart(dir string) {
	if err := vault.SetOpensAtStart(u.userRoot, dir); err != nil {
		u.problem(err)
		return
	}
	u.startDir = dir
}

const startName = "Open this profile when GigaPuTTY starts"

func (u *UI) startToggle(f *form, dir string) {
	f.toggled(startName, u.startDir == dir, func(on bool) { u.setStart(firstIf(on, dir, "")) })
	switch {
	case u.startDir == dir:
		f.note("No question at the start. Switch user… still leads to the other profiles.")
	case u.startDir != "":
		f.note("Another profile opens at the start now. This one would take its place.")
	}
}

func (u *UI) enterUser(d *dialog, p *vault.Profile) {
	u.profileKey, u.waitingProfile = p, false
	u.finish(d)
}

func (u *UI) temporaryButton(f *form, d *dialog) {
	f.button(btn{name: "Temporary workspace…", fn: func() {
		if d.busy {
			return
		}
		q := u.confirm("Open a temporary workspace?", "This opens a separate, empty workspace. Its key lives only in memory. Closing GigaPuTTY permanently loses its settings, logins and encrypted files. Other users stay signed out.", "Open temporary workspace", func() {
			p, err := vault.NewTemporary()
			if err != nil {
				d.problem = err.Error()
				return
			}
			u.enterUser(d, p)
		})
		q.safe = true
	}})
}

// Keep Enter and Tab on the sign-in fields before the dialog actions.
func (f *form) profileNameField(label, hint string, name, pass *string) {
	if pass == nil {
		f.text(label, name, opt{focus: true, hint: hint})
		return
	}
	next := func() {
		if ed := f.k.eds[pass]; ed != nil {
			f.UI.focus = ed.ed
			f.wake()
		}
	}
	f.text(label, name, opt{focus: true, hint: hint, submit: next})
	for {
		e, ok := f.gtx.Event(key.Filter{Focus: f.k.eds[name].ed, Name: key.NameTab})
		if !ok {
			break
		}
		if k, ok := e.(key.Event); ok && k.State == key.Press {
			next()
		}
	}
}

// proposedName saves typing one: the account on this computer will do.
func proposedName(users []vault.User) string {
	name := ""
	if me, err := user.Current(); err == nil {
		name = me.Username[strings.LastIndexByte(me.Username, '\\')+1:] // without the domain of Windows
	}
	return vault.FreeName(name, users)
}

// dropUser takes back a profile that was only just created.
func dropUser(p *vault.Profile, ring vault.Keyring) error {
	dir := p.Directory()
	p.Close()
	plan, err := vault.PlanReset(dir)
	if err != nil {
		return err
	}
	if err := plan.ResetWithKeyring(ring); err != nil {
		return err
	}
	return os.Remove(dir)
}

func (u *UI) createUser(users []vault.User) {
	d := u.show("Create a local user")
	d.width, d.no = 640, "Quit"
	d.cancel = func() { u.quitting = true }
	if len(users) > 0 {
		d.no = "Back"
		back := func(dir string) {
			if err := u.PrepareUsers(u.userRoot, dir, false); err != nil {
				u.info("Cannot list users", err.Error())
			}
		}
		d.cancel = func() { back("") }
		d.side = u.profileList(users, -1, func(i int) {
			if !d.busy {
				u.finish(d)
				back(users[i].Dir)
				u.top().replaces(d)
			}
		})
		d.side.last.fn = func() {}
		d.width += sideWidth
	}
	proposed := proposedName(users)
	name := proposed
	var pass, again string
	var portable bool
	preset := newPresetChoice(nil)
	rating := vault.Rate("")
	profileName := func() (string, error) { return vault.UserName(first(strings.TrimSpace(name), proposed), users) }
	atStart := len(users) == 0
	create := func(password string) error {
		valid, err := profileName()
		if err != nil {
			return err
		}
		var p *vault.Profile
		makeUser := vault.CreateUser
		if portable {
			makeUser = vault.CreatePortableUser
		}
		v := preset.security()
		u.work(d, func() error {
			var e error
			if p, e = makeUser(u.userRoot, valid, password, u.instanceRing); e != nil || v.Mode == app.DefaultSecurity {
				return e
			}
			if e = app.StartSecurity(p, v); e != nil { // never open it without what was asked for
				e = errors.Join(e, dropUser(p, u.instanceRing))
			}
			return e
		}, func() {
			if password == "" && atStart {
				u.setStart(p.Directory())
			}
			u.enterUser(d, p)
		})
		return nil
	}
	var insecure btn
	buttons := func() {
		d.left = []btn{u.importButton(d, users)}
		if !portable && !preset.strict() {
			d.left = append(d.left, insecure)
		}
	}
	d.body = func(f *form) {
		f.toggled("Portable profile", portable, func(on bool) {
			if d.busy {
				return
			}
			portable = on
			d.problem = ""
			d.title = firstIf(portable, "Create a portable user", "Create a local user")
			buttons()
			d.next()
		})
		if portable {
			f.note("Take the whole user folder with you. Nothing in it can be read without your passphrase. A computer that has not opened it yet lists only a short ID.")
		} else {
			f.note("This computer only. Your name appears at sign-in. A folder copy alone cannot be opened elsewhere.")
		}
		f.row(
			flex(1, 260, func(f *form) { f.profileNameField("Profile name", proposed, &name, &pass) }),
			fix(f.segWidth(presets), func(f *form) {
				y := f.named("Security preset", 31)
				f.switchAt("Security preset", f.x, y, 0, preset.mode, presets, func(v string) {
					if !d.busy {
						preset.mode, d.problem = v, ""
						buttons()
					}
				})
			}),
		)
		f.note("Any name you like. It only tells profiles apart and is never sent to a device.")
		u.startPreset(f, preset)
		if portable {
			f.head("Passphrase", "Protects the folder wherever you take it.")
		} else if preset.strict() {
			f.head("Passphrase", "Asked for at sign-in. STIG hardening needs one.")
		} else {
			f.head("Passphrase · Optional", "Asked for at sign-in. Leave it empty to open this profile without one.")
		}
		f.passFields(&rating, []string{"Master passphrase", "Repeat master passphrase"}, &pass, &again)
		if portable {
			f.warns(portableLimits)
			f.note("Portable users sign out after 15 idle minutes by default. Change this in Profile security.")
		} else {
			f.note(profileLimits)
		}
		if d.busy {
			f.note("Creating profile…")
		} else if d.problem != "" && !d.missing {
			u.temporaryButton(f, d)
		}
	}
	d.ready = func() string {
		if _, err := profileName(); err != nil {
			return sentence(err.Error())
		}
		if pass == "" && again == "" && !portable && !preset.strict() {
			return "" // asks first
		}
		return passphraseProblem(rating, pass, again)
	}
	insecure = btn{name: "Insecure sign-in…", icon: "unlock", fn: func() {
		if d.busy || portable || preset.strict() {
			return
		}
		n, err := profileName()
		if err != nil {
			d.problem, d.missing = sentence(err.Error()), true
			return
		}
		message := profileRisks
		if pass != "" || again != "" {
			message = "The passphrase you typed will be discarded.\n\n" + message
		}
		q := u.confirmDanger("Allow anyone to open "+n+"?", message, "Create without passphrase", func() {
			if err := create(""); err != nil {
				d.problem = err.Error()
			}
		})
		warn := q.body
		q.body = func(f *form) {
			warn(f)
			f.toggle(startName, &atStart)
		}
		q.safe, q.width, q.no = true, 580, "Go back"
	}}
	buttons()
	d.stay = true
	d.ok("Create user", func() error {
		if pass == "" {
			insecure.fn()
			return nil
		}
		return create(pass)
	})
}

func (u *UI) canRenameProfile() bool {
	return u.userRoot != "" && u.profileKey != nil && !u.profileKey.Temporary() && !u.profileKey.ScreenLocked()
}

func (u *UI) renameProfile() {
	if !u.canRenameProfile() {
		return
	}
	profile, root := u.profileKey, u.userRoot
	old := profile.UserName()
	name, pass := old, ""
	d := u.show("Rename profile")
	d.width = 510
	d.body = func(f *form) {
		if d.busy {
			f.note("Saving profile name…")
			return
		}
		before := name
		if profile.Portable() {
			f.profileNameField("Profile name", old, &name, &pass)
			f.text("Current master passphrase", &pass, opt{secret: true})
			f.note("Your passphrase protects the name. A computer that has not opened this profile yet lists it as Portable · " + profile.PortableID() + ".")
		} else {
			f.profileNameField("Profile name", old, &name, nil)
			f.note("The new name will appear at sign-in.")
		}
		if before != name {
			d.problem = ""
		}
		f.note("Only the display name changes. Your folder, passphrase and open connections stay the same.")
	}
	d.ready = func() string {
		valid, err := vault.UserName(name, nil)
		if err != nil {
			return sentence(err.Error())
		}
		if valid == old {
			return "This is already the name of the profile."
		}
		if profile.Portable() && pass == "" {
			return "Enter your current master passphrase."
		}
		return ""
	}
	d.ok("Rename", func() error {
		next, password := name, pass
		pass = ""
		d.k.clear()
		d.k = newKeep()
		d.next()
		u.work(d, func() error { return profile.Rename(root, next, password) }, func() {
			u.finish(d)
			u.toast("Profile renamed to " + profile.UserName() + ".")
		})
		return nil
	})
}

func (u *UI) signOut() {
	u.restartSecurity, u.quitting = true, true
	u.wake()
}

func (u *UI) switchUser() {
	text := "GigaPuTTY will close this workspace and return to sign-in. Save any edits first."
	if list := u.ends(); len(list) > 0 {
		text += "\n\n" + strings.Join(list, "\n")
	}
	d := u.confirm("Switch user?", text, "Sign out", u.signOut)
	d.safe = true
}
