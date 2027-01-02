//go:build darwin && !ios && cgo

package main

/*
void askForAttention(void);
*/
import "C"

import "gioui.org/app"

// attention lets the icon in the Dock jump until someone comes back.
func attention(app.ViewEvent) { C.askForAttention() }
