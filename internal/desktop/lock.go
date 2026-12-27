package desktop

// The lock screen has its own control tree, editors and focus. Keep draining
// the main window's event queue (including terminal output and acknowledgements)
// without drawing it or giving any of its controls keyboard or pointer events.
func (u *UI) lockWindow() *UI {
	if u.gate != nil {
		return u.gate
	}
	u.closePopover()
	u.carry, u.cast, u.next, u.focus = nil, nil, nil, nil
	u.clipPending, u.clipRead, u.clipWrite = false, nil, ""
	u.toasts, u.tipText, u.lastKey = nil, "", chord{}
	g := newWindow(u.wake, u.theme)
	g.palette, g.uiFont, g.reduceMotion = u.palette, u.uiFont, u.reduceMotion
	g.reader, g.strict = u.reader, u.strict
	u.gate = g
	d := g.show("GigaPuTTY locked")
	d.required = true
	d.left = []btn{{name: "Quit…", fn: u.quitLocked}}
	var pass string
	d.body = func(f *form) {
		f.plain("Your sessions stay connected. Enter your master passphrase to resume.")
		if d.busy {
			f.note("Unlocking…")
		} else {
			f.text("Master passphrase", &pass, opt{focus: true, secret: true})
		}
	}
	d.ready = func() string { return firstIf(pass == "", "Enter your master passphrase.", "") }
	d.ok("Unlock", func() error {
		value := pass
		d.k.clear()
		d.k = newKeep()
		d.next()
		g.work(d, func() error { return u.profileKey.UnlockScreen(value) }, func() {
			// Leave this frame with the gate. Resume on a fresh input frame
			// so Enter and the last click cannot answer a waiting dialog.
			g.finish(d)
			g.Stop()
			u.gate = nil
			u.changed()
			u.refocus()
		})
		return nil
	})
	return g
}

func (u *UI) lockNow() {
	u.profileKey.LockScreen()
	u.wake()
}

func (u *UI) quitLocked() {
	g := u.lockWindow()
	if d := g.top(); d != nil && (d.busy || d.quit) {
		return
	}
	d := g.confirmDanger("Quit GigaPuTTY?", "This closes all sessions and stops running jobs. Unsaved changes will be lost.", "Quit", func() { u.quitting = true; u.wake() })
	d.quit, d.safe = true, true
}
