package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// The Linux staging helper also writes an inventory of the actual Debian
// packages used, so the web engine and libraries appear in the main SBOM.
func linuxRuntime(out string) ([]part, error) {
	if err := run(nil, "", "python3", "build/linux-runtime.py", out); err != nil {
		return nil, err
	}
	dir := filepath.Join(out, "lib", "notices")
	data, err := os.ReadFile(filepath.Join(dir, "packages.json"))
	if err != nil {
		return nil, err
	}
	var packages []struct{ Name, Version string }
	if err := json.Unmarshal(data, &packages); err != nil {
		return nil, err
	}
	var list []part
	for _, p := range packages {
		list = append(list, part{name: p.Name, version: p.Version, kind: "deb", dir: filepath.Join(dir, p.Name)})
	}
	return list, nil
}
