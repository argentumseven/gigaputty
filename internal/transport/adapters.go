//go:build !darwin || cgo

package transport

import "go.bug.st/serial/enumerator"

func detailedPorts() []SerialPort {
	out := []SerialPort{}
	if list, err := enumerator.GetDetailedPortsList(); err == nil {
		for _, p := range list {
			sp := SerialPort{Name: p.Name, Product: p.Product, SerialNumber: p.SerialNumber}
			if p.IsUSB {
				sp.USB = p.VID + ":" + p.PID
			}
			out = append(out, sp)
		}
		return out
	}
	return nil
}
