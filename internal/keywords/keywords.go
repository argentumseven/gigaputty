// Package keywords manages the highlight rule sets.
//
// Built-in sets are embedded and never modified; user changes to them are kept
// apart, so updates of the defaults do not clobber them.
package keywords

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/vault"
)

//go:embed sets/*.ini
var builtin embed.FS

// Set is one .ini file.
type Set struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Category    string `json:"category,omitempty"`
	Builtin     bool   `json:"builtin"`
	WordMode    bool   `json:"wordMode,omitempty"` // patterns must match whole blank separated words
	MatchCase   bool   `json:"matchCase,omitempty"`
	// Include adds other sets below this one. A set without rules of its own
	// that includes several others is a collection.
	Include      []Include `json:"include,omitempty"`
	Detect       string    `json:"detect,omitempty"`
	DetectOutput string    `json:"detectOutput,omitempty"`
	Rules        []Rule    `json:"rules"`
	Samples      []string  `json:"samples,omitempty"`
}

// Rule colors the text matched by a regular expression.
type Rule struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Pattern     string `json:"pattern"`
	Literal     bool   `json:"literal,omitempty"`
	MatchCase   bool   `json:"matchCase,omitempty"`
	WordMode    bool   `json:"wordMode,omitempty"`
	Group       int    `json:"group,omitempty"` // color only this capture group
	Color       string `json:"color,omitempty"` // palette name or #rrggbb
	Background  string `json:"background,omitempty"`
	Style       string `json:"style,omitempty"` // bold, underline, reverse; comma separated
	Topic       string `json:"topic,omitempty"` // heading in the rule list
	Level       int    `json:"level,omitempty"` // thoroughness step from which the rule is shown, 1 to MaxLevel
	Disabled    bool   `json:"disabled,omitempty"`
	Set         string `json:"set,omitempty"`
	Overridden  bool   `json:"overridden,omitempty"` // built-in, changed by the user
	Own         bool   `json:"own,omitempty"`        // added to a built-in set by the user

	// Set by Resolve.
	Layer  int  `json:"layer,omitempty"`  // index of the active set the rule came from
	Silent bool `json:"silent,omitempty"` // above the chosen level, see Resolve
}

// Thoroughness steps: 1 problems, 2 states, 3 names and addresses, 4 detail,
// 5 everything.
const (
	DefaultLevel = 3
	MaxLevel     = 5
)

// Include refers to another set. Its rules are not shown below step From, so
// that a file without levels of its own can take part in the scale.
type Include struct {
	ID   string `json:"id"`
	From int    `json:"from,omitempty"`
}

// change is what the user changed in a rule of a built-in set. Nil fields
// follow the built-in rule, also when an update improves it.
type change struct {
	Name       *string `json:"name,omitempty"`
	Pattern    *string `json:"pattern,omitempty"`
	MatchCase  *bool   `json:"matchCase,omitempty"`
	Group      *int    `json:"group,omitempty"`
	Color      *string `json:"color,omitempty"`
	Background *string `json:"background,omitempty"`
	Style      *string `json:"style,omitempty"`
	Level      *int    `json:"level,omitempty"`
	Disabled   *bool   `json:"disabled,omitempty"`
}

func diff[T comparable](from, to T) *T {
	if from == to {
		return nil
	}
	return &to
}

