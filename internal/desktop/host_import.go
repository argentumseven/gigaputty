package desktop

import (
	"strings"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/transport"
)

func (p *hostsPage) importFile(u *UI) {
	fetch(u, func() (app.TextFile, error) { return u.a.OpenText("Import SSH revocations") }, func(file app.TextFile) {
		if file.Name == "" {
			return
		}
		rows, err := transport.ParseRevocations(file.Text)
		if err != nil {
			u.problem(err)
			return
		}
		p.preview(u, rows)
	})
}

func (p *hostsPage) pasteKeys(u *UI) {
	d := u.show("Paste SSH keys to revoke")
	d.width = 610
	var text string
	d.body = func(f *form) {
		f.plain("Use one full SHA256: fingerprint, OpenSSH public key or known_hosts entry per line. Never paste a private key.")
		f.area("Public keys or fingerprints", &text, 150, opt{focus: true, hint: "ssh-ed25519 AAAA…"})
		f.button(btn{name: "Paste from clipboard", fn: func() {
			u.read(func(s string) {
				if u.top() == d {
					text = strings.TrimSpace(text + "\n" + s)
				}
			})
		}})
	}
	d.ready = func() string { return firstIf(strings.TrimSpace(text) == "", "Paste keys or fingerprints first.", "") }
	d.ok("Preview", func() error {
		rows, err := transport.ParseRevocations(text)
		if err != nil {
			return err
		}
		u.later(func() { p.preview(u, rows) })
		return nil
	})
}

func (p *hostsPage) preview(u *UI, input []transport.RevocationCandidate) {
	blocked := make(map[string]bool)
	for _, h := range p.list.v {
		if h.Revoked {
			blocked[h.SHA256] = true
		}
	}
	index := make(map[string]int)
	var rows []hostView
	skipped, duplicates := 0, 0
	// Coalesce by fingerprint, preferring a real key over a digest. Do not
	// implicitly revoke ordinary trust rows when importing a known_hosts file.
	for _, v := range input {
		if blocked[v.SHA256] {
			skipped++
			continue
		}
		h := hostView{
			KnownHost: transport.KnownHost{Hosts: v.Origin, KeyType: v.KeyType, SHA256: v.SHA256},
			publicKey: v.PublicKey, source: "Listed",
		}
		if v.Unmarked {
			h.source = "Unmarked"
		}
		if i, ok := index[v.SHA256]; ok {
			duplicates++
			if rows[i].publicKey == "" && h.publicKey != "" {
				rows[i].publicKey = h.publicKey
				rows[i].KeyType = h.KeyType
			}
			if !v.Unmarked {
				rows[i].source = "Listed"
			}
			continue
		}
		index[v.SHA256] = len(rows)
		rows = append(rows, h)
	}
	if len(rows) == 0 {
		u.info("No new revocations", "All of these fingerprints are already blocked in this profile.")
		return
	}
	var filter hostFilter
	for _, h := range rows {
		if h.source == "Listed" {
			filter.toggle(h)
		}
	}
	d := u.show("Preview SSH revocations")
	d.width, d.safe = 780, true
	var selected []hostView
	d.body = func(f *form) {
		f.plain("Unmarked known_hosts entries and signing authorities start unchecked. Only checked keys will be reviewed for blocking. No trust will be added.")
		hits, chosen := filter.draw(f, rows, options("", "All entries", "Listed", "Listed", "Unmarked", "Unmarked"))
		selected = chosen
		if controls := filter.selection(hits); len(controls) > 0 {
			f.buttons(controls...)
		}
		f.caption(digits(len(chosen)) + " selected   ·   " + digits(len(hits)) + " shown   ·   " + digits(skipped) + " already blocked   ·   " + plural(duplicates, "1 duplicate", "duplicates"))
		f.table("previewKeys", len(hits), table{height: 210, none: "No matching keys.", selected: func(i int) bool { return filter.checked[hits[i].KnownHost] }, click: func(i int) { filter.toggle(hits[i]) }, tip: func(i int) string { return hits[i].Hosts + "\n" + hits[i].SHA256 }},
			filter.checks("preview", hits),
			col{name: "Entry", w: 80, text: func(i int) string { return hits[i].status() }},
			col{name: "Source", w: 128, fr: 1, text: func(i int) string { return hits[i].Hosts }, by: byText(func(i int) string { return hits[i].Hosts })},
			col{name: "Key", w: 95, text: func(i int) string { return hits[i].KeyType }},
			col{name: "SHA-256", w: 230, fr: 2, mono: true, text: func(i int) string { return strings.TrimPrefix(hits[i].SHA256, "SHA256:") }},
			col{w: 32, draw: func(c canvas, i, w int) { c.acts("preview"+hits[i].SHA256, w, u.copyFingerprint(hits[i].SHA256)) }})
	}
	d.ready = func() string { return firstIf(len(selected) == 0, "Select at least one key to review.", "") }
	d.stay = true
	d.ok("Review selected", func() error { p.revoke(u, selected, d); return nil })
}

func fingerprints(rows []hostView) string {
	var fp []string
	for _, h := range rows {
		fp = append(fp, h.SHA256)
	}
	return strings.Join(fp, "\n")
}

func (p *hostsPage) export(u *UI, selected []hostView) {
	text := fingerprints(selected) + "\n"
	fetch(u, func() (string, error) { return u.a.PickSave("Export public fingerprints only", "ssh-revocations.txt") }, func(path string) {
		if path != "" {
			u.task(func() error { return u.a.SaveText(path, text) })
		}
	})
}
