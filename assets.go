// Package gigaputty embeds the built user interface.
package gigaputty

import "embed"

// Assets holds frontend/dist.
//
//go:embed all:frontend/dist
var Assets embed.FS
