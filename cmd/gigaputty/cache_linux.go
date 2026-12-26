//go:build linux && cgo

package main

// #include <stdlib.h>
import "C"

import (
	"os"
	"unsafe"
)

// driverCache lets the graphics driver keep what it prepares for the window in
// dir, and not in the home folder. Only the driver sees these variables: a
// shell or a script that is started here does not get them. What the user has
// set stays.
func driverCache(dir string) {
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	value := C.CString(dir)
	defer C.free(unsafe.Pointer(value))
	for _, name := range []string{"MESA_SHADER_CACHE_DIR", "MESA_GLSL_CACHE_DIR", "__GL_SHADER_DISK_CACHE_PATH"} {
		key := C.CString(name)
		C.setenv(key, value, 0)
		C.free(unsafe.Pointer(key))
	}
}
