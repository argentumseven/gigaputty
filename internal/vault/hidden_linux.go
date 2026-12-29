package vault

import "golang.org/x/sys/unix"

func keepOutOfDumps(b []byte) {
	if err := unix.Madvise(b, unix.MADV_DONTDUMP); err != nil {
		degradedMemory.Store(true)
	}
}

// Harden keeps other programs of the same user from reading the memory of
// this one, and switches off crash dumps.
func Harden() {
	unix.Prctl(unix.PR_SET_DUMPABLE, 0, 0, 0, 0)
	unix.Setrlimit(unix.RLIMIT_CORE, &unix.Rlimit{})
}
