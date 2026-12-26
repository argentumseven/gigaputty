package serve

import (
	"net"
	"os"
	"strconv"
	"strings"
)

// wayOut is the index of the network adapter that leads out of the networks
// of this computer, or 0. It only reads the routing table.
func wayOut() int {
	b, _ := os.ReadFile("/proc/net/route")
	return adapterOf(string(b))
}

func adapterOf(routes string) int {
	name, best := "", 0
	for line := range strings.Lines(routes) {
		f := strings.Fields(line) // name, destination, gateway, flags, two counts, metric, mask
		if len(f) < 8 || f[1] != "00000000" || f[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(f[3], 16, 32)
		metric, err2 := strconv.Atoi(f[6])
		if err != nil || err2 != nil || flags&1 == 0 { // it is not up
			continue
		}
		if name == "" || metric < best {
			name, best = f[0], metric
		}
	}
	if i, err := net.InterfaceByName(name); err == nil {
		return i.Index
	}
	return 0
}
