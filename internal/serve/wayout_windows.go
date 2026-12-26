package serve

import "golang.org/x/sys/windows"

// wayOut is the index of the network adapter that leads out of the networks
// of this computer, or 0. Windows looks into its routing table and sends
// nothing. The address is one that is reserved for documentation.
func wayOut() int {
	var index uint32
	if windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: [4]byte{198, 51, 100, 1}}, &index) != nil {
		return 0
	}
	return int(index)
}
