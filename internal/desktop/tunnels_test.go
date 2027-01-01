package desktop

import (
	"testing"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/model"
)

func TestTunnelWords(t *testing.T) {
	busy := map[int]bool{8443: true, 8444: true}
	free := func(n int) bool { return !busy[n] }
	for dest, want := range map[int]int{443: 8445, 80: 8080, 22: 2222, 23: 10023, 8006: 8006} {
		if n := app.LocalPort(dest, free); n != want {
			t.Error(dest, n)
		}
	}
	title, how := leads(model.PortForward{Kind: "local", BindPort: 8443, DestHost: "10.0.0.5", DestPort: 443}, "sw-01")
	if title != "10.0.0.5:443" || how != "localhost:8443 on this computer leads to 10.0.0.5:443" {
		t.Error(title, how)
	}
	title, how = leads(model.PortForward{Kind: "remote", BindPort: 9000, DestHost: "localhost", DestPort: 80}, "sw-01")
	if title != "This computer, seen from sw-01" || how != "localhost:9000 on sw-01 leads to localhost:80" {
		t.Error(title, how)
	}
}
