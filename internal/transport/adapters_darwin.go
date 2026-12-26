//go:build !cgo

package transport

// IOKit adapter metadata needs cgo. Port names are still available.
func detailedPorts() []SerialPort { return nil }
