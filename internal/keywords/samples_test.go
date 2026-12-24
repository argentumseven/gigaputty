package keywords

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dlclark/regexp2/v2"
)

// Every file in testdata lists terminal lines with the colour expected for
// parts of them; null means "neither good nor bad". Each rule of the set has to
// win somewhere.
func TestSampleColours(t *testing.T) {
	files, _ := filepath.Glob("testdata/*.json")
	if len(files) == 0 {
		t.Fatal("no samples")
	}
	l := newLib(t)
	for _, f := range files {
		id := strings.TrimSuffix(filepath.Base(f), ".json")
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var lines [][2]json.RawMessage
		if err := json.Unmarshal(raw, &lines); err != nil {
			t.Fatal(f, err)
		}
		rules := l.Resolve([]Ref{{id, 5}})
		res := make([]*regexp2.Regexp, len(rules))
		for i, r := range rules {
			opt := regexp2.IgnoreCase
			if r.MatchCase {
				opt = regexp2.None
			}
			res[i] = regexp2.MustCompile(r.Pattern, opt)
		}
		won := map[string]bool{}
		for _, l := range lines {
			var text string
			var want map[string]*string
			if json.Unmarshal(l[0], &text) != nil || json.Unmarshal(l[1], &want) != nil {
				t.Fatalf("%s: bad entry %s", f, l[0])
			}
			owner := make([]int, len(text))
			for i, re := range res {
				for m, _ := re.FindStringMatch(text); m != nil; m, _ = re.FindNextMatch(m) {
					from, n := m.GroupByNumber(rules[i].Group).ByteRange()
					for p := from; p < from+n; p++ {
						if owner[p] == 0 {
							owner[p] = i + 1
							won[rules[i].ID] = won[rules[i].ID] || rules[i].Set == id
						}
					}
				}
			}
			for part, color := range want {
				at := strings.Index(text, part)
				if at < 0 {
					t.Errorf("%q is not in %q", part, text)
					continue
				}
				for p := at; p < at+len(part); p++ {
					got := ""
					if owner[p] > 0 {
						got = rules[owner[p]-1].Color
					}
					if color != nil && got != *color || color == nil && (got == "bad" || got == "good") && part[0] != ' ' {
						t.Errorf("%s: %q is %q in %q", id, part, got, text)
						break
					}
				}
			}
		}
		for _, r := range rules {
			if r.Set == id && !won[r.ID] {
				t.Errorf("%s: no sample for rule %s", id, r.ID)
			}
		}
	}
}
