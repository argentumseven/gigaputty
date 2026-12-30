package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"gioui.org/io/key"

	"github.com/argentumseven/gigaputty/internal/vault"
)

const profileRisks = "• Anyone who can open GigaPuTTY under your sign-in can use saved login and enable passwords.\n" +
	"• Button commands, usernames, scripts, logs and automation data are readable in the open app.\n" +
	"• An idle timeout can end connections. Anyone can still reopen this user. Set a passphrase later in Profile security."

const freshFolder = "To keep this profile and try a fresh one, use -dir with a new empty folder."

const profileLimits = "Keep this folder in place. Losing this computer’s local key or forgetting your passphrase can permanently block access. Export a portable copy before moving."
const portableLimits = "Anyone with this folder and its passphrase can open the copy. Deleting it or changing the passphrase affects only this copy. A forgotten passphrase cannot be recovered."

// PrepareProfile completes before starting sessions, APIs or background work.
func (u *UI) PrepareProfile(dir string, force bool) error {
	protected, asked, err := vault.ProfileState(dir)
	automatic := protected && vault.IsAutomaticProfile(dir)
	previous := err == nil && vault.PreviousVault(dir)
	// Respect a previous choice to skip the startup prompt. A legacy vault
	// that needs its own password must be imported interactively first.
	if err == nil && !force && asked && !previous && (automatic || !protected) {
		u.profileKey, err = vault.OpenInstance(dir, "", !protected, u.instanceRing)
		if err == nil {
			return nil
		}
	}
	u.applyLook()
	u.waitingProfile = true
	setup := !protected || automatic
	d := u.show(firstIf(setup, "Protect your GigaPuTTY profile", "Unlock GigaPuTTY"))
	d.width, d.no = 660, "Quit"
	d.cancel = func() { u.quitting = true }
	remove := btn{name: "Delete profile…", tip: "Delete this profile and its key without unlocking it", fn: func() {
		if !d.busy && u.top() == d {
			u.confirmProfileDelete(dir, d)
		}
	}}
	if asked || err != nil {
		if _, e := vault.PlanReset(dir); e == nil {
			d.left = []btn{remove}
		}
	}
	var pass, again, old string
	ready := func(p *vault.Profile) {
		pass, again, old = "", "", ""
		u.profileKey, u.waitingProfile = p, false
		u.finish(d)
	}
	if err != nil {
		d.title = "Profile recovery"
		d.body = func(f *form) {
			f.note(dir)
			f.fails(sentence(err.Error()))
			f.plain(freshFolder)
			u.temporaryButton(f, d)
		}
		d.stay = true
		d.ok("Try again", func() error {
			u.finish(d)
			return u.PrepareProfile(dir, force)
		})
		return nil
	}
	legacy := protected && vault.LegacyProfile(dir)
	rating := vault.Rate("")
	d.body = func(f *form) {
		f.note(dir)
		if previous {
			f.text("Previous vault passphrase", &old, opt{secret: true, focus: true})
			f.note("One-time import of your saved passwords. After setup they unlock with GigaPuTTY.")
		}
		if setup {
			f.plain("GigaPuTTY encrypts your saved data automatically. Add a master passphrase to require it at startup and when the workspace locks.")
			f.passFields(&rating, []string{"Master passphrase", "Repeat master passphrase"}, &pass, &again)
			f.head("Without a passphrase", "Files stay encrypted. GigaPuTTY opens automatically.")
			f.warns(profileRisks)
			f.note(profileLimits)
		} else {
			f.text("Master passphrase", &pass, opt{secret: true, focus: !previous})
			if legacy {
				f.warns("Unlocking upgrades this profile to a unique local key. " + profileLimits)
			}
			f.note("Forgot your passphrase? Nobody can recover it. Delete profile… removes this profile, so that you can create a new one.")
			f.note(freshFolder)
		}
		if d.busy {
			f.note("Opening profile… Keep this window open while existing files are protected.")
		} else if d.problem != "" && !d.missing {
			u.temporaryButton(f, d)
		}
	}
	open := func(value string) {
		prev := old
		d.busy, d.problem = true, ""
		go func() {
			p, e := vault.OpenWithVault(dir, firstIf(automatic, "", value), !protected, u.instanceRing, prev)
			if e == nil && automatic && value != "" {
				if e = p.ChangePassphrase("", value); e != nil {
					p.Close()
				}
			}
			u.post(func() {
				d.busy = false
				if e == nil {
					ready(p)
					return
				}
				// Recheck the key state in case an interrupted conversion has
				// already written the envelope or imported the old vault.
				u.finish(d)
				_ = u.PrepareProfile(dir, true)
				if retry := u.top(); retry != nil {
					retry.problem = e.Error()
				}
			})
		}()
	}
	if setup {
		d.ready = func() string { return passphraseProblem(rating, pass, again) }
		d.left = append([]btn{{name: "Without passphrase…", fn: func() {
			if d.busy {
				return
			}
			q := u.confirmDanger("Open without a passphrase?", profileRisks+"\n\n"+profileLimits, "Use without passphrase", func() { open("") })
			q.width, q.no, q.safe = 590, "Go back", true
		}}}, d.left...)
	}
	d.ok(firstIf(setup, "Set passphrase", "Unlock"), func() error {
		if pass == "" {
			return errors.New("enter your master passphrase")
		}
		open(pass)
		return nil
	})
	return nil
}