func pick[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// PaletteColor is a named color with a value for dark and light terminals.
type PaletteColor struct {
	Name    string `json:"name"`
	Label   string `json:"label"`
	Dark    string `json:"dark"`
	Light   string `json:"light"`
	Changed bool   `json:"changed,omitempty"`
}

var defaultPalette = []PaletteColor{
	{Name: "critical", Label: "Failing now, dangerous", Dark: "#ff5470", Light: "#b0003a"},
	{Name: "bad", Label: "Bad, down, denied", Dark: "#ff7b72", Light: "#c0261c"},
	{Name: "warn", Label: "Warning, transitional", Dark: "#f2cc60", Light: "#8a5a00"},
	{Name: "good", Label: "Good, up, allowed", Dark: "#7ee787", Light: "#1a7f37"},
	{Name: "expected", Label: "Normal, nothing to do", Dark: "#a9cfa4", Light: "#3f7046"},
	{Name: "info", Label: "Informational", Dark: "#79c0ff", Light: "#0550ae"},
	{Name: "muted", Label: "Unimportant", Dark: "#8b949e", Light: "#667079"},
	{Name: "address", Label: "Addresses, accounts", Dark: "#56d4dd", Light: "#0b6e75"},
	{Name: "netmask", Label: "Netmasks, link-local", Dark: "#75a9b0", Light: "#44737a"},
	{Name: "interface", Label: "Interfaces, zones", Dark: "#d2a8ff", Light: "#6639ba"},
	{Name: "vlan", Label: "VLANs, areas, VRFs", Dark: "#9ad6c4", Light: "#2b6a59"},
	{Name: "route", Label: "Route metrics, communities", Dark: "#ffcf9e", Light: "#8f4b12"},
	{Name: "protocol", Label: "Protocols", Dark: "#ffa657", Light: "#a04100"},
	{Name: "identity", Label: "MACs, serials, models", Dark: "#b6a4e8", Light: "#584a99"},
	{Name: "user", Label: "User names", Dark: "#f5b8e0", Light: "#8e2f74"},
	{Name: "number", Label: "Numbers, rates, sizes", Dark: "#a5d6ff", Light: "#0a4a8a"},
	{Name: "time", Label: "Times, uptimes", Dark: "#93a7bd", Light: "#566a7e"},
	{Name: "keyword", Label: "Keywords, sections", Dark: "#ff9bce", Light: "#a40e6e"},
	{Name: "command", Label: "Commands, options", Dark: "#c3cdfb", Light: "#3b4a8f"},
	{Name: "string", Label: "Paths, strings", Dark: "#c9d17a", Light: "#5b6300"},
	{Name: "comment", Label: "Comments", Dark: "#86998a", Light: "#5c6b60"},
	{Name: "prompt", Label: "Prompts", Dark: "#58a6ff", Light: "#0969da"},
}

type customization struct {
	Palette map[string]PaletteColor      `json:"palette,omitempty"`
	Rules   map[string]map[string]change `json:"rules,omitempty"`
	Added   map[string][]Rule            `json:"added,omitempty"` // rules of the user in built-in sets
}

// Library gives access to all sets.
type Library struct {
	Profile *vault.Profile
	dir     string // user .ini files
	cfg     string // customization file
	mu      sync.Mutex
	builtin map[string]*Set
	detect  map[string]*regexp.Regexp // the compiled patterns of Detect
}

// NewLibrary opens the library stored below dir.
func NewLibrary(dir string) (*Library, error) {
	l := &Library{dir: filepath.Join(dir, "keywords"), cfg: filepath.Join(dir, "highlight.json"), builtin: map[string]*Set{}}
	files, err := builtin.ReadDir("sets")
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		data, err := builtin.ReadFile("sets/" + f.Name())
		if err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(f.Name(), ".ini")
		s, err := Parse(id, data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		s.Builtin = true
		l.builtin[id] = s
	}
	return l, nil
}

// Dir is where user sets are stored.
func (l *Library) Dir() string { return l.dir }

func (l *Library) load() customization {
	var c customization
	if data, err := l.Profile.Read(l.cfg); err == nil {
		json.Unmarshal(data, &c)
	}
	if c.Palette == nil {
		c.Palette = map[string]PaletteColor{}
	}
	if c.Rules == nil {
		c.Rules = map[string]map[string]change{}
	}
	for _, set := range c.Rules { // two rules had another spelling at first
		for _, id := range []string{"bad", "ok"} {
			if v, ok := set["neighbour-"+id]; ok {
				set["neighbor-"+id] = v
				delete(set, "neighbour-"+id)
			}
		}
	}
	if c.Added == nil {
		c.Added = map[string][]Rule{}
	}
	return c
}

func (l *Library) store(c customization) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return l.Profile.Update(l.cfg, func(old []byte) ([]byte, error) {
		if len(old) > 0 && !json.Valid(old) { // load took it for empty
			return nil, fmt.Errorf("%s has a mistake in it, correct it or delete it first", l.cfg)
		}
		return data, nil
	})
}

// get returns a set without overrides.
func (l *Library) get(id string) (*Set, error) {
	if s, ok := l.builtin[id]; ok {
		return s, nil
	}
	if !validID(id) {
		return nil, fmt.Errorf("invalid set name %q", id)
	}
	data, err := l.Profile.Read(filepath.Join(l.dir, id+".ini"))
	if err != nil {
		return nil, err
	}
	return Parse(id, data)
}

func validID(id string) bool {
	return id != "" && id == slug(id) && !strings.HasPrefix(id, ".")
}

