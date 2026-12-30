package desktop

import (
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/transport"
)

type hostsPage struct {
	list   loaded[[]transport.KnownHost]
	rev    int
	focus  hostRef
	view   string
	filter hostFilter
}

func hostKind(h transport.KnownHost) string {
	if h.Revoked {
		return "Revoked"
	}
	if h.Authority {
		return "Authority"
	}
	return "Trusted"
}

// A key can belong to multiple hosts. Focus the inspected device, not
// another grant for that key. A revocation applies to all of them.
type hostRef struct{ address, fingerprint string }

func (r hostRef) matches(h transport.KnownHost) bool {
	if r.fingerprint == "" || r.fingerprint != h.SHA256 {
		return false
	}
	return h.Revoked || !h.Authority && (r.address == "" || slices.Contains(strings.Split(h.Hosts, ","), r.address))
}

// A connected device may have no saved entry. Such rows are for inspection
// and explicit revocation only. Never grant trust just to populate the list.
type hostView struct {
	transport.KnownHost
	source    transport.HostSource
	publicKey string
	valid     func() bool
}

func (h hostView) status() string {
	if h.source != "" {
		return string(h.source)
	}
	return hostKind(h.KnownHost)
}

func (u *UI) hostViews(saved []transport.KnownHost) []hostView {
	seen := make(map[hostRef]bool)
	blocked := make(map[string]bool)
	rows := make([]hostView, 0, len(saved))
	for _, h := range saved {
		rows = append(rows, hostView{KnownHost: h})
		if h.Revoked {
			blocked[h.SHA256] = true
		} else if !h.Authority {
			for name := range strings.SplitSeq(h.Hosts, ",") {
				seen[hostRef{name, h.SHA256}] = true
			}
		}
	}
	for _, t := range u.tabsInOrder() {
		h := t.info.Info.SSHHost
		// A forgotten profile entry stays gone even if its session is still open.
		if t.info.State != "open" || h.Source == "" || h.Source == transport.HostProfile || blocked[h.SHA256] {
			continue
		}
		id := hostRef{h.Address, h.SHA256}
		if seen[id] {
			continue
		}
		seen[id] = true
		rows = append(rows, hostView{
			KnownHost: transport.KnownHost{Hosts: h.Address, KeyType: h.KeyType, SHA256: h.SHA256},
			source:    h.Source, publicKey: h.PublicKey, valid: u.guard(t),
		})
	}
	return rows
}

func (f *form) fingerprint(label, value string) {
	if value == "" {
		return
	}
	f.box(func(f *form) {
		f.caption(label)
		f.code(value)
		f.buttons(btn{name: "Copy fingerprint", icon: "copy", fn: func() { f.UI.copy(value) }})
	})
}

func (u *UI) copyFingerprint(value string) btn {
	return btn{icon: "copy", tip: "Copy full SHA-256 fingerprint", fn: func() { u.copy(value) }}
}

// The server cannot request this prompt. Only a typed decision from the
// local host-key checker carries a fingerprint and the source of the block.
func (u *UI) blockedConnection(b *transport.RevokedHostKey) {
	d := u.show("SSH connection blocked")
	d.width, d.no, d.safe = 570, "Close", true
	d.body = func(f *form) {
		f.code(b.Address)
		f.warns(firstIf(b.Authority, "The SSH authority that signed this server's certificate is revoked.", "This server's SSH host key is revoked."))
		f.fingerprint(firstIf(b.Authority, "Signing authority · SHA-256", "Host key · SHA-256"), b.Fingerprint)
		if b.InProfile {
			f.plain("This profile blocks the key at every address. If you blocked it by accident, review the entry and verify the fingerprint independently before removing the block.")
		}
		if b.External {
			f.warns("Your external ~/.ssh/known_hosts file blocks this key. Only the owner of that file can lift this block. A profile change cannot override it.")
		}
	}
	if b.InProfile {
		d.ok("Review block", func() error {
			u.later(func() {
				// Look the row up again. Never unblock by address, position
				// or a fingerprint parsed from an error message.
				fetch(u, u.a.KnownHosts, func(rows []transport.KnownHost) {
					for _, row := range rows {
						if row.Revoked && row.SHA256 == b.Fingerprint {
							p := &hostsPage{}
							p.list.v = rows
							p.review(u, hostView{KnownHost: row})
							return
						}
					}
					u.toast("This key is no longer blocked in this profile")
				})
			})
			return nil
		})
	}
}

