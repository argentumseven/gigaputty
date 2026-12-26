package desktop

import "gioui.org/layout"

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
		if c.showTool(id) { // A files-only tab already fills the tile.
			return canvas.filesPane
		}
	}
	return nil
}

var _ layout.Context
