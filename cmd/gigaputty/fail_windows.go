package main

import "golang.org/x/sys/windows"

// fail tells why the program cannot start. Nobody sees what a program with a
// window prints.
func fail(err error) {
	text, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("GigaPuTTY cannot start")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