func (p *hostsPage) review(u *UI, h hostView) {
	d := u.show("Review SSH key")
	d.width, d.no = 575, "Close"
	d.body = func(f *form) {
		f.caption(h.status() + "  ·  " + h.KeyType)
		f.code(h.Hosts)
		f.fingerprint("SSH public key · SHA-256", h.SHA256)
		if h.Revoked {
			f.warns("Blocked for new SSH connections to every host in this profile.")
			if h.Note != "" {
				f.plain(h.Note)
			}
		} else if h.source != "" {
			switch h.source {
			case transport.HostOnce:
				f.plain("You chose Just this once. No trust entry was saved. This row disappears when the connection ends.")
			case transport.HostOpenSSH:
				f.plain("This key was trusted through ~/.ssh/known_hosts. GigaPuTTY leaves that file unchanged. To forget this host, remove its entry there.")
			case transport.HostAuthority, transport.HostX509:
				f.plain("A trusted certificate identified this device. Revoking this host key leaves the signing authority and its other devices alone.")
			}
			if !h.valid() {
				f.warns("This connection has ended.")
			}
		} else if h.Authority {
			f.plain("This authority can sign host certificates for the listed patterns. Delete the entry to remove that grant. Revoke it if the signing key has been compromised.")
		} else {
			f.plain("Delete removes just this entry. Revoke blocks the key everywhere in the profile, including other names for the same device.")
		}
	}

	d.foot = p.rowActions(u, h, d)
}

func withFingerprint(body func(*form), sha string) func(*form) {
	return func(f *form) { f.code(sha); body(f) }
}

const blockScope = "This removes all trust entries for this key in the profile and blocks it at every address. Certificates signed by this key will also be refused. Close any existing connections separately."

const (
	savedKeys   = "Saved keys"
	liveKeys    = "Connected only"
	blockedKeys = "Revocation list"
)

func (h hostView) section() string {
	if h.Revoked {
		return blockedKeys
	}
	if h.source != "" {
		return liveKeys
	}
	return savedKeys
}

func (p *hostsPage) show(view string) {
	p.view = view
	p.focus = hostRef{}
	p.filter = hostFilter{}
}

// Selections follow the exact entries across sorting, never row indices.
// Narrowing a search drops hidden selections so bulk changes cannot reach them.
type hostFilter struct {
	find, kind, role string
	checked          map[transport.KnownHost]bool
}

func (v *hostFilter) toggle(h hostView) {
	if v.checked == nil {
		v.checked = make(map[transport.KnownHost]bool)
	}
	if v.checked[h.KnownHost] {
		delete(v.checked, h.KnownHost)
	} else {
		v.checked[h.KnownHost] = true
	}
}

func (v *hostFilter) draw(f *form, list []hostView, roles []option) (hits, selected []hostView) {
	var types []string
	for _, h := range list {
		if !slices.Contains(types, h.KeyType) {
			types = append(types, h.KeyType)
		}
	}
	slices.Sort(types)
	if !slices.Contains(types, v.kind) {
		v.kind = ""
	}
	fields := []cell{flex(1, 125, func(f *form) {
		f.text("Search", &v.find, opt{icon: "search", hint: "Host, fingerprint or reason"})
	}), fix(144, func(f *form) {
		f.pick("Key type", &v.kind, append(options("", "All types"), plain(types...)...))
	})}
	if len(roles) > 0 {
		fields = append(fields, fix(120, func(f *form) { f.pick("Show", &v.role, roles) }))
	}
	f.row(fields...)
	keep := make(map[transport.KnownHost]bool)
	for _, h := range list {
		if v.kind != "" && v.kind != h.KeyType || v.role != "" && v.role != h.status() {
			continue
		}
		if v.find != "" && !matches(h.Hosts+" "+h.KeyType+" "+h.SHA256+" "+h.Note+" "+h.status(), v.find) {
			continue
		}
		hits = append(hits, h)
		if v.checked[h.KnownHost] {
			keep[h.KnownHost] = true
			selected = append(selected, h)
		}
	}
	v.checked = keep
	return
}

