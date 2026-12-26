//go:build !windows && (!linux || android || !cgo || nox11)

package main

import (
	"gioui.org/app"

	"github.com/argentumseven/gigaputty/internal/desktop"
)

func applyCaption(app.ViewEvent, desktop.Caption) {}
