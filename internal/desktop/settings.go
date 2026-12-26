package desktop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func (u *UI) settings() {
	prev := u.state.Settings
	s := clone(prev)
	d := u.show("Settings")
	term := d.addPage("Terminal", "script")
	applyTerm := u.fields(term, &s.Terminal)
	presets := d.addPage("Layout and tools", "split")
	names := map[string]string{"full": "All tools", "network": "Network equipment", "admin": "Server administration"}
	layoutName := u.choice(presets, "Workspace layout", first(names[u.preset], names["full"]), names["full"], names["network"], names["admin"])
	presets.note("Presets change the visible tools and button bar. Open connections, services and refresh schedules stay in place.")
	side := presets.toggle("Show session list", !u.hideSide)
	bar := presets.toggle("Show button bar", !u.hideBar)
	automation := presets.toggle("Show automation", !u.hideAutomation)
	servers := presets.toggle("Show built-in servers", !u.hideServers)
	layoutName.change = func() {
		side.check = true
		bar.check = layoutName.value() != names["admin"]
		automation.check = layoutName.value() != names["network"]
		servers.check = layoutName.value() == names["full"]
	}
	general := d.addPage("Preferences", "settings")
	apply := u.fields(general, &s, "Keymap", "Terminal", "Highlight", "OverANSI", "Logging", "Authorities", "KeepAlive", "ScriptDir", "PythonPath", "VaultLockMin", "KeepLogDays")
	network := d.addPage("Connections", "link")
	network.section("Keep alive")
	keep := u.fields(network, &s.KeepAlive)
	network.section("Certificate authorities")
	ca := u.fields(network, &s.Authorities)
	look := d.addPage("Highlighting", "eye")
	look.item("palette", "Edit rules", "", u.highlights)
	ansi := look.toggle("Apply rules over ANSI colors", s.OverANSI)
	rules := u.fields(look, &s.Highlight)
	log := d.addPage("Logging", "files")
	logApply := u.fields(log, &s.Logging)
	extra := d.addPage("Storage and tools", "folder")
	extra.item("lock", "Passwords and credentials", "", u.vaultDialog)
	extra.item("shield", "Known hosts and authorities", "", u.trust)
	extra.item("folder", "Profile and privacy", u.state.Dir, u.storage)
	extra.item("script", "Python and libraries", "", u.pythonDialog)
	tools := u.only(extra, &s, "ScriptDir", "PythonPath", "VaultLockMin", "KeepLogDays")
	sync := d.addPage("Encrypted sync", "copy")
	sync.note("Preview an encrypted snapshot before you import or export it. Keep an independent backup. Passwords and SSH keys stay on this computer.")
	sync.item("upload", "Export…", "Write a snapshot", func() { u.exchange(true) })
	sync.item("download", "Import…", "Read a trusted snapshot", func() { u.exchange(false) })
	keys := d.addPage("Shortcuts", "commands")
	keys.note("Use a chord such as Ctrl+Shift+H or Alt+T. Leave blank to disable a shortcut.")
	bindings := map[string]*field{}
	for _, a := range commands {
		if bindings[a.id] != nil {
			continue
		}
		chord := a.chord
		if v, ok := s.Keymap[a.id]; ok {
			chord = v
		}
		f := keys.edit(a.name, chord, a.chord)
		bindings[a.id] = f
	}
	guide := d.addPage("Quick guide", "help")
	guide.section("Connect")
	guide.note("Alt+Q opens quick connect. Enter ops@switch:2222 or choose a local shell with Alt+T. Check the host key and production marker before signing in.")
	guide.section("Workspaces")
	guide.note("Ctrl+1 splits right and Ctrl+2 splits below. Alt+Z fills the workspace or restores the tiles. Alt+X searches sessions, tools and commands.")
	guide.section("Send to a console")
	guide.note("Alt+G selects broadcast targets. Escape stops broadcasting in the terminal. Check each destination before sending. Strict paste waits for a complete echo before Enter. Check the device before retrying uncertain lines.")
	guide.section("Self-hosted AI controls")
	guide.note("Use Alt+B to choose AI tools (shell), Hermes Agent, Ollama chat or llama.cpp chat. Choose the running program. A pencil means the button inserts text for you to finish.")
	guide.section("Privacy")
	guide.note("Private sessions skip automatic logs, history and restore. External commands, device history, exports and the clipboard can still leave records.")
	guide.note("GigaPuTTY " + app.Version)
	d.ok("Save", func() error {
		for _, commit := range []func() error{apply, applyTerm, keep, ca, rules, logApply, tools} {
			if err := commit(); err != nil {
				return err
			}
		}
		s.OverANSI = ansi.check
		seen := map[string]string{}
		for id, f := range bindings {
			chord := strings.TrimSpace(f.value())
			key := strings.ToUpper(chord)
			if key != "" && seen[key] != "" {
				return fmt.Errorf("%s is already assigned to %s", chord, seen[key])
			}
			seen[key] = f.label
			if chord == f.detail {
				delete(s.Keymap, id)
				continue
			}
			if s.Keymap == nil {
				s.Keymap = map[string]string{}
			}
			s.Keymap[id] = chord
		}
		if err := u.a.ChangeSettings(prev, s); err != nil {
			return err
		}
		for id, label := range names {
			if label == layoutName.value() {
				u.preset = id
			}
		}
		u.hideSide, u.hideBar = !side.check, !bar.check
		u.hideAutomation, u.hideServers = !automation.check, !servers.check
		u.saveLook()
		return nil
	})
}

