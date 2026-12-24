package rx

import (
	"encoding/json"
	"os"
	"testing"
)

// The ready-made pieces of the pattern editor have to mean the same here as
// in the window.
func TestKnownPieces(t *testing.T) {
	raw, err := os.ReadFile("known.json")
	if err != nil {
		t.Fatal(err)
	}
	var list []struct {
		ID, Src string
		Yes, No []string
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
		t.Fatal(err)
	}
	for _, k := range list {
		re, err := Compile("^(?:"+k.Src+")$", true)
		if err != nil {
			t.Fatal(k.ID, err)
		}
		for i, s := range append(append([]string{}, k.Yes...), k.No...) {
			if ok := re.Match(s); ok != (i < len(k.Yes)) {
				t.Errorf("%s: %q gives %v", k.ID, s, ok)
			}
		}
	}
}
