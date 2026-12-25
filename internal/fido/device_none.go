//go:build !cgo && !windows

package fido

import (
	"context"
	"errors"
	"time"
)

var errNone = errors.New("this build cannot use security keys itself, the key agent can")

func sign(context.Context, Hands, Key, []byte, time.Duration) (*Signature, error) {
	return nil, errNone
}

func create(context.Context, Hands, string, int, bool) (*Credential, error) { return nil, errNone }
