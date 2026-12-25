package policy

import (
	"errors"
	"slices"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const path = `SOFTWARE\Policies\GigaPuTTY`

func load() (Policy, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return Policy{}, nil
	}
	p := Policy{Source: `HKEY_LOCAL_MACHINE\` + path}
	if err != nil {
		return p, err
	}
	defer k.Close()
	names, err := k.ReadValueNames(0)
	if err != nil {
		return p, err
	}
	for _, n := range names {
		switch {
		case strings.EqualFold(n, "pythonIndex"), strings.EqualFold(n, "pythonData"):
			v, _, err := k.GetStringValue(n)
			if err != nil {
				return p, err
			}
			if strings.EqualFold(n, "pythonIndex") {
				p.PythonIndex = v
			} else {
				p.PythonData = v
			}
		default:
			i := ""
			for known := range Names {
				if strings.EqualFold(known, n) {
					i = known
				}
			}
			if i == "" {
				return p, errors.New("it has a value that is not known: " + n)
			}
			v, _, err := k.GetIntegerValue(n)
			if err != nil {
				return p, err
			}
			if v == 0 && !slices.Contains(p.Off, i) {
				p.Off = append(p.Off, i)
			}
		}
	}
	return p, nil
}
