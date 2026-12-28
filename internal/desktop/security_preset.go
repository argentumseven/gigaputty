package desktop

import (
	"maps"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/policy"
)

func securityName(mode string) string {
	switch mode {
	case app.StrictSecurity:
		return "STIG hardening"
	case app.CustomSecurity:
		return "Custom"
	default:
		return "Default"
	}
}

// presetChoice is a preset that is being chosen, for a new profile or for the
// one that is open.
type presetChoice struct {
	mode     string
	volatile bool
	off      map[string]bool
	machine  []string // off for everyone
}

var presets = options(app.DefaultSecurity, "Default", app.StrictSecurity, "STIG hardening", app.CustomSecurity, "Custom")

// The features that the custom preset can turn off.
var features = []string{"insecureProtocols", "oldEncryption", "savedPasswords", "commandHistory", "localShells", "servers", "scripts", "python", "libraries", "automation", "localAPI"}

func newPresetChoice(a *app.App) *presetChoice {
	v := app.SecurityProfile(a)
	c := &presetChoice{mode: v.Mode, off: map[string]bool{}, machine: app.MachineRestrictions(a)}
	if v.Mode == app.CustomSecurity {
		c.volatile = v.Volatile
		for _, n := range v.Off {
			c.off[n] = true
		}
	}
	return c
}

func (c *presetChoice) strict() bool { return c.mode == app.StrictSecurity }

func (c *presetChoice) security() app.Security {
	v := app.Security{Mode: c.mode}
	if c.mode == app.CustomSecurity {
		v.Volatile = c.volatile
		for _, id := range features {
			if c.off[id] {
				v.Off = append(v.Off, id)
			}
		}
	}
	return v
}

func (c *presetChoice) features(f *form) {
	f.toggle("Temporary credentials only", &c.volatile)
	f.note("When enabled, stored credentials and command history are unavailable. Existing entries stay on disk. Button text and usernames still follow profile encryption.")
	f.caption("Turn off these features")
	for _, id := range features {
		name := policy.Names[id]
		if slices.Contains(c.machine, id) {
			f.note(name + " · disabled by administrator")
			continue
		}
		if c.volatile && (id == "savedPasswords" || id == "commandHistory") {
			f.note(name + " · disabled by temporary-only mode")
			continue
		}
		f.toggled(name, c.off[id], func(on bool) { c.off[id] = on })
	}
}

// startPreset is the choice for a new profile. The dialog has room for a line
// or two about it.
func (u *UI) startPreset(f *form, c *presetChoice) {
	switch c.mode {
	case app.StrictSecurity:
		f.warns("SSH, SCP, SFTP and serial only. No saved passwords, scripts, logs or history. Buttons work. A device needs a trusted host key first. Signs out after 10 idle minutes.")
	case app.CustomSecurity:
		text := "Choose features to turn off…"
		if n := len(c.security().Off); n > 0 {
			text = plural(n, "One feature is off", "features are off") + firstIf(c.volatile, ", temporary credentials only", "") + ". Change…"
		} else if c.volatile {
			text = "Temporary credentials only. Change…"
		}
		f.button(btn{name: text, fn: func() {
			next := *c
			next.off = maps.Clone(c.off)
			d := u.show("Custom preset")
			d.width = 560
			d.body = next.features
			d.ok("Use these", func() error { *c = next; return nil })
		}})
	}
}

func (u *UI) editSecurity() {
	d := u.show("Security preset")
	d.width = 680
	v := newPresetChoice(u.a)
	d.body = func(f *form) {
		f.seg("Preset", &v.mode, presets)
		switch v.mode {
		case app.StrictSecurity:
			f.head("Restricted interactive access", "For SSH-2, SCP, SFTP and serial consoles. Provision trusted host keys first. SSH tunneling, automatic sign-in steps, scripts, triggers, local shells, servers, automation and the API are disabled.")
			f.plain("Stored credentials stay untouched and unavailable. Prompts use memory only. Logs, recordings, configuration capture, history and workspace restoration are disabled. Pasting requires confirmation.")
			f.plain("Buttons, macros and snippets work when you start them. As in every preset, none of them can have a password in it or send a saved one.")
			f.plain("Use direct connections only. Proxies, jump hosts, the SSH agent, terminal file transfers, broadcast typing, browser links, CSV exports and settings sync are disabled.")
			if !slices.Contains(v.machine, "oldEncryption") {
				f.note("Quick connect can request a one-time SSH exception for a trusted device under maintenance. Exceptions are never saved.")
			}
			f.warns("Manual lock or 10 minutes without input ends the session and closes all connections. This preset alone does not establish DoD compliance, MFA or validated cryptography.")
			if !u.profileKey.StrongPassphrase() {
				f.fails(app.StrictRequirements)
			}
		case app.CustomSecurity:
			v.features(f)
		default:
			f.head("Standard settings", "Use your normal connection, history and credential preferences. Changing presets leaves your encryption choice, stored files and machine restrictions in place.")
		}
		f.note("Applying a preset reopens GigaPuTTY and ends current sessions. Save your work first.")
		if list := u.ends(); len(list) > 0 {
			f.warns(strings.Join(list, "\n"))
		}
	}
	d.ready = func() string {
		if v.strict() && !u.profileKey.StrongPassphrase() {
			return app.StrictRequirements
		}
		return ""
	}
	d.click = "Click Apply and reopen to confirm."
	d.ok("Apply and reopen", func() error {
		if err := app.SaveSecurity(u.a, v.security()); err != nil { // checks the passphrase as well
			return err
		}
		u.restartSecurity, u.quitting = true, true
		u.wake()
		return nil
	})
}
