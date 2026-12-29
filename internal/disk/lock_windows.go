package disk

import (
	"errors"

	"golang.org/x/sys/windows"
)

// tryLock opens a file that nobody else can open meanwhile. Windows removes it
// as soon as it is closed.
func tryLock(name string) (func(), error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	switch {
	case err == nil:
		return func() { windows.CloseHandle(h) }, nil
	case errors.Is(err, windows.ERROR_SHARING_VIOLATION), errors.Is(err, windows.ERROR_ACCESS_DENIED), errors.Is(err, windows.ERROR_DELETE_PENDING):
		// Access is denied while the file is being removed.
		return nil, errHeld
	}
	return nil, err
}

func syncDir(string) {} // renaming is part of the journal of NTFS