// Deleting is offered before Attach. No login, API, server or session is running.
func (u *UI) confirmProfileDelete(dir string, start *dialog) {
	plan, err := vault.PlanReset(dir)
	if err != nil {
		start.problem = sentence(err.Error())
		return
	}
	d := u.show("Delete this profile?")
	var selected string
	var portable bool
	if u.userRoot != "" {
		users, err := vault.Users(u.userRoot, u.instanceRing)
		if err != nil {
			u.finish(d)
			start.problem = err.Error()
			return
		}
		for _, user := range users {
			if user.Dir == dir {
				selected, portable = user.Name, user.Portable
			}
		}
		if selected == "" {
			u.finish(d)
			start.problem = "The selected user changed. Reopen GigaPuTTY."
			return
		}
	}
	d.width, d.no, d.danger = 600, "Cancel", true
	d.click = "Use Delete profile to confirm."
	var typed string
	d.body = func(f *form) {
		if selected != "" {
			f.head(selected, "")
		}
		f.caption("Profile folder")
		f.plain(dir)
		if u.userRoot != "" {
			f.plain("It disappears from the list with its sessions, buttons, settings and saved passwords. The other profiles stay as they are.")
		}
		f.warns("You cannot undo this. It destroys the key of the profile and deletes everything in the folder above, also files that you put there yourself.")
		f.plain(plural(plan.Count(), "One item", "items") + " at the top level. Every subfolder will be emptied and removed.")
		if portable {
			f.note("Other portable copies still open with their own passphrase. Linked files and folders are left alone.")
		} else {
			f.note("Linked locations and portable exports are left alone. Local copies and external logs that depend on this key may become unreadable.")
		}
		if d.busy {
			f.plain("Deleting the profile… Keep this window open.")
		} else {
			f.text("Type DELETE to confirm", &typed, opt{mono: true, focus: true, submit: func() {}})
		}
	}
	d.ready = func() string {
		return firstIf(typed != "DELETE", "Type DELETE, then click Delete profile.", "")
	}
	d.ok("Delete profile", func() error {
		typed = ""
		d.k.clear()
		d.k = newKeep()
		d.next()
		u.work(d, func() error { return plan.ResetWithKeyring(u.instanceRing) }, func() {
			u.finish(d)
			u.finish(start)
			if u.userRoot != "" {
				if dir != u.userRoot {
					_ = os.Remove(dir)
				} // only if empty
				if err := u.PrepareUsers(u.userRoot, "", false); err != nil {
					u.info("Cannot return to sign-in", err.Error())
				}
				u.toast(selected + " is deleted.")
				return
			}
			if err := u.PrepareProfile(dir, true); err != nil {
				u.info("Cannot start setup", err.Error())
				return
			}
			u.toast("The profile is deleted. Choose how to protect the new one.")
		})
		return nil
	})
}

func (u *UI) ProfilePending() bool       { return u.waitingProfile }
func (u *UI) ProfileKey() *vault.Profile { return u.profileKey }
func (u *UI) RestartForProfile() bool    { return u.restartProfile }

