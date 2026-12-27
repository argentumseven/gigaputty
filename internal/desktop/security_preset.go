package desktop

import (
	"errors"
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

func (u *UI) editSecurity() {
	d := u.show("Security preset")
	d.width = 680
	v := app.SecurityProfile(u.a)
	if v.Mode != app.CustomSecurity {
		v.Off = nil
		v.Volatile = false
	}
	machine := app.MachineRestrictions(u.a)
	disabled := map[string]bool{}
	for _, n := range v.Off {
		disabled[n] = true
	}
	features := []string{"insecureProtocols", "oldEncryption", "savedPasswords", "commandHistory", "localShells", "servers", "scripts", "python", "libraries", "automation", "localAPI"}
	d.body = func(f *form) {
		f.seg("Preset", &v.Mode, options(app.DefaultSecurity, "Default", app.StrictSecurity, "STIG hardening", app.CustomSecurity, "Custom"))
		switch v.Mode {
		case app.StrictSecurity:
			f.head("Restricted interactive access", "For SSH-2, SCP, SFTP and serial consoles. Provision trusted host keys first. SSH tunneling, automatic sign-in steps, command buttons, scripts, triggers, local shells, servers, automation and the API are disabled.")
			f.plain("Stored credentials stay untouched and unavailable. Prompts use memory only. Logs, recordings, configuration capture, history and workspace restoration are disabled. Pasting requires confirmation.")
			f.plain("Use direct connections only. Proxies, jump hosts, the SSH agent, terminal file transfers, broadcast typing, browser links, CSV exports and settings sync are disabled.")
			if !slices.Contains(machine, "oldEncryption") {
				f.note("Quick connect can request a one-time SSH exception for a trusted device under maintenance. Exceptions are never saved.")
			}
			f.warns("Manual lock or 10 minutes without input ends the session and closes all connections. This preset alone does not establish DoD compliance, MFA or validated cryptography.")
			if !u.profileKey.StrongPassphrase() {
				f.fails(app.StrictRequirements)
			}
		case app.CustomSecurity:
			f.toggle("Temporary credentials only", &v.Volatile)
			f.note("When enabled, stored credentials and command history are unavailable. Existing entries stay on disk. Button text and usernames still follow profile encryption.")
			f.caption("Turn off these features")
			for _, id := range features {
				name := policy.Names[id]
				if slices.Contains(machine, id) {
					f.note(name + " · disabled by administrator")
					continue
				}
				if v.Volatile && (id == "savedPasswords" || id == "commandHistory") {
					f.note(name + " · disabled by temporary-only mode")
					continue
				}
				f.toggled(name, disabled[id], func(on bool) { disabled[id] = on })
			}
		default:
			f.head("Standard settings", "Use your normal connection, history and credential preferences. Changing presets leaves your encryption choice, stored files and machine restrictions in place.")
		}
		f.note("Applying a preset reopens GigaPuTTY and ends current sessions. Save your work first.")
		if list := u.ends(); len(list) > 0 {
			f.warns(strings.Join(list, "\n"))
		}
	}
	d.ready = func() string {
		if v.Strict() && !u.profileKey.StrongPassphrase() {
			return app.StrictRequirements
		}
		return ""
	}
	d.click = "Click Apply and reopen to confirm."
	d.ok("Apply and reopen", func() error {
		if v.Strict() && !u.profileKey.StrongPassphrase() {
			return errors.New(app.StrictRequirements)
		}
		v.Off = nil
		if v.Mode == app.CustomSecurity {
			for _, id := range features {
				if disabled[id] {
					v.Off = append(v.Off, id)
				}
			}
		}
		if err := app.SaveSecurity(u.a, v); err != nil {
			return err
		}
		u.restartSecurity, u.quitting = true, true
		u.wake()
		return nil
	})
}
