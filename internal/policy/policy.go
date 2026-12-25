// Package policy reads what the administrator of a computer has decided. The
// user cannot change it: it is in a place that only administrators can write.
//
// Windows: values below HKEY_LOCAL_MACHINE\SOFTWARE\Policies\GigaPuTTY, a DWORD
// of 0 turns a feature off, PythonIndex and PythonData are texts.
// Others: /etc/gigaputty/policy.json, which must belong to root, such as
// {"off": ["insecureProtocols", "python"], "pythonIndex": "https://…"}.
package policy

import (
	"fmt"
	"slices"
)

// What can be turned off, and how it is called in a message.
var Names = map[string]string{
	"insecureProtocols": "Protocols without encryption",
	"oldEncryption":     "Obsolete encryption",
	"savedPasswords":    "Saving passwords",
	"localShells":       "Local shells",
	"scripts":           "Scripts",
	"python":            "Python scripts",
	"libraries":         "Adding libraries for scripts",
	"servers":           "Servers on this computer",
	"automation":        "Automation",
	"localAPI":          "The local interface for other programs",
}

// Policy is what applies on this computer.
type Policy struct {
	Source      string   `json:"source"` // where it comes from, "" = there is none
	Off         []string `json:"off"`
	PythonIndex string   `json:"pythonIndex,omitempty"`
	PythonData  string   `json:"pythonData,omitempty"`
	Problem     string   `json:"problem,omitempty"`
}

// Load reads the policy. One that is there but cannot be read turns everything
// off, so that a mistake in it does not open what it should close.
func Load() Policy {
	p, err := load()
	if err != nil {
		p.Off, p.Problem = nil, fmt.Sprintf("The rules of the administrator cannot be read (%v), so everything they can turn off is off.", err)
		for n := range Names {
			p.Off = append(p.Off, n)
		}
	}
	slices.Sort(p.Off)
	return p
}

// Check returns an error when a feature is turned off.
func (p Policy) Check(what string) error {
	if slices.Contains(p.Off, what) {
		return fmt.Errorf("%s: turned off by the administrator of this computer", Names[what])
	}
	return nil
}
