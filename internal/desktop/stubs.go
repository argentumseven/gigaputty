package desktop

import "gioui.org/layout"

// Screens that still have to be written.

func (u *UI) missing(what string) { u.toast(what + " is not there yet") }

func (u *UI) importDialog()        { u.missing("Import") }
func (u *UI) automation(id string) { u.missing("Automation") }
func (u *UI) colors()              { u.missing("Colors") }
func (u *UI) themes()              { u.missing("Themes") }

type paneState struct{ k *keep }

func (c canvas) paneFor(id string) func(canvas) {
	p := c.panes[id]
	if p == nil {
		p = &paneState{k: newKeep()}
		c.panes[id] = p
	}
	switch id {
	case "eye":
		return func(c canvas) { c.highlightPane(p.k) }
	case "history":
		return canvas.historyPane
	case "servers":
		return canvas.serversPane
	case "files":
		return canvas.filesPane
	}
	return nil
}

var _ layout.Context
