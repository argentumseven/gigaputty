// Package fault keeps a mistake in the work of one connection from ending the
// program, and with it all the others.
//
// Only what runs in the same goroutine is caught, and running out of memory
// never is. So the work must give up its locks with defer.
package fault

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// Error is a panic that was caught. It has the place in the program, but none
// of its data: a panic can carry anything that a server sent.
type Error struct {
	What  string // fixed category, never the panic value
	Where string // file and line
}

func (e *Error) Error() string {
	return fmt.Sprintf("something in this program failed at %s. Check the outcome before trying again", e.Where)
}

// Catch runs fn and turns a panic into an error.
func Catch(fn func() error) (err error) {
	defer func() {
		if e := recover(); e != nil {
			err = caught(e)
		}
	}()
	return fn()
}

// Go runs fn beside the caller, and failed after a panic.
func Go(fn func(), failed func(error)) {
	go func() {
		if err := Catch(func() error { fn(); return nil }); err != nil && failed != nil {
			failed(err)
		}
	}()
}

func caught(e any) error {
	out := &Error{What: "panic", Where: "an unknown place"}
	switch e.(type) {
	case runtime.Error:
		out.What = "runtime fault"
	case error:
		out.What = "internal error"
	}
	// Even a runtime.Error may be implemented by an application type.
	// Never call Error or String on the recovered value or include its type in the message.
	pc := make([]uintptr, 40)
	frames := runtime.CallersFrames(pc[:runtime.Callers(3, pc)])
	for {
		f, more := frames.Next()
		if strings.Contains(f.Function, "gigaputty") && !strings.Contains(f.Function, "/internal/fault.") {
			out.Where = fmt.Sprintf("%s:%d", filepath.Base(f.File), f.Line)
			return out
		}
		if !more {
			return out
		}
	}
}