func (u *UI) profileSettings(f *form) {
	if warning := vault.MemoryWarning(); warning != "" {
		f.warns(warning)
	}
	if u.userRoot != "" {
		f.head("User · "+first(u.profileKey.UserName(), "Temporary workspace"), "Settings, sessions, credentials and the security preset belong to this user.")
		if u.profileKey.Portable() {
			f.head("Portable · "+u.profileKey.PortableID(), "A computer that has not opened this profile yet lists it by this ID. Close GigaPuTTY before moving the entire user folder.")
			f.note(u.state.Dir)
		}
		actions := []btn{{name: "Switch user…", icon: "user", fn: u.switchUser}}
		if u.canRenameProfile() {
			actions = append(actions, btn{name: "Rename profile…", icon: "edit", fn: u.renameProfile})
		}
		restricted := u.isOff("savedPasswords") || u.isOff("commandHistory")
		persistent := u.profileKey != nil && !u.profileKey.Temporary()
		if persistent && !restricted {
			actions = append(actions, btn{name: "Export portable profile…", icon: "folder", fn: u.exportUser})
		}
		f.buttons(actions...)
		if persistent && restricted {
			f.note("Profile export is unavailable while saved credentials or command history are restricted.")
		}
	}
	if u.profileKey.Temporary() {
		f.head("Temporary encrypted workspace", "The key lives only in memory. Closing this workspace permanently loses its settings, passwords and encrypted files. Restart GigaPuTTY to open or create a persistent profile.")
		return
	}
	f.head("Security preset · "+securityName(u.security.Mode), "These settings apply to this profile. Computer policy always takes precedence.")
	f.button(btn{name: "Change security preset…", icon: "shield", fn: u.editSecurity})
	if u.profileKey == nil {
		f.head("Profile encryption is off", "GigaPuTTY opens without a passphrase and the workspace stays unlocked. Set a master passphrase to protect this folder on disk.")
		f.warns(profileRisks)
		f.button(btn{name: "Set master passphrase…", icon: "lock", pri: true, fn: func() { u.setupProfile(false) }})
	} else {
		if u.profileKey.Automatic() {
			f.head("Encrypted storage · No passphrase", "Selecting this user opens the profile without authentication.")
			f.warns(profileRisks)
			if u.userRoot != "" {
				u.startToggle(f, u.profileKey.Directory())
			}
			f.lockTimeout("Sign out after inactivity")
			f.button(btn{name: "Set master passphrase…", icon: "lock", pri: true, fn: u.changeProfilePass})
		} else {
			f.head("Profile encryption is on", "Your master passphrase unlocks the workspace and saved passwords together.")
			if u.security.Strict() {
				f.warns("After 10 minutes without input, or on manual lock, GigaPuTTY closes all connections and jobs and returns to the unlock screen. Unsaved edits are lost.")
			} else {
				f.lockTimeout("Sign out after inactivity")
				f.note("Idle sign-out ends connections, transfers and servers and closes the profile. Choose Never to disable it. Lock now keeps sessions connected and blocks input and credential use.")
			}
			f.buttons(btn{name: firstIf(u.security.Strict(), "Sign out now", "Lock now"), icon: "lock", pri: true, tip: u.keysFor("profile-lock"), fn: u.lockNow}, btn{name: "Change master passphrase…", fn: u.changeProfilePass})
		}
	}
	if u.profileKey != nil && !u.security.Strict() {
		f.head("Use a file outside GigaPuTTY", "Open recordings in the player, configurations in Compare and scripts in the editor. Export a readable copy only if another program needs it.")
		f.button(btn{name: "Export readable copy…", fn: u.exportProfileCopy})
		f.note("If a log ends mid-record, you can save its verified entries as a separate, incomplete text file.")
	}
	f.head("Delete this profile", "Removes it with its key and everything in its folder. You can do this at sign-in too, for every profile and without its passphrase.")
	f.button(btn{name: "Delete profile…", icon: "trash", danger: true, fn: func() { u.setupProfile(true) }})
	f.head("What stays in memory", "Unsaved prompts, one-time credentials and temporary logins can remain in memory until the tab closes, the workspace locks or the app exits. External programs, the OS clipboard, swap and crash dumps have separate lifetimes.")
	f.head("What can be saved", "Usernames, automation definitions and button text follow profile encryption. Login and enable passwords saved through password fields use the encrypted vault. A button cannot have a password in it.")
	f.head("Backups and recovery", firstIf(u.profileKey.Portable(), portableLimits, profileLimits))
	if u.security.Strict() {
		f.head("Restricted transfers", "Use SFTP or SCP with a trusted SSH host. TFTP, FTP, terminal transfer protocols, profile export and settings sync are disabled. Protect any files you download.")
		return
	}
	f.head("What stays outside the profile", "Downloads, CSV exports, files from scripts and old logs outside the profile may remain readable. Use full-disk encryption and protect backups. Choose Encrypted sync when sharing settings.")
	f.head("Saved passwords", "Use the password vault or a prompt instead of putting a password in a command. A device or shell may record anything you send.")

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
				key := u.profileKey
				if key == nil || u.security.Strict() {
					return
				}
				u.task(func() error {
					if err := key.ExportCopy(src, dst); errors.Is(err, vault.ErrIncompleteLog) {
						u.post(func() { u.offerLogRecovery(key, src) })
						return nil
					} else if err != nil {
						return err
					}
					u.post(func() { u.toast("Unencrypted copy saved in " + dst) })
					return nil
				})
			})
		})
	})
}

