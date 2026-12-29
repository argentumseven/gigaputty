package fault_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/fault"
)

type sensitiveError struct{}

func (sensitiveError) Error() string { return "hunter2" }
func (sensitiveError) RuntimeError() {}

func TestCatch(t *testing.T) {
	if err := fault.Catch(func() error { return nil }); err != nil {
		t.Error(err)
	}
	plain := errors.New("plain")
	if err := fault.Catch(func() error { return plain }); err != plain {
		t.Error(err)
	}
	var e *fault.Error
	list := []int{}
	err := fault.Catch(func() error { list[len(list)+3]++; return nil })
	if !errors.As(err, &e) || !strings.HasPrefix(e.Where, "fault_test.go:") || e.What == "" {
		t.Error(err)
	}
	// What a server sent does not get into a message.
	if err := fault.Catch(func() error { panic(sensitiveError{}) }); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Error(err)
	}
	c := make(chan error)
	fault.Go(func() { panic(1) }, func(err error) { c <- err })
	if err := <-c; !errors.As(err, &e) {
		t.Error(err)
	}
}
