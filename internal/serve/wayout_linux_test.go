package serve

import (
	"net"
	"testing"
)

func TestWayOut(t *testing.T) {
	lo, err := net.InterfaceByName("lo")
	if err != nil {
		t.Skip(err)
	}
	const head = "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n"
	for name, c := range map[string]struct {
		routes string
		want   int
	}{
		"none":       {head + "eth9\t000200C0\t00000000\t0001\t0\t0\t0\t00FFFFFF\t0\t0\t0\n", 0},
		"empty":      {"", 0},
		"lowest":     {head + "eth9\t00000000\t010200C0\t0003\t0\t0\t600\t00000000\t0\t0\t0\nlo\t00000000\t010200C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n", lo.Index},
		"not up":     {head + "lo\t00000000\t010200C0\t0002\t0\t0\t100\t00000000\t0\t0\t0\n", 0},
		"half (vpn)": {head + "lo\t00000000\t010200C0\t0003\t0\t0\t0\t00000080\t0\t0\t0\n", 0},
	} {
		if got := adapterOf(c.routes); got != c.want {
			t.Errorf("%s: %d, not %d", name, got, c.want)
		}
	}
}
