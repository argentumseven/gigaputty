// Package rpc calls the methods of the application by name. The desktop
// window uses its own binding; this one serves the browser during development
// and the tests.
package rpc

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
)

var errType = reflect.TypeFor[error]()

// Call invokes an exported method with JSON arguments. Several results are
// returned as an array, like the desktop binding does.
func Call(target any, method string, args []json.RawMessage) (any, error) {
	m := reflect.ValueOf(target).MethodByName(method)
	if !m.IsValid() {
		return nil, errors.New("unknown method " + method)
	}
	t := m.Type()
	if len(args) != t.NumIn() {
		return nil, fmt.Errorf("%s takes %d arguments, got %d", method, t.NumIn(), len(args))
	}
	in := make([]reflect.Value, len(args))
	for i, raw := range args {
		v := reflect.New(t.In(i))
		if err := json.Unmarshal(raw, v.Interface()); err != nil {
			return nil, fmt.Errorf("%s argument %d: %w", method, i+1, err)
		}
		in[i] = v.Elem()
	}
	out := m.Call(in)
	var err error
	if n := len(out); n > 0 && t.Out(n-1) == errType {
		err, _ = out[n-1].Interface().(error)
		out = out[:n-1]
	}
	switch len(out) {
	case 0:
		return nil, err
	case 1:
		return out[0].Interface(), err
	}
	all := make([]any, len(out))
	for i, v := range out {
		all[i] = v.Interface()
	}
	return all, err
}
