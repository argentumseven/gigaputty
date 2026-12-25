//go:build !windows && !linux

package vault

import "golang.org/x/sys/unix"

func keepOutOfDumps([]byte) {}

// Harden switches off crash dumps.
func Harden() { unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{}) }
