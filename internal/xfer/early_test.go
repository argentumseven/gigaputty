package xfer

import (
	"bytes"
	"strings"
	"testing"
)

// A file that ends before its announced size is not whole.
func TestEarlyEnd(t *testing.T) {
	block := append([]byte{soh, 1, 254}, make([]byte, 128)...)
	block = append(block, 0, 0) // the CRC of zeros
	for _, x := range []struct {
		size  int64
		sends string
		bad   bool
	}{
		{100, string(block) + "\x04", false},
		{-1, string(block) + "\x04", false},
		{5000, string(block) + "\x04\x04\x04", true},
		{128, "\x04" + string(block) + "\x04", false}, // a damaged byte looked like the end
	} {
		var sent, got bytes.Buffer
		p := NewPort(&sent)
		p.Feed([]byte(x.sends))
		err := p.receiveBlocks(t.Context(), &got, "f", x.size)
		if (err != nil) != x.bad || x.bad && !strings.Contains(err.Error(), "128 of 5000") {
			t.Errorf("size %d: %v, received %d", x.size, err, got.Len())
		}
	}
}
