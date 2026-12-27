package desktop

import "testing"

func TestOfflineLicense(t *testing.T) {
	p := sit(t)
	p.setting("License")
	p.expect("LICENSES.txt")
	p.expect("Version 2.0, January 2004")
	p.expect("Grant of Patent License")
	p.expect("END OF TERMS AND CONDITIONS")
}
