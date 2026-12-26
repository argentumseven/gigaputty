package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const noView = "The Microsoft Edge WebView2 runtime is missing or unusable. Unpack the entire GigaPuTTY folder, including webview2, on a local drive. Nothing is downloaded."

func ownView() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	root := filepath.Join(filepath.Dir(exe), "webview2")
	found := func(dir string) bool {
		st, err := os.Stat(filepath.Join(dir, "msedgewebview2.exe"))
		return err == nil && st.Mode().IsRegular()
	}
	if found(root) {
		return root
	}
	// Retain support for fixed versions unpacked into a nested folder in
	// development builds. Brackets in the installation path are literal.
	if bundled != "1" {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if dir := filepath.Join(root, entry.Name()); entry.IsDir() && found(dir) {
				return dir
			}
		}
	}
	return ""
}

func prepareRuntime(view string) error {
	if bundled != "1" {
		return nil
	}
	dir := ownView()
	if dir == "" {
		return errors.New("The webview2 folder is missing. Unpack the complete GigaPuTTY archive on a local drive.")
	}
	// Resolve junctions and links in both paths before comparing. The
	// profile must stay separate even when it is explicitly configured.
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	profile, err := filepath.EvalSymlinks(filepath.Dir(view))
	if err != nil {
		return err
	}
	if rel, err := filepath.Rel(root, profile); err == nil && filepath.IsLocal(rel) {
		return errors.New("choose a profile outside the webview2 runtime")
	}
	if windows.RtlGetVersion().BuildNumber >= 22000 {
		return nil
	}

	// Fixed Version 120+ requires these two read/execute grants on Windows
	// 10. Keep them confined to the runtime, away from the user's profile.
	if err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if (!d.IsDir() && !d.Type().IsRegular()) || strings.EqualFold(d.Name(), "gigaputty-data") {
			return errors.New("unexpected link or profile in webview2. Unpack a clean copy")
		}
		return nil
	}); err != nil {
		return err
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	for _, sid := range []string{"*S-1-15-2-2", "*S-1-15-2-1"} {
		cmd := exec.Command(filepath.Join(sys, "icacls.exe"), dir, "/grant", sid+":(OI)(CI)(RX)")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("Windows could not grant the WebView2 renderer access to its runtime. Unpack the full folder on a writable local NTFS drive. %w", err)
		}
	}
	return nil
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
