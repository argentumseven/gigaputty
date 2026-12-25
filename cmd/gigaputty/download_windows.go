//go:build production && !wv2runtime.error

package main

// Without the tag wv2runtime.error the window library downloads a missing web
// view by itself. This program makes no connection that nobody asked for.
var _ = buildWithTheTagWv2runtimeError