func (u *UI) exchange(writing bool) {
	title := firstIf(writing, "Export", "Import") + " encrypted snapshot"
	d := u.show(title)
	pass := d.password("File passphrase")
	var again *field
	if writing {
		again = d.password("Repeat passphrase")
	}
	macros := d.toggle("Include commands and macros from trusted sources", false)
	d.ok("Choose file", func() error {
		secret, include := pass.value(), macros.check
		if secret == "" || again != nil && again.value() != secret {
			return errors.New("Enter a matching file passphrase")
		}
		u.picker(title, firstIf(writing, "sessions.gpsync", ""), false, false, writing, func(paths []string) {
			if len(paths) == 0 {
				return
			}
			fetch(u, func() (store.Preview, error) { return u.a.PreviewExchange(paths[0], secret, writing, include) }, func(v store.Preview) {
				p := u.show("Review encrypted snapshot")
				p.wide = true
				p.note(paths[0])
				p.area("Changes", strings.Join(v.Items, "\n"), true)
				if len(v.Conflicts) > 0 {
					p.area("Conflicts · existing definitions will be kept", strings.Join(v.Conflicts, "\n"), true)
				}
				if len(v.Items) == 0 {
					return
				}
				p.ok(firstIf(writing, "Write", "Apply"), func() error {
					fetch(u, func() (bool, error) { return true, u.a.ApplyExchange(v.ID, false) }, func(bool) {
						u.confirm("Snapshot applied", "Undo is available here until the preview expires or the vault locks.", "Undo", func() { u.task(func() error { return u.a.ApplyExchange(v.ID, true) }) })
					})
					return nil
				})
			})
		})
		return nil
	})
}

func (u *UI) storage() {
	fetch(u, u.a.Kept, func(items []app.Kept) {
		d := u.show("Profile and privacy")
		d.note(u.state.Dir)
		for _, k := range items {
			d.item("trash", k.ID, fmt.Sprintf("%d items  ·  %d bytes  ·  %s", k.Count, k.Size, k.Path), func() {
				u.confirm("Clear "+k.ID+"?", k.Path+"\nThese stored items will be permanently removed.", "Clear", func() { u.finish(d); u.task(func() error { return u.a.ClearKept(k.ID) }) })
			})
		}
	})
}

func (u *UI) vaultDialog() {
	status := u.a.VaultStatus()
	d := u.show("Password vault")
	d.note(fmt.Sprintf("%s   ·   %d saved secrets", first(status.Mode, "No password store"), status.Items))
	d.note(status.Error)
	if status.Locked {
		pass := d.password("Vault passphrase")
		d.ok("Unlock", func() error {
			value := pass.value()
			u.task(func() error { return u.a.VaultUnlock(value) })
			return nil
		})
	} else {
		d.item("lock", "Lock now", "", func() { u.finish(d); u.problem(u.a.VaultLock()) })
		d.item("key", "Saved secrets", "Manage stored passwords and keys", func() {
			fetch(u, u.a.SavedSecrets, func(items []app.SavedSecret) {
				p := u.menu("Saved secrets")
				for _, s := range items {
					p.item("trash", s.For, s.Kind, func() {
						u.confirm("Delete saved secret?", s.For+"\n"+s.Kind, "Delete", func() { u.finish(p); u.task(func() error { return u.a.DeleteSecrets([]string{s.Key}) }) })
					})
				}
			})
		})
	}
	d.item("shield", "Vault protection", "Change passphrase or device binding", func() {
		p := u.show("Vault protection")
		var now *field
		if status.Mode == "passphrase" {
			now = p.password("Current passphrase")
		}
		next := p.password("New passphrase")
		again := p.password("Repeat new passphrase")
		bind := p.toggle("Bind to this device", status.Bound)
		p.note("Device-bound secrets cannot travel with this profile. Keep a backup of your passphrase.")
		p.ok("Apply", func() error {
			if next.value() != again.value() {
				return errors.New("Passphrases do not match")
			}
			if next.value() == "" && !bind.check {
				return errors.New("Enter a passphrase or bind to this device")
			}
			current := ""
			if now != nil {
				current = now.value()
			}
			protection := vault.Protection{Passphrase: next.value(), Bound: bind.check}
			u.finish(d)
			u.task(func() error { return u.a.VaultProtect(current, protection) })
			return nil
		})
	})
	d.section("Shared credentials")
	edit := func(c model.Credential) {
		p := u.show("Shared credential")
		apply := u.fields(p, &c)
		pass := p.password("Login password · leave blank to keep")
		p.ok("Save", func() error {
			if err := apply(); err != nil {
				return err
			}
			value := entered(pass)
			u.finish(d)
			u.task(func() error { _, err := u.a.SaveCredential(c, value); return err })
			return nil
		})
		if c.ID != "" {
			p.alt("Remove", func() {
				u.confirm("Remove credential?", c.Name, "Remove", func() { u.finish(p); u.finish(d); u.task(func() error { return u.a.DeleteCredential(c.ID) }) })
			})
		}
	}
	d.item("add", "New credential", "", func() { edit(model.Credential{}) })
	for _, c := range u.state.Credentials {
		d.item("key", c.Name, c.Username, func() { edit(c) })
	}
	d.item("key", "Generate SSH key", "", u.generateKey)
}

