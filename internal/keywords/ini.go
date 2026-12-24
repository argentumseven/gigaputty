package keywords

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Parse reads a rule set. Two formats are supported: the native one written by
// Format, and flat keyword lists with BGR colours:
//
//	D:"Match Case"=00000000
//	D:"Regex Line Mode"=00000001
//	Z:"Keyword List V2"=00000001
//	 "\b(down)\b",000000ff,00000001
func Parse(id string, data []byte) (*Set, error) {
	text := decodeText(data)
	if listHeader.MatchString(text) {
		return parseList(id, text)
	}
	return parseNative(id, text)
}

func decodeText(data []byte) string {
	order := binary.ByteOrder(nil)
	switch {
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		order = binary.LittleEndian
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		order = binary.BigEndian
	}
	if order != nil {
		data = data[2:]
		u := make([]uint16, len(data)/2)
		for i := range u {
			u[i] = order.Uint16(data[i*2:])
		}
		return string(utf16.Decode(u))
	}
	return string(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}))
}

func parseBool(v string) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func splitList(v string) (out []string) {
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseNative(id, text string) (*Set, error) {
	s := &Set{ID: id, Name: id, Rules: []Rule{}}
	var rule *Rule
	section := ""
	seen := map[string]bool{}
	finish := func() error {
		if rule == nil {
			return nil
		}
		if rule.Pattern == "" {
			return fmt.Errorf("rule %q has no pattern", rule.Name)
		}
		s.Rules = append(s.Rules, *rule)
		rule = nil
		return nil
	}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimRight(line, "\r"))
		if line == "" || line[0] == ';' || line[0] == '#' {
			continue
		}
		if line[0] == '[' && line[len(line)-1] == ']' {
			if err := finish(); err != nil {
				return nil, err
			}
			kind, name, _ := strings.Cut(line[1:len(line)-1], ":")
			section = strings.ToLower(strings.TrimSpace(kind))
			if section == "rule" {
				name = strings.TrimSpace(name)
				rid := ruleID(name, seen)
				seen[rid] = true
				rule = &Rule{ID: rid, Name: name, MatchCase: s.MatchCase, WordMode: s.WordMode}
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected key = value", n+1)
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		switch section {
		case "set":
			switch key {
			case "name":
				s.Name = value
			case "description":
				s.Description = value
			case "category":
				s.Category = value
			case "include":
				for _, v := range splitList(value) {
					name, from, _ := strings.Cut(v, ":")
					n, _ := strconv.Atoi(strings.TrimSpace(from))
					s.Include = append(s.Include, Include{strings.TrimSpace(name), clampLevel(n)})
				}
			case "detect":
				s.Detect = value
			case "detect-output":
				s.DetectOutput = value
			case "match-case":
				s.MatchCase = parseBool(value)
			case "whole-words":
				s.WordMode = parseBool(value)
			}
		case "samples":
			if key == "sample" {
				s.Samples = append(s.Samples, value)
			}
		case "rule":
			switch key {
			case "id":
				if id := slug(value); id != "" && !seen[id] {
					delete(seen, rule.ID)
					seen[id] = true
					rule.ID = id
				}
			case "pattern":
				rule.Pattern = value
			case "text":
				rule.Pattern, rule.Literal = value, true
			case "description":
				rule.Description = value
			case "color", "colour":
				rule.Color = value
			case "background":
				rule.Background = value
			case "style":
				rule.Style = strings.Join(splitList(value), ",")
			case "group":
				rule.Group, _ = strconv.Atoi(value)
			case "match-case":
				rule.MatchCase = parseBool(value)
			case "whole-words":
				rule.WordMode = parseBool(value)
			case "topic":
				rule.Topic = value
			case "level":
				n, _ := strconv.Atoi(value)
				rule.Level = clampLevel(n)
			case "enabled":
				rule.Disabled = !parseBool(value)
			}
		default:
			return nil, fmt.Errorf("line %d: unexpected entry outside of a section", n+1)
		}
	}
	if err := finish(); err != nil {
		return nil, err
	}
	if len(s.Rules) == 0 && len(s.Include) == 0 {
		return nil, errors.New("no highlight rules found")
	}
	return s, nil
}

// ruleID is the ID of a rule that does not name one itself.
func ruleID(name string, seen map[string]bool) string {
	id := slug(name)
	for i := 2; id == "" || seen[id]; i++ {
		id = fmt.Sprintf("%s-%d", slug(name), i)
	}
	return id
}

// Format writes the native format.
func Format(s *Set) []byte {
	var b bytes.Buffer
	oneLine := func(v string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(v) }
	kv := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s = %s\n", k, oneLine(v))
		}
	}
	flag := func(k string, v bool) {
		if v {
			fmt.Fprintf(&b, "%s = true\n", k)
		}
	}
	b.WriteString("[set]\n")
	kv("name", s.Name)
	kv("description", s.Description)
	kv("category", s.Category)
	kv("detect", s.Detect)
	kv("detect-output", s.DetectOutput)
	var inc []string
	for _, i := range s.Include {
		if i.From > 1 {
			inc = append(inc, i.ID+":"+strconv.Itoa(i.From))
		} else {
			inc = append(inc, i.ID)
		}
	}
	kv("include", strings.Join(inc, ", "))
	flag("match-case", s.MatchCase)
	flag("whole-words", s.WordMode)
	seen := map[string]bool{}
	for _, r := range s.Rules {
		name := r.Name
		if name == "" {
			name = r.ID
		}
		name = strings.NewReplacer("[", "(", "]", ")").Replace(oneLine(name))
		fmt.Fprintf(&b, "\n[rule: %s]\n", name)
		if ruleID(name, seen) != r.ID {
			kv("id", r.ID)
		}
		seen[r.ID] = true
		kv("topic", r.Topic)
		if r.Level > 0 {
			kv("level", strconv.Itoa(r.Level))
		}
		kv("description", r.Description)
		if r.Literal {
			kv("text", r.Pattern)
		} else {
			kv("pattern", r.Pattern)
		}
		kv("color", r.Color)
		kv("background", r.Background)
		kv("style", r.Style)
		if r.Group > 0 {
			kv("group", strconv.Itoa(r.Group))
		}
		if r.MatchCase != s.MatchCase {
			kv("match-case", strconv.FormatBool(r.MatchCase))
		}
		if r.WordMode != s.WordMode {
			kv("whole-words", strconv.FormatBool(r.WordMode))
		}
		if r.Disabled {
			kv("enabled", "false")
		}
	}
	if len(s.Samples) > 0 {
		b.WriteString("\n[samples]\n")
		for _, v := range s.Samples {
			kv("sample", v)
		}
	}
	return b.Bytes()
}

