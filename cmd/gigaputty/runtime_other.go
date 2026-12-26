//go:build !windows && (!linux || !cgo)

package main

func prepareRuntime(string) error { return nil }
