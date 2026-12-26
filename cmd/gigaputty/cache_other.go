//go:build !linux || !cgo

package main

// Elsewhere the system decides where graphics drivers keep things.
func driverCache(string) {}
