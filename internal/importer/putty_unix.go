//go:build !windows

package importer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func puttyStored() (d puttyData, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return d, err
	}
	for _, dir := range []string{filepath.Join(home, ".putty"), filepath.Join(home, ".config", "putty")} {
		d = puttyData{sessions: map[string]map[string]string{}, hosts: map[string]string{}}
		files, _ := os.ReadDir(filepath.Join(dir, "sessions"))
		for _, f := range files {
			if v := pairs(filepath.Join(dir, "sessions", f.Name()), "="); v != nil {
				if font := strings.TrimPrefix(v["FontName"], "client:"); font != v["FontName"] {
					v["Font"], v["FontHeight"] = puttyFont(font)
				}
				d.sessions[unmunge(f.Name())] = v
			}
		}
		if v := pairs(filepath.Join(dir, "sshhostkeys"), " "); v != nil {
			d.hosts = v
		}
		if len(d.sessions)+len(d.hosts) > 0 {
			return d, nil
		}
	}
	return d, errors.New("PuTTY has stored nothing for this user")
}

// puttyFont splits "Fira Code Medium 11" into the family and the size.
func puttyFont(s string) (name, size string) {
	name, size, ok := cutLast(s, " ")
	if !ok || strings.Trim(size, "0123456789") != "" {
		return s, ""
	}
	return name, size
}

func pairs(file, sep string) map[string]string {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	v := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if k, val, ok := strings.Cut(line, sep); ok {
			v[k] = val
		}
	}
	return v
}
