package main

import "github.com/wailsapp/go-webview2/pkg/edge"

// The pages of the window are inside the program. The browser that draws them
// has nothing to look for on any network, neither for itself nor for them.
func init() {
	edge.ExtraBrowserArgs = []string{
		`--host-resolver-rules="MAP * ~NOTFOUND"`, // no name and no address leads anywhere
		"--no-proxy-server",                       // and nobody is asked for a proxy
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-domain-reliability",
		"--disable-sync",
		"--no-pings",
		"--disable-breakpad",        // reports of crashes stay here
		"--disk-cache-size=1048576", // nothing is fetched, so there is nothing to keep
	}
}
