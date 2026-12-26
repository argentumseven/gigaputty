//go:build linux && !android && cgo && !nox11

package main

import (
	"path/filepath"
	"testing"
)

func TestX11WindowIcon(t *testing.T) {
	if p := loadWindowIcon(filepath.Join(t.TempDir(), "missing.png")); p != nil {
		t.Fatal("expected no icon for a missing file")
	}
	icon := loadWindowIcon("../../build/icon.png")
	for _, size := range []int{16, 32, 64, 128} {
		n := size * size
		if len(icon) < 2+n || int(icon[0]) != size || int(icon[1]) != size {
			t.Fatalf("missing %dpx EWMH icon", size)
		}
		pixels := icon[2 : 2+n]
		if pixels[0]>>24 != 0 || pixels[n/2+size/2]>>24 != 255 {
			t.Errorf("missing transparency or opaque center at %dpx", size)
		}
		icon = icon[2+n:]
	}
	if len(icon) != 0 {
		t.Fatal("unexpected trailing data")
	}
}
