package main

import (
	"image/color"
	"testing"
)

func TestCaptionColorRef(t *testing.T) {
	if got := colorRef(color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}); got != 0x00563412 {
		t.Errorf("COLORREF=%#08x", got)
	}
}
