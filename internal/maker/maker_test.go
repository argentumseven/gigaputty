package maker

import "testing"

func TestOf(t *testing.T) {
	for mac, want := range map[string]string{
		"00:00:0c:12:34:56": "Cisco Systems, Inc",
		"0000.0c12.3456":    "Cisco Systems, Inc",
		"B8-27-EB-00-00-01": "Raspberry Pi Foundation",
		"00:50:56:aa:bb:cc": "VMware, Inc.",
		"52:54:00:12:34:56": "QEMU or KVM virtual machine",
		"02:42:ac:11:00:02": "Docker container",
		"da:a1:19:00:00:01": "Random or virtual address, no vendor",
		"01:00:5e:00:00:fb": "Multicast",
		"ff:ff:ff:ff:ff:ff": "Broadcast",
		"00:00:0c":          "",
		"zz:zz:zz:zz:zz:zz": "",
	} {
		if got := Of(mac); got != want {
			t.Errorf("%s is of %q, not %q", mac, got, want)
		}
	}
	if n := len(companies()); n < 50000 {
		t.Errorf("only %d prefixes", n)
	}
	// A small block belongs to another one than the large block around it.
	small := 0
	for p := range companies() {
		if len(p) > 6 {
			small++
		}
	}
	if small < 5000 {
		t.Errorf("only %d small blocks", small)
	}
}

func BenchmarkFirst(b *testing.B) {
	for b.Loop() {
		companies()
	}
}