func (v *hostFilter) selection(hits []hostView) []btn {
	if len(hits) == 0 {
		return nil
	}
	controls := []btn{}
	if len(v.checked) < len(hits) {
		controls = append(controls, btn{name: "Select shown", fn: func() {
			for _, h := range hits {
				v.checked[h.KnownHost] = true
			}
		}})
	}
	if len(v.checked) > 0 {
		controls = append(controls, btn{name: "Clear selection", fn: func() { clear(v.checked) }})
	}
	return controls
}

func (v *hostFilter) checks(label string, hits []hostView) col {
	return col{w: 23, draw: func(c canvas, i, w int) {
		h := hits[i]
		c.check("check"+label+h.id(), 4, 8, v.checked[h.KnownHost], func() { v.toggle(h) })
	}}
}

func (h hostView) id() string {
	return digits(h.Line) + ":" + h.Hosts + ":" + h.SHA256 + ":" + h.status()
}

func (p *hostsPage) draw(f *form) {
	f.gap = 9
	u := f.UI
	if p.rev != u.rev {
		p.rev = u.rev
		p.list.again()
	}
	saved, ok := p.list.get(u, u.a.KnownHosts)
	if !ok {
		if p.list.err != nil {
			f.warns("The profile's SSH keys could not be read.")
			f.button(btn{name: "Refresh", fn: p.list.again})
		} else {
			f.note("Reading SSH keys…")
		}
		return
	}
	all := u.hostViews(saved)
	groups := make(map[string][]hostView)
	for _, h := range all {
		k := h.section()
		groups[k] = append(groups[k], h)
		if p.view == "" && p.focus.matches(h.KnownHost) {
			p.view = k
		}
	}
	if p.view == "" {
		p.view = savedKeys
		if len(groups[savedKeys]) == 0 {
			if len(groups[liveKeys]) > 0 {
				p.view = liveKeys
			} else if len(groups[blockedKeys]) > 0 {
				p.view = blockedKeys
			}
		}
	}
	tabs := plain(savedKeys, liveKeys, blockedKeys)
	if f.segWidth(tabs) <= f.w {
		f.switchAt("Host keys", f.x, f.next(31), f.w, p.view, tabs, p.show)
	} else {
		f.choose("Host keys", p.view, tabs, p.show)
	}
	rows := groups[p.view]
	var roles []option
	actions := []btn{{name: "Refresh", fn: p.list.again}}
	switch p.view {
	case savedKeys:
		f.note("Delete removes a saved entry. Revoke blocks that key at every address in this profile.")
		roles = options("", "All entries", "Trusted", "Servers", "Authority", "Authorities")
		actions = append(actions, btn{name: "Add authority…", icon: "plus", fn: func() { p.addAuthority(u) }})
	case liveKeys:
		f.note("No saved entry for these connections. Review shows how each key was verified. Closing a session removes it from this view.")
		roles = options("", "All sources")
		for _, source := range []transport.HostSource{transport.HostOnce, transport.HostOpenSSH, transport.HostAuthority, transport.HostX509} {
			roles = append(roles, option{value: string(source), name: string(source)})
		}
	case blockedKeys:
		f.note("These keys are blocked everywhere in this profile. Removing a block does not restore deleted trust.")
		actions = append(actions, btn{name: "Import file…", fn: func() { p.importFile(u) }}, btn{name: "Paste keys…", fn: func() { p.pasteKeys(u) }})
	}
	actions = append(actions, btn{name: "Forget all…", right: true, tip: "Forget saved SSH keys in this profile. Revocations are kept.", fn: func() { p.forgetAll(u, saved) }})
	f.buttons(actions...)
	hits, selected := p.filter.draw(f, rows, roles)
	toolbar := p.filter.selection(hits)
	if len(selected) > 0 {
		if p.view == savedKeys {
			toolbar = append(toolbar, btn{name: "Delete selected…", right: true, fn: func() { p.remove(u, selected, nil) }})
		}
		if p.view == blockedKeys {
			toolbar = append(toolbar, btn{name: "Copy fingerprints", icon: "copy", fn: func() { u.copy(fingerprints(selected)) }},
				btn{name: "Export…", why: firstIf(u.security.Strict(), "STIG hardening blocks plain-text exports.", ""), fn: func() { p.export(u, selected) }},
				btn{name: "Remove selected…", right: true, danger: true, fn: func() { p.remove(u, selected, nil) }})
		} else {
			toolbar = append(toolbar, btn{name: "Revoke selected…", right: p.view == liveKeys, danger: true, fn: func() { p.revoke(u, selected, nil) }})
		}
	}
	count := digits(len(hits)) + " of " + digits(len(rows)) + " shown   ·   " + digits(len(selected)) + " selected"
	need := f.textW(count) + 16
	for _, b := range toolbar {
		need += f.widthOf(b) + 8
	}
	if len(toolbar) > 0 && need <= f.w {
		w := f.textW(count) + 4
		f.row(fix(w, func(f *form) { f.small(f.x, f.next(29), f.w, 29, f.sub, count) }), flex(1, 1, func(f *form) {
			toolbar[0].right = true
			f.buttons(toolbar...)
		}))
	} else {
		if len(toolbar) > 0 {
			f.buttons(toolbar...)
		}
		if len(rows) > 0 {
			f.caption(count)
		}
	}
	focused := func(i int) bool { return p.focus.matches(hits[i].KnownHost) }
	if p.focus.fingerprint != "" && len(hits) == len(rows) && !slices.ContainsFunc(hits, func(h hostView) bool { return p.focus.matches(h.KnownHost) }) {
		f.note("No entry matches this connection. Check the fingerprint before changing any other key.")
	}
	review := func(i int) { p.review(u, hits[i]) }
	cols := []col{p.filter.checks(p.view, hits)}
	host := func(i int) string { return firstIf(hits[i].Hosts == "*", "All hosts", hits[i].Hosts) }
	digest := func(i int) string { return strings.TrimPrefix(hits[i].SHA256, "SHA256:") }
	hostHeader := firstIf(p.view == blockedKeys, "Source", "Host")
	// Reserve the measured action widths. Small windows keep row-click
	// review and the two distinct destructive actions.
	copyInline := f.w >= 610
	inline := f.w >= 440
	buttons := func(i int) []btn {
		h := hits[i]
		var buttons []btn
		if copyInline {
			buttons = append(buttons, u.copyFingerprint(h.SHA256))
		}
		if inline {
			buttons = append(buttons, btn{name: "Review", fn: func() { review(i) }})
		}
		return append(buttons, p.rowActions(u, h, nil)...)
	}
	width := 0
	if len(hits) > 0 {
		for _, b := range buttons(0) {
			width += f.widthOf(b) + 2
		}
	}
	drawButtons := func(c canvas, i, w int) { c.acts("kh"+hits[i].id(), w, buttons(i)...) }
	rowHeight := 32
	if f.w < 630 {
		// Stack the status and action buttons so an address and its port
		// remain distinguishable even at the minimum window size.
		rowHeight = 54
		cols = append(cols, col{name: hostHeader, w: 1, fr: 1, by: byText(host), draw: func(c canvas, i, w int) {
			c.textFont(0, 2, w, 21, 12, c.fg, host(i), monospace)
			c.small(0, 24, w, 24, c.sub, hits[i].status()+"  ·  "+hits[i].KeyType)
		}}, col{name: "SHA-256", w: width, by: byText(digest), draw: func(c canvas, i, w int) {
			c.textFont(0, 2, w, 21, 12, c.sub, digest(i), monospace)
			c.area(0, 20, w, 32, func(c canvas) { drawButtons(c, i, w) })
		}})
	} else {
		cols = append(cols, col{name: hostHeader, w: 165, fr: 1.4, mono: true, text: host, by: byText(host)},
			col{name: "Status", w: 74, text: func(i int) string { return hits[i].status() }, ink: func(i int) ink {
				if hits[i].Revoked {
					return f.canvas.bad
				}
				return ink{}
			}, by: byText(func(i int) string { return hits[i].status() })})
		if f.w >= 800 {
			cols = append(cols, col{name: "Key", w: 95, dim: true, text: func(i int) string { return hits[i].KeyType }, by: byText(func(i int) string { return hits[i].KeyType })})
		}
		if p.view == blockedKeys && f.w >= 710 {
			reason := func(i int) string { _, note, _ := strings.Cut(hits[i].Note, " "); return note }
			cols = append(cols, col{name: "Reason", w: 88, fr: 1, text: reason, by: byText(reason)})
		}
		cols = append(cols, col{name: "SHA-256", w: 98, fr: 1, mono: true, text: digest, by: byText(digest)}, col{w: width, draw: drawButtons})
	}
	none := "No matching keys."
	if len(rows) == 0 {
		switch p.view {
		case savedKeys:
			none = "No keys in this profile’s saved list."
		case liveKeys:
			none = "No connected-only keys."
		case blockedKeys:
			none = "No revoked keys in this profile."
		}
	}
	f.table("hosts-"+p.view, len(hits), table{rowH: rowHeight, first: focused, selected: func(i int) bool { return focused(i) || p.filter.checked[hits[i].KnownHost] }, height: max(120, f.room-f.y-30), none: none, click: review, tip: func(i int) string {
		h := hits[i]
		return strings.TrimSpace(h.Hosts + "\n" + h.KeyType + "  " + h.SHA256 + "\n" + h.Note)
	}}, cols...)
}