var notSlug = regexp.MustCompile(`[^a-z0-9._-]+`)

func slug(s string) string {
	return strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-.")
}

// List returns every set with its overrides applied, sorted by name. A user
// file that cannot be parsed is returned in problems.
func (l *Library) List() (sets []Set, problems []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	for _, s := range l.builtin {
		sets = append(sets, c.apply(s))
	}
	files, _ := disk.Glob(l.dir, "*.ini")
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".ini")
		if l.builtin[id] != nil {
			problems = append(problems, filepath.Base(f)+": a built-in set has the same name")
			continue
		}
		s, err := l.get(id)
		if err != nil {
			problems = append(problems, filepath.Base(f)+": "+err.Error())
			continue
		}
		sets = append(sets, c.apply(s))
	}
	sort.Slice(sets, func(i, j int) bool {
		if sets[i].Category != sets[j].Category {
			return sets[i].Category < sets[j].Category
		}
		return sets[i].Name < sets[j].Name
	})
	return sets, problems
}

// apply returns the set with the changes of the user. Their own rules come
// first, so that they win.
func (c customization) apply(s *Set) Set {
	out := *s
	out.Rules = slices.Clone(s.Rules)
	for i := range out.Rules {
		r := &out.Rules[i]
		v, ok := c.Rules[s.ID][r.ID]
		if !ok {
			continue
		}
		r.Overridden = true
		pick(&r.Name, v.Name)
		pick(&r.Pattern, v.Pattern)
		pick(&r.MatchCase, v.MatchCase)
		pick(&r.Group, v.Group)
		pick(&r.Color, v.Color)
		pick(&r.Background, v.Background)
		pick(&r.Style, v.Style)
		pick(&r.Level, v.Level)
		pick(&r.Disabled, v.Disabled)
	}
	if own := c.Added[s.ID]; len(own) > 0 && s.Builtin {
		out.Rules = append(slices.Clone(own), out.Rules...)
		for i := range own {
			out.Rules[i].Own = true
		}
	}
	return out
}

// Ref is an active set. Several can be active at once; the first one wins
// where their rules overlap. Level 0 means DefaultLevel.
type Ref struct {
	ID    string `json:"id"`
	Level int    `json:"level,omitempty"`
}

// Resolve flattens sets and their includes into one priority ordered list.
//
// Rules above the chosen level are returned as Silent. A silent rule still
// claims the text it matches, without coloring it: later rules of the same
// layer may only paint that text in the same color. Without this a lower
// level would show wrong colors, for example the "down" in "administratively
// down" as a fault because the rule that knows better is hidden.
func (l *Library) Resolve(refs []Ref) []Rule {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	rules := []Rule{}
	seen := map[string]bool{}
	var add func(id string, layer, level, from int)
	add = func(id string, layer, level, from int) {
		if seen[id] {
			return
		}
		seen[id] = true
		s, err := l.get(id)
		if err != nil {
			return
		}
		for _, r := range c.apply(s).Rules {
			if r.Disabled {
				continue
			}
			r.Set, r.Layer = id, layer
			r.Level = min(max(r.Level, from, 1), MaxLevel)
			r.Silent = r.Level > level
			rules = append(rules, r)
		}
		for _, inc := range s.Include {
			add(inc.ID, layer, level, max(from, inc.From))
		}
	}
	for i, r := range refs {
		if r.Level == 0 {
			r.Level = DefaultLevel
		}
		add(r.ID, i, r.Level, 1)
	}
	return rules
}

