package main

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

func lockProfile(dir string) (func(), error) {
	p, err := windows.UTF16PtrFromString(filepath.Join(dir, ".window.lock"))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return func() { _ = windows.CloseHandle(h) }, nil
}

// fail tells why the program cannot start. Nobody sees what a program with a
// window prints.
func fail(err error) {
	text, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("GigaPuTTY cannot start")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
