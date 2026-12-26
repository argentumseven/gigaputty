// Package gigaputty provides reference assets solely for cmd/devserver.
// The desktop executable does not import this package.
package gigaputty

import "embed"

// Assets holds frontend/dist.
//
//go:embed all:frontend/dist
var Assets embed.FS
