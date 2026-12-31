//go:build !windows && (!linux || android || !cgo) && (!darwin || ios || !cgo)

package main

import (
	"gioui.org/app"
	"github.com/argentumseven/gigaputty/internal/filedrop"
)

func attachDrops(app.ViewEvent, *filedrop.Target) func() { return nil }