// SaveRule changes a rule, or adds it when the set has none with its ID. New
// rules come first. It returns the ID.
func (l *Library) SaveRule(set string, r Rule) (string, error) {
	if !r.Literal {
		if _, err := rx.Compile(r.Pattern, r.MatchCase); err != nil {
			return "", err
		}
	}
	if r.Pattern == "" {
		return "", errors.New("the rule needs a pattern")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.validColor(r.Color) || !l.validColor(r.Background) {
		return "", errors.New("invalid color")
	}
	s, err := l.get(set)
	if err != nil {
		return "", err
	}
	r.Level = clampLevel(r.Level)
	r.Set, r.Layer, r.Silent, r.Overridden, r.Own = "", 0, false, false, false
	c := l.load()
	has := func(rules []Rule, id string) int {
		return slices.IndexFunc(rules, func(x Rule) bool { return x.ID == id })
	}
	i := has(s.Rules, r.ID)
	if r.ID == "" {
		base := slug(r.Name)
		if base == "" {
			base = "rule"
		}
		r.ID = base
		for n := 2; has(s.Rules, r.ID) >= 0 || has(c.Added[set], r.ID) >= 0; n++ {
			r.ID = fmt.Sprintf("%s-%d", base, n)
		}
		i = -1
	}
	if !s.Builtin {
		if i < 0 {
			s.Rules = append([]Rule{r}, s.Rules...)
		} else {
			s.Rules[i] = r
		}
		return r.ID, l.Profile.Write(filepath.Join(l.dir, set+".ini"), Format(s))
	}
	if i < 0 {
		if k := has(c.Added[set], r.ID); k >= 0 {
			c.Added[set][k] = r
		} else {
			c.Added[set] = append([]Rule{r}, c.Added[set]...)
		}
		return r.ID, l.store(c)
	}
	o := s.Rules[i]
	d := change{
		Name: diff(o.Name, r.Name), Pattern: diff(o.Pattern, r.Pattern), MatchCase: diff(o.MatchCase, r.MatchCase), Group: diff(o.Group, r.Group),
		Color: diff(o.Color, r.Color), Background: diff(o.Background, r.Background), Style: diff(o.Style, r.Style),
		Level: diff(clampLevel(o.Level), r.Level), Disabled: diff(o.Disabled, r.Disabled),
	}
	if c.Rules[set] == nil {
		c.Rules[set] = map[string]change{}
	}
	c.Rules[set][r.ID] = d
	if d == (change{}) {
		delete(c.Rules[set], r.ID)
	}
	return r.ID, l.store(c)
}

// DeleteRule removes a rule of the user. A built-in rule is restored instead.
func (l *Library) DeleteRule(set, rule string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	s, err := l.get(set)
	if err != nil {
		return err
	}
	is := func(r Rule) bool { return r.ID == rule }
	if !s.Builtin {
		s.Rules = slices.DeleteFunc(s.Rules, is)
		return l.Profile.Write(filepath.Join(l.dir, set+".ini"), Format(s))
	}
	c := l.load()
	c.Added[set] = slices.DeleteFunc(c.Added[set], is)
	delete(c.Rules[set], rule)
	return l.store(c)
}

// ResetSet drops all changes to a built-in set.
func (l *Library) ResetSet(set string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	delete(c.Rules, set)
	delete(c.Added, set)
	return l.store(c)
}

var hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func (l *Library) validColor(c string) bool {
	return c == "" || hexColor.MatchString(c) || slices.ContainsFunc(defaultPalette, func(p PaletteColor) bool { return p.Name == c })
}

// Palette returns the named colors with user changes applied.
func (l *Library) Palette() []PaletteColor {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	out := slices.Clone(defaultPalette)
	for i := range out {
		if v, ok := c.Palette[out[i].Name]; ok {
			out[i].Dark, out[i].Light, out[i].Changed = v.Dark, v.Light, true
		}
	}
	return out
}

// SetPalette changes a named color; empty values restore the default.
func (l *Library) SetPalette(name, dark, light string) error {
	i := slices.IndexFunc(defaultPalette, func(p PaletteColor) bool { return p.Name == name })
	if i < 0 {
		return fmt.Errorf("unknown color %q", name)
	}
	def := defaultPalette[i]
	if dark == "" {
		dark = def.Dark
	}
	if light == "" {
		light = def.Light
	}
	if !hexColor.MatchString(dark) || !hexColor.MatchString(light) {
		return errors.New("colors must look like #rrggbb")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	if dark == def.Dark && light == def.Light {
		delete(c.Palette, name)
	} else {
		c.Palette[name] = PaletteColor{Name: name, Dark: dark, Light: light}
	}
	return l.store(c)
}

// Save writes a user set and returns its ID. A set without an ID is new.
func (l *Library) Save(s Set) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if strings.TrimSpace(s.Name) == "" {
		return "", errors.New("the set needs a name")
	}
	if s.ID == "" {
		s.ID = l.freeID(slug(s.Name))
	}
	if l.builtin[s.ID] != nil {
		return "", errors.New("built-in sets cannot be edited, duplicate it first")
	}
	if !validID(s.ID) {
		return "", fmt.Errorf("invalid set name %q", s.ID)
	}
	return s.ID, l.Profile.Write(filepath.Join(l.dir, s.ID+".ini"), Format(&s))
}

func (l *Library) freeID(base string) string {
	if base == "" {
		base = "set"
	}
	id := base
	for n := 2; ; n++ {
		_, err := os.Stat(filepath.Join(l.dir, id+".ini"))
		if l.builtin[id] == nil && os.IsNotExist(err) {
			return id
		}
		id = fmt.Sprintf("%s-%d", base, n)
	}
}

// Duplicate copies a set, overrides included, into an editable user set.
func (l *Library) Duplicate(id, name string) (string, error) {
	l.mu.Lock()
	s, err := l.get(id)
	if err != nil {
		l.mu.Unlock()
		return "", err
	}
	c := l.load().apply(s)
	l.mu.Unlock()
	c.ID, c.Name, c.Builtin = "", name, false
	return l.Save(c)
}

// Delete removes a user set.
func (l *Library) Delete(id string) error {
	if l.builtin[id] != nil {
		return errors.New("built-in sets cannot be deleted")
	}
	if !validID(id) {
		return fmt.Errorf("invalid set name %q", id)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.load()
	if c.Rules[id] != nil {
		delete(c.Rules, id)
		l.store(c)
	}
	return os.Remove(filepath.Join(l.dir, id+".ini"))
}

// Import adds an .ini file in either supported format.
func (l *Library) Import(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	s, err := Parse(slug(base), data)
	if err != nil {
		return "", err
	}
	if s.Name == "" || s.Name == s.ID {
		s.Name = base
	}
	s.ID = ""
	return l.Save(*s)
}

// Export writes a set to path. The list format is understood by other
// terminal emulators but only carries patterns and colors.
func (l *Library) Export(id, path, format string) error {
	l.mu.Lock()
	s, err := l.get(id)
	if err != nil {
		l.mu.Unlock()
		return err
	}
	c := l.load().apply(s)
	l.mu.Unlock()
	if format != "list" {
		return disk.Write(path, Format(&c))
	}
	c.Rules = l.Resolve([]Ref{{id, MaxLevel}})
	return disk.Write(path, formatList(&c, l.Palette()))
}

// Detect picks the best matching set for a server version string and the first
// output of a session. It returns "" when nothing matches.
func (l *Library) Detect(version, output string) string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var sets []*Set
	for _, s := range l.builtin {
		sets = append(sets, s)
	}
	files, _ := disk.Glob(l.dir, "*.ini")
	for _, f := range files {
		if s, err := l.get(strings.TrimSuffix(filepath.Base(f), ".ini")); err == nil {
			sets = append(sets, s)
		}
	}
	// More specific sets include the generic ones, so try the longest chain first.
	depth := func(s *Set) int {
		n := 0
		for len(s.Include) > 0 && n < 10 {
			n++
			next, err := l.get(s.Include[0].ID)
			if err != nil {
				break
			}
			s = next
		}
		return n
	}
	sort.Slice(sets, func(i, j int) bool {
		if a, b := depth(sets[i]), depth(sets[j]); a != b {
			return a > b
		}
		return sets[i].ID < sets[j].ID
	})
	compile := func(pattern string) *regexp.Regexp {
		re, ok := l.detect[pattern]
		if !ok {
			re, _ = regexp.Compile(pattern)
			if l.detect == nil || len(l.detect) > 500 {
				l.detect = map[string]*regexp.Regexp{}
			}
			l.detect[pattern] = re
		}
		return re
	}
	match := func(pattern, text string) bool {
		if pattern == "" || text == "" {
			return false
		}
		// Go has no look-ahead; the few negative ones used here become a second test.
		if i := strings.Index(pattern, "(?!.*"); i >= 0 {
			end := strings.Index(pattern[i:], ")") + i
			if ex := compile("(?i)" + pattern[i+5:end]); ex == nil || ex.MatchString(text) {
				return false
			}
			pattern = pattern[:i] + pattern[end+1:]
		}
		re := compile("(?im)" + pattern)
		return re != nil && re.MatchString(text)
	}
	for _, s := range sets {
		if match(s.DetectOutput, output) {
			return s.ID
		}
	}
	for _, s := range sets {
		if match(s.Detect, version) {
			return s.ID
		}
	}
	return ""
}

// UserFile checks an imported set identifier using the same rules as Save.
func (l *Library) UserFile(id string) (string, error) {
	if !validID(id) || l.builtin[id] != nil || !filepath.IsLocal(id+".ini") {
		return "", errors.New("invalid or reserved highlighting set identifier")
	}
	return filepath.Join(l.dir, id+".ini"), nil
}
