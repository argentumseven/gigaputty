package importer

import (
	"errors"
	"strconv"

	"golang.org/x/sys/windows/registry"
)

func puttySessions() (map[string]map[string]string, error) {
	const root = `Software\SimonTatham\PuTTY\Sessions`
	k, err := registry.OpenKey(registry.CURRENT_USER, root, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, errors.New("no PuTTY sessions found for this user")
	}
	defer k.Close()
	names, err := k.ReadSubKeyNames(-1)
	if err != nil {
		return nil, err
	}
	out := map[string]map[string]string{}
	for _, n := range names {
		s, err := registry.OpenKey(registry.CURRENT_USER, root+`\`+n, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v := map[string]string{}
		values, _ := s.ReadValueNames(-1)
		for _, name := range values {
			if str, _, err := s.GetStringValue(name); err == nil {
				v[name] = str
			} else if num, _, err := s.GetIntegerValue(name); err == nil {
				v[name] = strconv.FormatUint(num, 10)
			}
		}
		s.Close()
		out[unmunge(n)] = v
	}
	return out, nil
}
