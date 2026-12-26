package model

import "testing"

func TestPorts(t *testing.T) {
	good := Session{Port: 65535, Proxy: ProxyOptions{Port: 1080}, SSH: SSHOptions{Forwards: []PortForward{{BindPort: 1, DestPort: 0}}}}
	if good.CheckPorts() != nil || good.DropPorts() || len(good.SSH.Forwards) != 1 {
		t.Fatal("refused ports that are fine")
	}
	bad := Session{Port: 99999, Proxy: ProxyOptions{Port: -1}, SSH: SSHOptions{Forwards: []PortForward{{BindPort: 8080, DestPort: 80}, {BindPort: 70000, DestPort: 80}}}}
	if bad.CheckPorts() == nil {
		t.Fatal("accepted port 99999")
	}
	if !bad.DropPorts() || bad.CheckPorts() != nil || bad.Port != 0 || bad.Proxy.Port != 0 || len(bad.SSH.Forwards) != 1 {
		t.Fatalf("%+v", bad)
	}
}
