package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestMacIcon(t *testing.T) {
	t.Chdir("../..")
	p := filepath.Join(t.TempDir(), "icon.icns")
	if err := macIcon(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b[:4]) != "icns" || int(binary.BigEndian.Uint32(b[4:])) != len(b) {
		t.Fatalf("header %q", b[:8])
	}
	size := 1024
	for b = b[8:]; len(b) > 0; size /= 2 {
		n := binary.BigEndian.Uint32(b[4:])
		img, err := png.Decode(bytes.NewReader(b[8:n]))
		if err != nil || img.Bounds().Dx() != size {
			t.Fatalf("%s: %v, size %v", b[:4], err, img.Bounds())
		}
		b = b[n:]
	}
	if size != 16 {
		t.Errorf("stopped at %d", size)
	}
}