var (
	listHeader = regexp.MustCompile(`(?m)^\s*Z:"Keyword List[^"]*"=`)
	listFlag   = regexp.MustCompile(`(?m)^\s*D:"([^"]+)"=([0-9a-fA-F]{8})`)
	listEntry  = regexp.MustCompile(`^\s*"(.*)",([0-9a-fA-F]{8})((?:,[0-9a-fA-F]{8})*)\s*$`)
	listLabel  = regexp.MustCompile(`^(?:--+|\[\*\]|#+|=+)\s*([\w ,./():!-]+)$`)
)

// parseList reads the flat format. Entries are matched per word unless the
// file asks for line mode. Heading entries such as "--interfaces" name the
// rules below them.
func parseList(id, text string) (*Set, error) {
	s := &Set{ID: id, Name: id, Category: "Imported", WordMode: true, Rules: []Rule{}}
	for _, m := range listFlag.FindAllStringSubmatch(text, -1) {
		on := strings.Trim(m[2], "0") != ""
		switch m[1] {
		case "Match Case":
			s.MatchCase = on
		case "Regex Line Mode":
			s.WordMode = !on
		}
	}
	label, count := "", 0
	for _, line := range strings.Split(text, "\n") {
		m := listEntry.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil || m[1] == "" {
			continue
		}
		if l := listLabel.FindStringSubmatch(m[1]); l != nil {
			label, count = strings.TrimSpace(strings.ReplaceAll(l[1], "_", " ")), 0
			continue
		}
		count++
		name := label
		if name == "" {
			name = "rule"
		}
		if count > 1 || label == "" {
			name = fmt.Sprintf("%s %d", name, count)
		}
		flags := uint64(0)
		if m[3] != "" {
			flags, _ = strconv.ParseUint(m[3][1:9], 16, 32)
		}
		rid := slug(name)
		for i := 2; containsRule(s.Rules, rid); i++ {
			rid = fmt.Sprintf("%s-%d", slug(name), i)
		}
		s.Rules = append(s.Rules, Rule{
			ID: rid, Name: name, Pattern: m[1], Literal: flags&1 == 0,
			Color: "#" + strings.ToLower(m[2][6:8]+m[2][4:6]+m[2][2:4]), MatchCase: s.MatchCase, WordMode: s.WordMode,
		})
	}
	if len(s.Rules) == 0 {
		return nil, errors.New("no highlight rules found")
	}
	return s, nil
}

func containsRule(rules []Rule, id string) bool {
	for _, r := range rules {
		if r.ID == id {
			return true
		}
	}
	return false
}

func formatList(s *Set, palette []PaletteColor) []byte {
	var b bytes.Buffer
	d := func(k string, on bool) {
		v := 0
		if on {
			v = 1
		}
		fmt.Fprintf(&b, "D:%q=%08x\r\n", k, v)
	}
	d("Match Case", s.MatchCase)
	d("Regex Line Mode", !s.WordMode)
	fmt.Fprintf(&b, "Z:\"Keyword List V2\"=%08x\r\n", len(s.Rules))
	for _, r := range s.Rules {
		c := r.Color
		for _, p := range palette {
			if p.Name == c {
				c = p.Dark
			}
		}
		if !hexColor.MatchString(c) {
			c = "#c0c0c0"
		}
		flags := 1
		if r.Literal {
			flags = 0
		}
		fmt.Fprintf(&b, " \"%s\",00%s%s%s,%08x\r\n", r.Pattern, c[5:7], c[3:5], c[1:3], flags)
	}
	return b.Bytes()
}

// clampLevel keeps 0 as "not given".
func clampLevel(n int) int { return min(max(n, 0), MaxLevel) }
