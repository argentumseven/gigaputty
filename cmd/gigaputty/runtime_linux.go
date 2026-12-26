//go:build linux && cgo

package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

// GTK and WebKit read their own process environment. Keep the Go environment
// used by local shells, scripts and automation unchanged.
func desktopVariable(key, value string) error {
	k, v := C.CString(key), C.CString(value)
	defer C.free(unsafe.Pointer(k))
	defer C.free(unsafe.Pointer(v))
	if rc, err := C.setenv(k, v, 1); rc != 0 {
		return fmt.Errorf("setting %s for the desktop: %w", key, err)
	}
	return nil
}

func prepareRuntime(view string) error {
	// Resolve the per-process WebKit helper paths before GTK starts. Never
	// look for executables in the directory the user launched us from.
	if bundled == "1" {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		dir := filepath.Dir(exe)
		if err := os.Chdir(dir); err != nil {
			return err
		}
		for _, name := range []string{
			"libgtk-3.so.0", "libwebkit2gtk-4.1.so.0", "libjavascriptcoregtk-4.1.so.0",
			"wk/WebKitWebProcess", "wk/WebKitNetworkProcess", "wk/injected-bundle/libwebkit2gtkinjectedbundle.so",
			"xdg", "schemas/gschemas.compiled",
		} {
			path := filepath.Join(dir, "lib", name)
			if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
				return fmt.Errorf("missing %s. Unpack the entire portable folder", path)
			}
		}
		if err := desktopVariable("GSETTINGS_SCHEMA_DIR", filepath.Join(dir, "lib", "schemas")); err != nil {
			return err
		}
	}
	for _, key := range []string{"CACHE", "DATA", "CONFIG"} {
		if err := desktopVariable("XDG_"+key+"_HOME", filepath.Join(view, key)); err != nil {
			return err
		}
	}
	return desktopVariable("GSETTINGS_BACKEND", "memory")
}
