package desktop

import (
	"errors"
	"path/filepath"
	"strings"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/vault"
)

const profileRisks = "• Button commands, macros, snippets, scripts and login steps can contain passwords or tokens.\n" +
	"• Session addresses, usernames, notes, recent tabs, host records and automation data can reveal your network.\n" +
	"• Logs, recordings and saved configurations can include commands, output and secrets. Local file-server keys can be copied.\n" +
	"• Anyone who can read the profile, a backup or a lost USB drive can read those files. The password vault only protects credentials saved in it."

const freshFolder = "To start over without erasing anything, quit GigaPuTTY and rename the profile folder, or use -dir with a new empty folder."

const profileLimits = "Keep the master passphrase safe. It cannot be recovered. You need it and the full profile folder, including profile.key, to restore a backup. File names, sizes and dates remain visible. Encryption cannot protect an unlocked app, earlier copies, exported files or external tools."

// PrepareProfile must finish before starting sessions, APIs or background work.
func (u *UI) PrepareProfile(dir string, force bool) error {
	protected, asked, err := vault.ProfileState(dir)
	if err == nil && !protected && asked && !force {
		return nil
	}
	u.applyLook()
	u.waitingProfile = true
	d := u.show(firstIf(protected, "Unlock GigaPuTTY", "Protect your GigaPuTTY profile"))
	d.width = 650
	d.no = "Quit"
	d.cancel = func() { u.quitting = true }
	reset := btn{name: "Start fresh…", tip: "Erase the local GigaPuTTY profile and return to setup", fn: func() {
		if !d.busy && u.top() == d {
			u.confirmProfileReset(dir, d)
		}
	}}
	if err != nil {
		d.title = "Profile recovery"
		d.body = func(f *form) {
			f.note(dir)
			f.fails(sentence(err.Error()))
			f.plain("Restore a complete backup with GigaPuTTY closed. " + freshFolder)
		}
		if _, e := vault.PlanReset(dir); e == nil {
			d.left = []btn{reset}
		}
		return nil
	}
	var pass, again string
	rating := vault.Rate("")
	ready := func(p *vault.Profile) {
		pass, again = "", ""
		u.profileKey = p
		u.waitingProfile = false
		u.finish(d)
	}
	setup := !protected
	d.body = func(f *form) {
		f.note(dir)
		if setup {
			f.plain("One master passphrase unlocks your profile and saved passwords. Back up this folder first. Existing files, including logs, configurations and scripts, will be encrypted offline. You can change or disable automatic locking in Profile security.")
			f.passFields(&rating, []string{"Master passphrase", "Repeat master passphrase"}, &pass, &again)
			f.head("If you continue without encryption", "No startup passphrase or automatic workspace lock. You can enable encryption later.")
			f.warns(profileRisks)
			f.note(profileLimits)
			if asked {
				f.note(freshFolder)
			}
		} else {
			f.text("Master passphrase", &pass, opt{secret: true, focus: true})
			f.note("Your master passphrase unlocks this profile and its saved passwords. You also need it to erase the profile.")
			f.note(freshFolder)
		}
		if d.busy {
			f.note("Opening profile… Keep this window open while existing files are protected.")
		}
	}
	if setup {
		d.ready = func() string { return passphraseProblem(rating, pass, again) }
		d.left = []btn{{name: "Continue without encryption…", fn: func() {
			if d.busy {
				return
			}
			q := u.confirmDanger("Use an unencrypted profile?", profileRisks+"\n\nYou can enable encryption later in Settings → Profile security.", "Use unencrypted profile", func() {
				if err := vault.ChoosePlain(dir); err != nil {
					d.problem = err.Error()
					return
				}
				ready(nil)
			})
			q.width = 590
			q.no, q.safe = "Go back", true
		}}}
	}
	if protected {
		d.left = append(d.left, reset)
	}
	d.ok(firstIf(setup, "Encrypt profile", "Unlock"), func() error {
		if pass == "" {
			return errors.New("enter your master passphrase")
		}
		value, create := pass, setup
		d.busy, d.problem = true, ""
		go func() {
			p, err := vault.OpenProfile(dir, value, create)
			on, _, statusErr := vault.ProfileState(dir)
			u.post(func() {
				d.busy = false
				if err == nil {
					ready(p)
					return
				}
				d.problem = err.Error()
				if on || statusErr != nil {
					setup = false
					d.title, d.accept, d.left, d.ready = "Unlock GigaPuTTY", "Unlock", []btn{reset}, nil
					pass, again = "", ""
					d.k.clear()
					d.k = newKeep()
					d.next()
				}
			})
		}()
		return nil
	})
	return nil
}

