package desktop

import "gioui.org/layout"

// Screens that still have to be written.

func (u *UI) missing(what string) { u.toast(what + " is not there yet") }

func (u *UI) importDialog()                  { u.missing("Import") }
func (u *UI) tunnels(t *tab)                 { u.missing("Tunnels") }
func (u *UI) scripts(path string)            { u.missing("Scripts") }
func (u *UI) automation(id string)           { u.missing("Automation") }
func (u *UI) play(path string)               { u.missing("Recordings") }
func (u *UI) colors()                        { u.missing("Colors") }
func (u *UI) themes()                        { u.missing("Themes") }
func (u *UI) keepOutput(t *tab)              { u.missing("Compare") }
func (u *UI) compare(a, b *sample, x string) { u.missing("Compare") }
func (u *UI) capture(t *tab)                 { u.missing("Save the configuration") }
func (u *UI) transfer(t *tab)                { u.missing("Transfer") }
func (u *UI) logTo(t *tab)                   { u.missing("Log") }
func (u *UI) details(t *tab)                 { u.missing("Details") }
func (u *UI) purge(t *tab)                   { u.missing("Purge") }

type sample struct{ name, text string }

type paneState struct{ k *keep }

func (u *UI) filesPane(t *tab) *filesState { return &filesState{} }

type filesState struct{}

func (f *filesState) visit(string) {}

func (c canvas) filesOf(t *tab) {}

func (c canvas) paneFor(id string) func(canvas) {
	p := c.panes[id]
	if p == nil {
		p = &paneState{k: newKeep()}
		c.panes[id] = p
	}
	switch id {
	case "eye":
		return func(c canvas) { c.highlightPane(p.k) }
	}
	return nil
}

var _ layout.Context