func (u *UI) offerLogRecovery(key *vault.Profile, src string) {
	if u.security.Strict() || u.profileKey != key || u.gate != nil {
		return
	}
	u.confirmDanger("Recover part of this log?", filepath.Base(src)+" ends in a partial record. The original is unchanged. Only verified entries can be saved. The new text file will be marked incomplete and unencrypted. It may contain passwords or tokens.", "Choose text file…", func() {
		u.picker("Save incomplete log as text", filepath.Base(src)+".recovered.txt", false, false, true, func(paths []string) {
			if len(paths) == 0 || u.security.Strict() || u.profileKey != key || u.gate != nil {
				return
			}
			dst := paths[0]
			u.task(func() error {
				if err := key.RecoverLog(src, dst); err != nil {
					return err
				}
				u.post(func() { u.toast("Incomplete, unencrypted log saved in " + dst) })
				return nil
			})
		})
	})
}

func (u *UI) setupProfile(remove bool) {
	title := "Set a master passphrase?"
	msg := "GigaPuTTY will close this workspace and reopen the same profile at the passphrase setup screen. Save your edits first. Existing profile data will be encrypted after you choose a passphrase."
	button := "Reopen for setup"
	if remove {
		title, button = "Close this profile to delete it?", "Close and continue"
		msg = "GigaPuTTY closes this workspace, shows what will be deleted and asks once more. Nothing is deleted before that."
	}
	if list := u.ends(); len(list) != 0 {
		msg += "\n\n" + strings.Join(list, "\n")
	}
	u.confirm(title, msg, button, func() { u.restartProfile = true; u.quitting = true; u.wake() })
}

func (u *UI) changeProfilePass() {
	adding := u.profileKey.Automatic()
	d := u.show(firstIf(adding, "Set master passphrase", "Change master passphrase"))
	var now, next, repeat string
	rating := vault.Rate("")
	d.width = 610
	d.ready = func() string {
		if !adding && now == "" {
			return "Enter your current master passphrase."
		}
		return passphraseProblem(rating, next, repeat)
	}
	d.body = func(f *form) {
		if adding {
			f.passFields(&rating, []string{"New master passphrase", "Repeat new master passphrase"}, &next, &repeat)
		} else {
			f.passFields(&rating, []string{"Current master passphrase", "New master passphrase", "Repeat new master passphrase"}, &now, &next, &repeat)
		}
		if u.profileKey.Portable() {
			f.note("The sign-in ID will change. Existing copies keep their old passphrase. Protect older copies of profile.key.")
		} else {
			f.note("GigaPuTTY replaces this user’s local key. Local backups with an older profile.key will no longer unlock. Portable exports are unchanged.")
		}
	}
	d.ok(firstIf(adding, "Set passphrase", "Change passphrase"), func() error {
		a, b := now, next
		u.saveSettings()
		u.work(d, func() error { return u.profileKey.ChangePassphrase(a, b) }, func() {
			if adding && u.userRoot != "" && u.startDir == u.profileKey.Directory() {
				u.setStart("")
			}
			u.finish(d)
			u.changed()
			u.activeNow()
			u.toast("Master passphrase saved.")
		})
		return nil
	})
}

// Keep the warning close to the material being saved, even over a modal.
func (f *form) profileWarning(what string) {
	if f.profileKey == nil {
		f.warns(what + " saved in plain text. Enable encryption in Settings → Profile security.")
	} else if f.profileKey.Automatic() && !f.profileKey.Temporary() {
		f.note("Encrypted on disk. Anyone who opens this profile can use it. Set a passphrase in Profile security.")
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
		opts := opt{secret: true, focus: i == 0 && f.k.auto == nil}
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