func (u *UI) generateKey() {
	d := u.show("Generate SSH key")
	kind := u.choice(d, "Key type", "ed25519", "ed25519", "ecdsa256", "ecdsa384", "ecdsa521", "rsa2048", "rsa3072", "rsa4096", "ed25519-sk", "ecdsa-sk")
	pin := d.toggle("Ask for the PIN on a security key", false)
	comment := d.edit("Comment", "", "")
	pass := d.password("Key passphrase")
	again := d.password("Repeat passphrase")
	d.ok("Choose path", func() error {
		if pass.value() != again.value() {
			return errors.New("Passphrases do not match")
		}
		k, c, p, verify := kind.value(), comment.value(), pass.value(), pin.check
		u.picker("Save private key", "id_"+strings.ReplaceAll(k, "-", "_"), false, false, true, func(paths []string) {
			if len(paths) > 0 {
				show := func(key *transport.GeneratedKey) {
					if key != nil {
						u.info("Generated key", key.Path+"\n"+key.Fingerprint+"\n"+key.PublicKey)
					}
				}
				if !strings.HasSuffix(k, "-sk") {
					fetch(u, func() (*transport.GeneratedKey, error) { return u.a.GenerateKey(paths[0], k, c, p) }, show)
					return
				}
				wait := u.show("Security key")
				wait.note("Follow the security key prompts. Close this dialog to cancel.")
				wait.cancel = u.a.StopSecurityKey
				go func() {
					key, err := u.a.GenerateSecurityKey(paths[0], k, c, p, verify)
					u.post(func() {
						u.finish(wait)
						if err != nil {
							u.problem(err)
							return
						}
						show(key)
					})
				}()
			}
		})
		return nil
	})
}

func (u *UI) trust() {
	fetch(u, u.a.KnownHosts, func(hosts []transport.KnownHost) {
		d := u.menu("Known hosts and authorities")
		d.wide = true
		d.item("add", "Add SSH certificate authority", "", func() {
			p := u.show("SSH certificate authority")
			host := p.edit("Host patterns", "", "")
			key := p.area("CA public key", "", false)
			p.ok("Trust", func() error {
				err := u.a.AddAuthority(host.value(), key.value())
				if err == nil {
					u.finish(d)
				}
				return err
			})
		})
		d.item("shield", "X.509 authorities", "", func() {
			fetch(u, u.a.X509Authorities, func(items []transport.X509Authority) {
				p := u.menu("X.509 authorities")
				p.item("add", "Trust a CA file…", "", func() {
					u.picker("Choose certificate", "", false, false, false, func(paths []string) {
						if len(paths) > 0 {
							u.confirm("Trust certificate authority?", paths[0], "Trust", func() { u.finish(p); u.task(func() error { _, err := u.a.AddX509Authority(paths[0]); return err }) })
						}
					})
				})
				for _, item := range items {
					p.item("shield", item.Subject, item.ID, func() {
						u.confirm("Remove trusted authority?", item.Subject+"\n"+item.ID, "Remove", func() { u.finish(p); u.problem(u.a.ForgetX509Authority(item.ID)) })
					})
				}
			})
		})
		for _, h := range hosts {
			label := h.Hosts
			if h.Authority {
				label = "CA · " + label
			}
			if h.Revoked {
				label = "Revoked · " + label
			}
			d.item("key", label, h.KeyType+"  "+h.SHA256, func() {
				u.confirm("Forget host key?", label+"\n"+h.SHA256, "Forget", func() { u.finish(d); u.problem(u.a.ForgetHost(h.Line, h.SHA256)) })
			})
		}
	})
}

