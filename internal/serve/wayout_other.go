//go:build !linux && !windows

package serve

// wayOut is not known here: the adapters come by name.
func wayOut() int { return 0 }
