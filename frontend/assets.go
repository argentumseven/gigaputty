// Package frontend provides the legacy web interface solely for cmd/devserver.
package frontend

import "embed"

// Assets contains the development build of the web interface.
//
//go:embed all:dist
var Assets embed.FS