func (u *UI) editBar(t *tab) {
	var b model.ButtonBar
	if bar := u.barFor(t); bar != nil {
		b = clone(*bar)
	}
	if b.Builtin {
		b.Builtin = false
		b.ID = ""
		b.Name += " copy"
	}
	u.customBar(t, b)
}

func (u *UI) customBar(t *tab, b model.ButtonBar) {
	d := u.show("Edit button bar")
	d.note("Send runs a macro. Insert types a single line into the current terminal without pressing Enter.")
	apply := u.fields(d, &b)
	d.ok("Save", func() error {
		if err := apply(); err != nil {
			return err
		}
		saved, err := u.a.SaveBar(b)
		if err == nil {
			t.bar = saved.ID
			t.page = 0
		}
		return err
	})
	if b.ID != "" {
		d.alt("Delete", func() {
			u.confirm("Delete button bar?", b.Name, "Delete", func() { u.finish(d); u.problem(u.a.DeleteBar(b.ID)) })
		})
	}
}

func (u *UI) snippets() {
	d := u.menu("Snippets")
	d.item("add", "New snippet", "", func() { u.finish(d); u.snippet(model.Snippet{}) })
	for _, s := range u.state.Snippets {
		d.item("file", s.Name, s.Folder, func() { u.finish(d); u.snippet(s) })
	}
}

func (u *UI) snippet(s model.Snippet) {
	s = clone(s)
	d := u.show("Snippet")
	apply := u.fields(d, &s)
	d.ok("Save", func() error {
		if err := apply(); err != nil {
			return err
		}
		_, err := u.a.SaveSnippet(s)
		return err
	})
	if t := u.current(); t != nil && t.online() {
		d.alt("Run…", func() {
			if err := apply(); err != nil {
				d.problem = err.Error()
				return
			}
			u.finish(d)
			u.press(t, model.Button{Action: "send", Label: s.Name, Value: s.Body, Confirm: true})
		})
	}
	if s.ID != "" {
		d.item("trash", "Delete snippet", "", func() {
			u.confirm("Delete snippet?", s.Name, "Delete", func() { u.finish(d); u.problem(u.a.DeleteSnippet(s.ID)) })
		})
	}
}

func (u *UI) highlights() {
	d := u.menu("Highlighting rules")
	d.item("add", "New set", "", func() {
		p := u.show("New set")
		name := p.edit("Name", "", "")
		p.ok("Create", func() error {
			_, err := u.a.SaveRuleSet(keywords.Set{Name: name.value()})
			if err == nil {
				u.finish(d)
			}
			return err
		})
	})
	d.item("upload", "Import highlighting sets", "", func() {
		u.picker("Import highlighting sets", "", false, true, false, func(paths []string) {
			if len(paths) > 0 {
				u.finish(d)
				u.task(func() error { _, err := u.a.ImportRuleSets(paths, ""); return err })
			}
		})
	})
	for _, set := range u.rules.Sets {
		d.item("palette", set.Name, fmt.Sprintf("%s · %d rules", set.Category, len(set.Rules)), func() { u.finish(d); u.ruleSet(set) })
	}
}

func (u *UI) ruleSet(set keywords.Set) {
	d := u.menu(set.Name)
	edit := func(r keywords.Rule) {
		p := u.show("Highlighting rule")
		apply := u.fields(p, &r, "Own", "Set", "Overridden", "Layer", "Silent")
		p.ok("Save", func() error {
			if err := apply(); err != nil {
				return err
			}
			_, err := u.a.SaveRule(set.ID, r)
			if err == nil {
				u.finish(d)
			}
			return err
		})
		if r.ID != "" {
			p.alt("Remove", func() {
				u.confirm("Remove rule?", r.Name, "Remove", func() { u.finish(p); u.finish(d); u.problem(u.a.DeleteRule(set.ID, r.ID)) })
			})
		}
	}
	d.item("add", "New rule", "", func() { edit(keywords.Rule{}) })
	d.item("copy", "Duplicate set", "", func() {
		p := u.show("Duplicate set")
		name := p.edit("Name", set.Name+" copy", "")
		p.ok("Duplicate", func() error { _, err := u.a.DuplicateRuleSet(set.ID, name.value()); return err })
	})
	if !set.Builtin {
		d.item("trash", "Delete set", "", func() {
			u.confirm("Delete set?", set.Name, "Delete", func() { u.finish(d); u.problem(u.a.DeleteRuleSet(set.ID)) })
		})
	}
	for _, r := range set.Rules {
		d.item("edit", first(r.Name, r.Pattern), strings.TrimSpace(r.Color+"  "+r.Pattern), func() { edit(r) })
	}
}
