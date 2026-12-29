package disk

import "golang.org/x/sys/windows"

// Space tells how much of the disk with a folder is free for this user.
func Space(dir string) (free, total uint64, ok bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, false
	}
	return free, total, windows.GetDiskFreeSpaceEx(p, &free, &total, nil) == nil
}
