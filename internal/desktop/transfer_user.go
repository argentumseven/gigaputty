package desktop

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func (u *UI) importButton(start *dialog, users []vault.User) btn {
	return btn{name: "Import profile…", icon: "folder", fn: func() {
		if start.busy {
			return
		}
		d := u.show("Import a portable profile")
		d.width = 610
		proposed := proposedName(users)
		name := proposed
		var dir, pass string
		profileName := func() (string, error) { return vault.UserName(first(strings.TrimSpace(name), proposed), users) }
		d.body = func(f *form) {
			f.plain("Make a new local user on this computer. The portable folder stays unchanged. Use the portable passphrase to sign in.")
			f.path("Portable folder", &dir, "Choose the folder containing profile.key", pathDir)
			f.text("Profile name", &name, opt{focus: true, hint: proposed})
			f.text("Portable passphrase", &pass, opt{secret: true})
			f.warns("Import only your own trusted profile. It can include saved login and enable passwords, scripts, buttons, automation and trusted host keys.")
			f.note(profileLimits)
			if d.busy {
				f.note("Verifying and encrypting this user’s files…")
			}
		}
		d.ready = func() string {
			if !filepath.IsAbs(strings.TrimSpace(dir)) {
				return "Choose the portable folder containing profile.key."
			}
			if _, err := profileName(); err != nil {
				return sentence(err.Error())
			}
			if pass == "" {
				return "Enter the portable passphrase."
			}
			return ""
		}
		d.click = "Click Import user to make a new local copy."
		d.ok("Import user", func() error {
			folder, password := strings.TrimSpace(dir), pass
			user, err := profileName()
			if err != nil {
				return err
			}
			pass = ""
			d.k.clear()
			d.k = newKeep()
			d.next()
			var dst string
			u.work(d, func() error {
				var err error
				dst, err = vault.ImportUser(u.userRoot, folder, user, password, u.instanceRing, history.Transfer)
				return err
			}, func() {
				u.finish(d)
				u.finish(start)
				if err := u.PrepareUsers(u.userRoot, dst, false); err != nil {
					u.info("Cannot reopen sign-in", err.Error())
					return
				}
				u.toast("Profile imported. Sign in with the portable passphrase.")
			})
			return nil
		})
	}}
}

func (u *UI) exportUser() {
	d := u.show("Export portable profile")
	d.width = 630
	var dir, pass, again string
	auto := u.profileKey.Automatic()
	rating := vault.Rate("")
	d.body = func(f *form) {
		f.plain("Create an independent encrypted folder for " + u.profileKey.UserName() + ". Close active sessions and save any edits first.")
		f.path("Destination folder", &dir, "Choose where to create the portable folder", pathDir)
		if auto {
			f.passFields(&rating, []string{"Portable passphrase", "Repeat portable passphrase"}, &pass, &again)
			f.note("A portable copy always needs a passphrase. Your local sign-in stays unchanged.")
		} else {
			f.text("Master passphrase", &pass, opt{secret: true, focus: true})
			f.note("Re-enter your passphrase. The portable copy will use this same passphrase.")
		}
		f.warns("Includes saved login and enable passwords, automation secrets, scripts, trust records, history, managed logs and settings. Excludes external files, live sessions and temporary credentials.")
		f.note(portableLimits)
		if d.busy {
			f.note("Encrypting the portable copy…")
		}
	}
	d.ready = func() string {
		if !filepath.IsAbs(strings.TrimSpace(dir)) {
			return "Choose a destination folder."
		}
		if auto {
			return passphraseProblem(rating, pass, again)
		}
		if pass == "" {
			return "Enter your master passphrase."
		}
		return ""
	}
	d.click = "Click Export profile to confirm."
	d.ok("Export profile", func() error {
		if u.profileKey.ScreenLocked() {
			return errors.New("unlock the profile first")
		}
		folder, password := strings.TrimSpace(dir), pass
		pass, again = "", ""
		d.k.clear()
		d.k = newKeep()
		d.next()
		u.saveSettings()
		var dst string
		u.work(d, func() error {
			var err error
			dst, err = app.ExportUser(u.a, folder, password)
			return err
		}, func() {
			u.finish(d)
			u.info("Portable profile saved", "Keep this whole folder together. On the next computer choose Import profile… at sign-in, or place the folder inside gigaputty-data/local-users before launching GigaPuTTY.\n\n"+dst)
		})
		return nil
	})
}
