//go:build !windows

package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"syscall"
)

const path = "/etc/gigaputty/policy.json"

func load() (Policy, error) { return read(path, 0) }

// read takes a file only if nobody but its owner can change it.
func read(path string, owner uint32) (Policy, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Policy{}, nil
	}
	p := Policy{Source: path}
	if err != nil {
		return p, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return p, err
	}
	if s, ok := st.Sys().(*syscall.Stat_t); !ok || s.Uid != owner || st.Mode().Perm()&0o022 != 0 {
		return p, errors.New("the file does not belong to root, or others can change it")
	}
	b, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return p, err
	}
	var v struct {
		Off         []string `json:"off"`
		PythonIndex string   `json:"pythonIndex"`
		PythonData  string   `json:"pythonData"`
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return p, err
	}
	for _, n := range v.Off {
		if Names[n] == "" {
			return p, errors.New("it turns off something that is not known: " + n)
		}
	}
	p.Off, p.PythonIndex, p.PythonData = v.Off, v.PythonIndex, v.PythonData
	return p, nil
}
