//go:build !windows

package disk

import "golang.org/x/sys/unix"

// Space tells how much of the disk with a folder is free for this user.
func Space(dir string) (free, total uint64, ok bool) {
	var s unix.Statfs_t
	if unix.Statfs(dir, &s) != nil {
		return 0, 0, false
	}
	return uint64(s.Bavail) * uint64(s.Bsize), uint64(s.Blocks) * uint64(s.Bsize), true
}