func (p *hostsPage) rowActions(u *UI, h hostView, d *dialog) []btn {
	var buttons []btn
	if h.source == "" {
		buttons = append(buttons, btn{name: firstIf(h.Revoked, "Remove block…", "Delete…"), danger: h.Revoked, fn: func() { p.remove(u, []hostView{h}, d) }})
	}
	if !h.Revoked {
		buttons = append(buttons, btn{name: "Revoke…", danger: true, fn: func() { p.revoke(u, []hostView{h}, d) }})
	}
	return buttons
}

func (p *hostsPage) addAuthority(u *UI) {
	d := u.show("Trust an SSH authority")
	d.width, d.safe = 560, true
	var pattern, key string
	d.body = func(f *form) {
		f.plain("This authority can sign host keys for every matching server. Verify the public key independently.")
		f.text("Servers it may vouch for", &pattern, opt{mono: true, hint: "*.example.com,10.20.*", focus: true})
		f.text("Its public key", &key, opt{mono: true, hint: "ssh-ed25519 AAAA…"})
	}
	d.ready = func() string {
		return firstIf(strings.TrimSpace(pattern) == "" || strings.TrimSpace(key) == "", "Enter the servers and the authority's public key.", "")
	}
	d.ok("Trust authority", func() error {
		h, k := strings.TrimSpace(pattern), strings.TrimSpace(key)
		u.work(d, func() error { return u.a.AddAuthority(h, k) }, func() { u.finish(d); p.show(savedKeys); p.list.again() })
		return nil
	})
}

