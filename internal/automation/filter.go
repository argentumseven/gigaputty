package automation

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Host is something that an inventory knows and a session can connect to.
type Host struct {
	ID    string              `json:"id"`
	Name  string              `json:"name"`
	Addr  map[string]string   `json:"addr"`  // "" = the usual one, public, private, name …
	Attrs map[string][]string `json:"attrs"` // what filters look at
	Tags  []string            `json:"tags"`
	Notes string              `json:"notes"`

	Below string `json:"below,omitempty"` // folder inside of the one that it goes into
}

func (h *Host) attr(key string, values ...string) {
	for _, v := range values {
		if v != "" && !slices.Contains(h.Attrs[key], v) {
			h.Attrs[key] = append(h.Attrs[key], v)
		}
	}
}

// Inventory finds hosts. want tells which of them are needed, so that costly
// details of the others can be left out.
type Inventory interface {
	Hosts(ctx context.Context, want func(*Host) bool) ([]Host, error)
	// Check tells in a few words what it is connected to.
	Check(ctx context.Context) (string, error)
}

// Condition is one part of a filter.
type Condition struct {
	Key   string `json:"key"`
	Op    string `json:"op"` // = != ~ !~
	Value string `json:"value"`
}

// Filter is a list of conditions that all have to hold, written as
// role=access-switch, site!=lab, name~core. Several values may be separated by |.
type Filter []Condition

// ParseFilter reads the text form. An empty filter fits everything.
func ParseFilter(text string) (Filter, error) {
	var f Filter
	for part := range strings.SplitSeq(text, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		i := strings.IndexAny(part, "=!~")
		if i <= 0 {
			return nil, fmt.Errorf("%q is no condition: write for example role=access-switch, site!=lab or name~core", part)
		}
		op := part[i : i+1]
		if op == "!" {
			if i+1 >= len(part) || part[i+1] != '=' && part[i+1] != '~' {
				return nil, fmt.Errorf("%q: after ! comes = or ~", part)
			}
			op = part[i : i+2]
		}
		c := Condition{strings.ToLower(strings.TrimSpace(part[:i])), op, strings.TrimSpace(part[i+len(op):])}
		if c.Value == "" {
			return nil, fmt.Errorf("%q: the value is missing", part)
		}
		f = append(f, c)
	}
	return f, nil
}

// Match tells whether a host fits. An attribute that the host does not have
// fits only the negative conditions.
func (f Filter) Match(h *Host) bool {
	for _, c := range f {
		found := false
		for want := range strings.SplitSeq(c.Value, "|") {
			want = strings.ToLower(strings.TrimSpace(want))
			found = found || slices.ContainsFunc(h.Attrs[c.Key], func(have string) bool {
				have = strings.ToLower(have)
				if strings.HasSuffix(c.Op, "~") {
					return strings.Contains(have, want)
				}
				return have == want
			})
		}
		if found == strings.HasPrefix(c.Op, "!") {
			return false
		}
	}
	return true
}

var errNoToken = errors.New("no token or password is stored for this connection")
