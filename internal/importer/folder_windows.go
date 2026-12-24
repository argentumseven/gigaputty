package importer

import "golang.org/x/sys/windows/registry"

// configPaths asks the registry, for folders that were moved elsewhere: programs
// keep their options in Software\maker\product.
func configPaths() (out []string) {
	keys := func(path string) []string {
		k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			return nil
		}
		defer k.Close()
		names, _ := k.ReadSubKeyNames(-1)
		return names
	}
	for _, maker := range keys("Software") {
		if maker == "Classes" || maker == "Microsoft" {
			continue // large, and neither holds one
		}
		for _, product := range keys(`Software\` + maker) {
			k, err := registry.OpenKey(registry.CURRENT_USER, `Software\`+maker+`\`+product, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			if p, _, err := k.GetStringValue("Config Path"); err == nil {
				if x, err := registry.ExpandString(p); err == nil {
					p = x
				}
				out = append(out, p)
			}
			k.Close()
		}
	}
	return out
}