// Hold the confirmation open on errors. Only dismiss the review and clear
// its selection once the encrypted profile update has succeeded.
func (p *hostsPage) commit(u *UI, d, parent *dialog, snapshot []transport.KnownHost, edit transport.HostEdit, view, message string) error {
	u.work(d, func() error { return app.EditHostKeys(u.a, snapshot, edit) }, func() {
		u.finish(d)
		if parent != nil {
			u.finish(parent)
		}
		p.show(view)
		p.list.again()
		u.toast(message)
	})
	return nil
}

func (p *hostsPage) forgetAll(u *UI, snapshot []transport.KnownHost) {
	var servers, authorities []transport.KnownHost
	for _, h := range snapshot {
		if h.Revoked {
			continue
		}
		if h.Authority {
			authorities = append(authorities, h)
		} else {
			servers = append(servers, h)
		}
	}
	if len(servers)+len(authorities) == 0 {
		u.info("No saved SSH keys to forget", "This profile has no saved server keys or SSH authorities. One-time connections expire when closed. OpenSSH and certificate trust are managed separately. To lift a block, use Revocation list → Remove block.")
		return
	}
	d := u.show("Forget all saved SSH keys?")
	d.width, d.safe, d.danger = 560, true, true
	include := false
	d.body = func(f *form) {
		f.plain("This applies to the entire profile, including entries hidden by search or filters.")
		f.caption(plural(len(servers), "1 saved server entry", "saved server entries"))
		if len(authorities) > 0 {
			f.toggle("Include SSH authorities ("+digits(len(authorities))+")", &include)
			if len(servers) == 0 && !include {
				f.note("Only SSH authorities are saved. Turn on the switch above to include them.")
			}
		}
		f.note("Revoked keys, X.509 certificates and your external known_hosts file are kept. Active connections stay open. Verify fingerprints again on reconnect unless another trust source accepts them.")
	}
	d.ready = func() string {
		return firstIf(len(servers) == 0 && !include, "Only authorities are saved. Select Include SSH authorities to delete them.", "")
	}
	d.ok("Forget all", func() error {
		rows := servers
		if include {
			rows = append(rows, authorities...)
		}
		return p.commit(u, d, nil, snapshot, transport.HostEdit{Delete: rows}, savedKeys, plural(len(rows), "1 saved entry deleted", "saved entries deleted"))
	})
}

