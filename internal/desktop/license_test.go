package desktop

import (
	"image"
	"testing"
)

func TestOfflineLicense(t *testing.T) {
	p := sit(t)
	p.setting("License")
	p.expect("LICENSES.txt")
	p.expect("Version 2.0, January 2004")
	p.expect("Grant of Patent License")
	p.expect("END OF TERMS AND CONDITIONS")
	for _, size := range []image.Point{p.size, image.Pt(720, 460)} {
		p.size = size
		p.look()
		label, done := p.find("License"), p.find("Done")
		if label == nil || done == nil || label.at.Max.Y > done.at.Min.Y {
			t.Fatalf("license page label hidden at %v", size)
		}
	}
	p.setting("Terminal")
	if label, title := p.find("Terminal"), p.find("Settings"); label == nil || title == nil || label.at.Min.Y < title.at.Max.Y {
		t.Fatal("first page hidden after leaving the license")
	}
}
