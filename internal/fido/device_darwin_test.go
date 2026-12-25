//go:build cgo

package fido

import (
	"context"
	"errors"
	"os"
	"testing"
)

type nobody struct{}

func (nobody) Hint(string) {}
func (nobody) PIN(context.Context, bool, int) (string, error) {
	return "", errors.New("nobody is there")
}

// The library loads and looks for devices, of which there are none.
func TestLibrary(t *testing.T) {
	if os.Getenv("GP_FIDO") == "" {
		t.Skip("GP_FIDO is not set")
	}
	k := Key{Application: "ssh:", Handle: []byte{1}, Algorithm: ES256, Touch: true}
	if _, err := Sign(t.Context(), nobody{}, k, []byte("x"), 0); !errors.Is(err, ErrMissing) {
		t.Error(err)
	}
}
