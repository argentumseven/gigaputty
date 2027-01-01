// Package maker tells which company a MAC address belongs to, from the public
// listing of the IEEE. Nobody has to be asked for that.
package maker

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"strconv"
	"strings"
	"sync"
)

// The list is written by build/makers.py, this one from version 2.1.93 of the
// npm package oui-data. LICENSE is that of the package.
//
//go:embed makers.gz
var list []byte

var companies = sync.OnceValue(func() map[string]string {
	z, err := gzip.NewReader(bytes.NewReader(list))
	if err != nil {
		return nil
	}
	out := make(map[string]string, 60000)
	for s := bufio.NewScanner(z); s.Scan(); {
		company, prefixes, _ := strings.Cut(s.Text(), "\t")
		for p := range strings.FieldsSeq(prefixes) {
			out[p] = company
		}
	}
	return out
})

// Of tells whose an address is, or what kind of address has no maker. mac has
// any of the usual forms.
func Of(mac string) string {
	hex := strings.ToUpper(strings.NewReplacer(":", "", "-", "", ".", "").Replace(mac))
	if len(hex) != 12 {
		return ""
	}
	first, err := strconv.ParseUint(hex[:2], 16, 8)
	switch {
	case err != nil:
		return ""
	case hex == "FFFFFFFFFFFF":
		return "Broadcast"
	case strings.HasPrefix(hex, "525400"):
		return "QEMU or KVM virtual machine"
	case strings.HasPrefix(hex, "0242"):
		return "Docker container"
	}
	for _, n := range []int{9, 7, 6} { // small blocks lie within large ones
		if c := companies()[hex[:n]]; c != "" && c != "IEEE Registration Authority" {
			return c
		}
	}
	switch {
	case first&1 != 0:
		return "Multicast"
	case first&2 != 0:
		return "Random or virtual address, no vendor"
	}
	return ""
}
