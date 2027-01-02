package main

import (
	"testing"

	"gioui.org/app"
)

func TestAttention(t *testing.T) {
	if err := flashWindow.Find(); err != nil {
		t.Fatal(err)
	}
	attention(app.Win32ViewEvent{})
	attention(app.Win32ViewEvent{HWND: 1}) // a window that is gone does no harm
}
