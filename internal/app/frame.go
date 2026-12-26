package app

import "encoding/json"

// Frame is the size of the window.
type Frame struct {
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized,omitempty"`
}

// WindowFrame returns the size the window had last.
func WindowFrame(a *App) Frame {
	f := Frame{Width: 1360, Height: 860}
	if raw, err := a.UIState("frame"); err == nil {
		json.Unmarshal(raw, &f)
	}
	if f.Width < 720 || f.Height < 460 {
		f.Width, f.Height = 1360, 860
	}
	return f
}

// SaveWindowFrame remembers the size. A maximized window keeps the size it
// has when it is restored.
func SaveWindowFrame(a *App, f Frame) {
	if f.Maximized {
		old := WindowFrame(a)
		f.Width, f.Height = old.Width, old.Height
	}
	raw, _ := json.Marshal(f)
	a.SetUIState("frame", raw)
}

// ServerCount returns how many servers run on this computer.
func ServerCount(a *App) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := 0
	for _, s := range a.servers {
		if s != nil {
			n++
		}
	}
	return n
}

// OpenCount returns how many tabs are connected.
func OpenCount(a *App) int {
	a.mu.Lock()
	tabs := make([]*Tab, 0, len(a.tabs))
	for _, t := range a.tabs {
		tabs = append(tabs, t)
	}
	a.mu.Unlock()
	n := 0
	for _, t := range tabs {
		if t.info().State == "open" {
			n++
		}
	}
	return n
}
