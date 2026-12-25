package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

const noView = "GigaPuTTY draws its window with Microsoft Edge WebView2, which is missing on this computer or too old. Nothing is downloaded.\n\n" +
	"Without a connection there are two ways:\n" +
	"1. Install it with the Evergreen Standalone Installer from Microsoft.\n" +
	"2. Unpack the Fixed Version from Microsoft into a folder named webview2 next to GigaPuTTY.exe. That needs no administrator."

// ownView is a web view that lies next to the program.
func ownView() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	for _, p := range []string{"webview2", filepath.Join("webview2", "*")} {
		if l, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), p, "msedgewebview2.exe")); len(l) > 0 {
			return filepath.Dir(l[len(l)-1])
		}
	}
	return ""
}

// fail tells why the program cannot start. Nobody sees what a program with a
// window prints.
func fail(err error) {
	if err.Error() == noView {
		return // the window library has said it
	}
	text, _ := windows.UTF16PtrFromString(err.Error())
	title, _ := windows.UTF16PtrFromString("GigaPuTTY cannot start")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}
