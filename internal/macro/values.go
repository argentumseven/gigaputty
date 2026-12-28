package macro

import "strings"

// valueTexts say where each value comes from and what happens with it.
var valueTexts = map[string]string{
	"username":  "The name that signed in to this session. If GigaPuTTY does not know it, for example on a console, it asks once.",
	"host":      "The address in the settings of this session. A console has none, and the macro stops there.",
	"port":      "The port of this session. A console has none, and the macro stops there.",
	"name":      "The name of this session in GigaPuTTY.",
	"date":      "Today's date on this computer, as in 2026-03-09.",
	"time":      "The time on this computer, as in 14:05:00.",
	"selection": "The text that is selected in the terminal. If nothing is, the macro stops before it sends half a command.",
}

// ValueText explains a value such as {{host}}, given its tag or its name.
func ValueText(tag string) string {
	return valueTexts[ValueName(tag)]
}

// ValueName is the name of a value in its tag.
func ValueName(tag string) string {
	name := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tag, "{{"), "}}")))
	if name == "session" {
		return "name"
	}
	return name
}