// Reset is offered before Attach. No login, API, server or session is running.
func (u *UI) confirmProfileReset(dir string, start *dialog) {
	plan, err := vault.PlanReset(dir)
	if err != nil {
		start.problem = sentence(err.Error())
		return
	}
	d := u.show("Erase this GigaPuTTY profile?")
	d.width, d.no, d.danger = 600, "Cancel", true
	d.click = "Use Erase profile to confirm."
	var pass, typed string
	d.body = func(f *form) {
		f.caption("Profile folder")
		f.plain(dir)
		f.warns("This permanently deletes sessions, passwords, buttons, scripts, settings, logs, saved configurations, trusted hosts and the encryption key. You cannot undo this.")
		if folders := plan.Folders(); len(folders) > 0 {
			f.plain("All contents of these folders will be erased too, including any files you put there.")
			f.plain(strings.Join(folders, ", "))
		}
		f.note("Files outside this folder stay in place. External encrypted files need a backup of the old profile key and passphrase. Backups outside this folder and system credentials stay in place.")
		if d.busy {
			f.plain("Erasing profile… Keep this window open.")
		} else {
			f.text("Current master passphrase", &pass, opt{secret: true, focus: true, submit: func() {
				if e := d.k.eds[&typed]; e != nil {
					u.focus = e.ed
					u.wake()
				}
			}})
			f.text("Type RESET to confirm", &typed, opt{mono: true, submit: func() {}})
		}
	}
	d.ready = func() string {
		if pass == "" {
			return "Enter your current master passphrase."
		}
		return firstIf(typed != "RESET", "Type RESET exactly, then click Erase profile.", "")
	}
	d.ok("Erase profile", func() error {
		value := pass
		pass, typed = "", ""
		d.k.clear()
		d.k = newKeep()
		d.next()
		u.work(d, func() error { return plan.Reset(value) }, func() {
			u.finish(d)
			u.finish(start)
			if err := u.PrepareProfile(dir, true); err != nil {
				u.info("Cannot start setup", err.Error())
				return
			}
			u.toast("Profile erased. Choose how to protect your new profile.")
		})
		return nil
	})
}

func (u *UI) ProfilePending() bool       { return u.waitingProfile }
func (u *UI) ProfileKey() *vault.Profile { return u.profileKey }
func (u *UI) RestartForProfile() bool    { return u.restartProfile }

func (u *UI) profileSettings(f *form) {
	if u.profileKey == nil {
		f.head("Profile encryption is off", "GigaPuTTY opens without a passphrase and the workspace stays unlocked. Set a master passphrase to protect this folder on disk.")
		f.warns(profileRisks)
		f.button(btn{name: "Set master passphrase…", icon: "lock", pri: true, fn: func() { u.setupProfile(false) }})
	} else {
		f.head("Profile encryption is on", "Your master passphrase unlocks the workspace and saved passwords together.")
		f.lockTimeout("Lock GigaPuTTY after inactivity")
		f.note("Locking hides the workspace and blocks saved passwords and new local API requests. Connections, servers and running jobs stay active. Choose Never to lock only by hand.")
		f.buttons(btn{name: "Lock now", icon: "lock", pri: true, tip: u.keysFor("profile-lock"), fn: u.lockNow}, btn{name: "Change master passphrase…", fn: u.changeProfilePass})
		f.head("Use a file outside GigaPuTTY", "Open recordings in the player, configurations in Compare and scripts in the editor. Export a readable copy only if another program needs it.")
		f.button(btn{name: "Export readable copy…", fn: u.exportProfileCopy})
	}
	f.head("Backups and recovery", profileLimits)
	f.head("What stays outside the profile", "Downloads, CSV exports, files from scripts and old logs outside the profile may remain readable. Use full-disk encryption and protect backups. Choose Encrypted sync when sharing settings.")
	f.head("Saved passwords", "Use the password vault or a prompt instead of putting a password in a command. A device or shell may record anything you send.")
	if u.profileKey != nil {
		f.head("Factory reset", "Erase this profile and return to setup. You will need your current master passphrase. Back up the profile first.")
		f.button(btn{name: "Start fresh…", danger: true, fn: func() { u.setupProfile(true) }})
	} else {
		f.head("Start with a new profile", freshFolder)
	}
}

