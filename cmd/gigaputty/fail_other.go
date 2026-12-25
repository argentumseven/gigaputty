//go:build !windows

package main

import "log"

func fail(err error) { log.Print(err) }
