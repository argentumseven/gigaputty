//go:build !windows

package importer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func puttySessions() (map[string]map[string]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{filepath.Join(home, ".putty", "sessions"), filepath.Join(home, ".config", "putty", "sessions")} {
		files, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		out := map[string]map[string]string{}
		for _, f := range files {
			data, err := os.ReadFile(filepath.Join(dir, f.Name()))
			if err != nil {
				continue
			}
			v := map[string]string{}
			for _, line := range strings.Split(string(data), "\n") {
				if k, val, ok := strings.Cut(line, "="); ok {
					v[k] = val
				}
			}
			out[unmunge(f.Name())] = v
		}
		return out, nil
	}
	return nil, errors.New("no PuTTY sessions found for this user")
}
