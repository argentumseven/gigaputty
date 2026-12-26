package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/tc-hib/winres"
)

func TestWindowsTitleIcon(t *testing.T) {
	t.Chdir("../..")
	var rs winres.ResourceSet
	if err := windowsIcon(&rs); err != nil {
		t.Fatal(err)
	}
	// Match the ID Gio actually passes to LoadImageW, independently of
	// which group Explorer would find first.
	icon, err := rs.GetIcon(winres.ID(32512))
	if err != nil {
		t.Fatal("missing IDI_APPLICATION", err)
	}
	var ico bytes.Buffer
	if err := icon.SaveICO(&ico); err != nil {
		t.Fatal(err)
	}
	b := ico.Bytes()
	found := map[int]bool{}
	for i := range int(binary.LittleEndian.Uint16(b[4:])) {
		entry := b[6+i*16:]
		offset := binary.LittleEndian.Uint32(entry[12:])
		img, err := png.Decode(bytes.NewReader(b[offset:]))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds().Dx() != img.Bounds().Dy() {
			t.Fatal("non-square icon")
		}
		found[img.Bounds().Dx()] = true
	}
	for _, size := range []int{16, 20, 24, 28, 32, 48, 256} {
		if !found[size] {
			t.Errorf("missing %dpx icon", size)
		}
	}
}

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
