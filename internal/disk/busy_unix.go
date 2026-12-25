//go:build !windows

package disk

func busy(error) bool { return false } // open files can be replaced
