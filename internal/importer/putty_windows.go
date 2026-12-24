package importer

import (
	"errors"
	"strconv"

	"golang.org/x/sys/windows/registry"
)

func puttyStored() (puttyData, error) {
	const root = `Software\SimonTatham\PuTTY\`
	d := puttyData{sessions: map[string]map[string]string{}, hosts: puttyValues(root + "SshHostKeys")}
	if k, err := registry.OpenKey(registry.CURRENT_USER, root+"Sessions", registry.ENUMERATE_SUB_KEYS); err == nil {
		names, _ := k.ReadSubKeyNames(-1)
		k.Close()
		for _, n := range names {
			d.sessions[unmunge(n)] = puttyValues(root + `Sessions\` + n)
		}
	}
	if len(d.sessions)+len(d.hosts) == 0 {
		return d, errors.New("PuTTY has stored nothing for this user")
	}
	return d, nil
}

func puttyValues(path string) map[string]string {
	v := map[string]string{}
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	if err != nil {
		return v
	}
	defer k.Close()
	names, _ := k.ReadValueNames(-1)
	for _, name := range names {
		if str, _, err := k.GetStringValue(name); err == nil {
			v[name] = str
		} else if num, _, err := k.GetIntegerValue(name); err == nil {
			v[name] = strconv.FormatUint(num, 10)
		}
	}
	return v
}
