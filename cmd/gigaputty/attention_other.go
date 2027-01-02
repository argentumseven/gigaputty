//go:build !windows && !linux && (!darwin || ios || !cgo)

package main

import "gioui.org/app"

func attention(app.ViewEvent) {}