func (u *UI) exportProfileCopy() {
	u.picker("Choose an encrypted log, configuration or script", u.state.Dir+string(filepath.Separator), false, false, false, func(paths []string) {
		if len(paths) == 0 {
			return
		}
		src := paths[0]
		u.confirmDanger("Export an unencrypted copy?", "Anyone who can read the copy of "+filepath.Base(src)+" can see its contents, including any passwords or tokens. Choose a new file outside the profile. The original stays protected.", "Choose destination…", func() {
			u.picker("Save a new unencrypted copy", filepath.Base(src), false, false, true, func(paths []string) {
				if len(paths) == 0 {
					return
				}
				dst := paths[0]
				u.task(func() error {
					if err := u.profileKey.ExportCopy(src, dst); err != nil {
						return err
					}
					u.post(func() { u.toast("Unencrypted copy saved in " + dst) })
					return nil
				})
			})
		})
	})
}

func (u *UI) setupProfile(reset bool) {
	title := "Set a master passphrase?"
	msg := "GigaPuTTY will close this workspace and reopen the same profile at the passphrase setup screen. Save your edits first. Existing profile data will be encrypted after you choose a passphrase."
	if reset {
		title = "Return to startup to erase this profile?"
		msg = "GigaPuTTY will close this workspace and return to startup. Choose Start fresh there to review what will be deleted. You must enter your master passphrase and type RESET to confirm."
	}
	if list := u.ends(); len(list) != 0 {
		msg += "\n\n" + strings.Join(list, "\n")
	}
	u.confirm(title, msg, "Reopen for setup", func() { u.restartProfile = true; u.quitting = true; u.wake() })
}

func (u *UI) changeProfilePass() {
	d := u.show("Change master passphrase")
	var now, next, repeat string
	rating := vault.Rate("")
	d.width = 610
	d.ready = func() string {
		if now == "" {
			return "Enter your current master passphrase."
		}
		return passphraseProblem(rating, next, repeat)
	}
	d.body = func(f *form) {
		f.passFields(&rating, []string{"Current master passphrase", "New master passphrase", "Repeat new master passphrase"}, &now, &next, &repeat)
		f.note("This changes how the profile key is locked. Earlier backups still need the old passphrase. Anyone with an old copy of profile.key and its passphrase can still decrypt files from this profile.")
	}
	d.ok("Change passphrase", func() error {
		a, b := now, next
		u.work(d, func() error { return u.profileKey.ChangePassphrase(a, b) }, func() { u.finish(d); u.toast("Master passphrase changed.") })
		return nil
	})
}

// Keep the warning close to the material being saved, even over a modal.
func (f *form) profileWarning(what string) {
	if f.profileKey == nil {
		f.warns(what + " saved in plain text. Enable encryption in Settings → Profile security.")
	}
}

// Keep Tab and Enter in field order even when the dialog scrolls.
func (f *form) passFields(rating *vault.Rating, labels []string, fields ...*string) {
	for i, field := range fields {
		focus := func(j int) {
			if e := f.k.eds[fields[j]]; e != nil {
				f.UI.focus = e.ed
				f.wake()
			}
		}
		opts := opt{secret: true, focus: i == 0}
		if i+1 < len(fields) {
			opts.submit = func() { focus(i + 1) }
		}
		ed := f.bind(field, false, opts).ed
		for _, step := range []int{-1, 1} {
			if i+step < 0 || i+step >= len(fields) {
				continue
			}
			filter := key.Filter{Focus: ed, Name: key.NameTab}
			if step < 0 {
				filter.Required = key.ModShift
			}
			for {
				ev, ok := f.gtx.Event(filter)
				if !ok {
					break
				}
				if k, ok := ev.(key.Event); ok && k.State == key.Press {
					focus(i + step)
				}
			}
		}
		before := *field
		f.text(labels[i], field, opts)
		if before != *field {
			if i == len(fields)-2 {
				*rating = vault.Rate(*field)
			}
			if d := f.top(); d != nil && !d.missing {
				d.problem = ""
			}
		}
		if i == len(fields)-2 {
			f.passphraseFeedback(*rating, *field, *fields[i+1], false)
		}
	}
}