func describeKeys(f *form, rows []hostView) {
	if len(rows) == 1 {
		f.code(rows[0].Hosts)
		f.fingerprint("SHA-256", rows[0].SHA256)
		return
	}
	var details strings.Builder
	for _, h := range rows {
		details.WriteString(h.Hosts + "\n" + h.SHA256 + "\n")
	}
	f.view("Selected entries", strings.TrimSpace(details.String()), min(170, len(rows)*42))
}

func (p *hostsPage) remove(u *UI, rows []hostView, parent *dialog) {
	snapshot := p.list.v
	var entries []transport.KnownHost
	for _, h := range rows {
		entries = append(entries, h.KnownHost)
	}
	single := firstIf(rows[0].Authority, "Delete this SSH authority?", "Delete this host key?")
	title := firstIf(len(rows) == 1, single, "Delete "+digits(len(entries))+" saved entries?")
	action, view := "Delete", savedKeys
	message := plural(len(rows), "1 saved entry deleted", "saved entries deleted")
	text := "Only the listed entries and their host names will be forgotten. The keys will not be blocked. Verify the new fingerprint on reconnect. Other trust sources may still accept the device. Existing sessions stay open."
	edit := transport.HostEdit{Delete: entries}
	if rows[0].Revoked {
		title = firstIf(len(rows) == 1, "Remove this SSH revocation?", "Remove "+digits(len(rows))+" SSH revocations?")
		action, view = firstIf(len(rows) == 1, "Remove block", "Remove blocks"), blockedKeys
		text = "Verify each fingerprint independently. Removing these blocks does not restore deleted trust. An external known_hosts file or trusted authority may accept the keys immediately."
		message = plural(len(rows), "1 block removed", "blocks removed")
		edit = transport.HostEdit{Unblock: entries}
	}
	d := u.show(title)
	d.width, d.safe, d.danger = 610, true, true
	d.body = func(f *form) { describeKeys(f, rows); f.plain(text) }
	d.ok(action, func() error { return p.commit(u, d, parent, snapshot, edit, view, message) })
}

func (p *hostsPage) revoke(u *UI, rows []hostView, parent *dialog) {
	snapshot := p.list.v
	var targets []transport.BlockTarget
	seen := make(map[string]bool)
	for _, h := range rows {
		if !seen[h.SHA256] {
			targets = append(targets, transport.BlockTarget{SHA256: h.SHA256, PublicKey: h.publicKey})
			seen[h.SHA256] = true
		}
	}
	var grants []string
	for _, h := range snapshot {
		if !h.Revoked && seen[h.SHA256] {
			grants = append(grants, hostKind(h)+" · "+h.Hosts)
		}
	}
	d := u.show(firstIf(len(targets) == 1, "Revoke this SSH key?", "Revoke "+digits(len(targets))+" SSH keys?"))
	d.width, d.safe, d.danger = 610, true, true
	var reason string
	d.body = func(f *form) {
		describeKeys(f, rows)
		if len(grants) > 0 {
			label := plural(len(grants), "One matching trust entry", "matching trust entries")
			if len(grants) > 3 {
				f.view(label, strings.Join(grants, "\n"), 92)
			} else {
				f.caption(label)
				for _, name := range grants {
					f.code(name)
				}
			}
		}
		if len(targets) == 1 {
			f.plain(blockScope)
		} else {
			f.plain("This removes every matching trust entry and blocks these keys at all addresses in this profile, including certificates they sign. Existing sessions stay open.")
		}
		f.text("Reason (optional)", &reason, opt{hint: "For example, retired device"})
	}
	d.ready = func() string {
		for _, h := range rows {
			if h.valid != nil && !h.valid() {
				return errOtherConnection.Error()
			}
			if h.source == "" && !slices.Contains(snapshot, h.KnownHost) {
				return "The list changed. Refresh and review the key again."
			}
		}
		return firstIf(len(strings.TrimSpace(reason)) > 256, "Use at most 256 bytes for the reason.", "")
	}
	d.ok(firstIf(len(targets) == 1, "Revoke key", "Revoke keys"), func() error {
		return p.commit(u, d, parent, snapshot, transport.HostEdit{Revoke: targets, Reason: reason}, blockedKeys, plural(len(targets), "1 key revoked in this profile", "keys revoked in this profile"))
	})
}
