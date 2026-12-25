//go:build !windows

package policy

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRead(t *testing.T) {
	me := uint32(os.Getuid())
	p := filepath.Join(t.TempDir(), "policy.json")
	if got, err := read(p, me); err != nil || got.Source != "" {
		t.Error(got, err)
	}
	for text, good := range map[string]bool{
		`{"off": ["python", "servers"], "pythonIndex": "https://a.example/simple"}`: true,
		`{"off": ["pyton"]}`: false, `{"of": ["python"]}`: false, `off: python`: false, `{}`: true,
	} {
		os.WriteFile(p, []byte(text), 0o644)
		if got, err := read(p, me); (err == nil) != good || got.Source != p {
			t.Errorf("%s: %+v, %v", text, got, err)
		}
	}
	os.WriteFile(p, []byte(`{"off": ["python"]}`), 0o644)
	if got, _ := read(p, me); got.Check("python") == nil || got.Check("servers") != nil {
		t.Error(got)
	}
	if _, err := read(p, me+1); err == nil {
		t.Error("the file of somebody else is taken")
	}
	os.Chmod(p, 0o666)
	if _, err := read(p, me); err == nil {
		t.Error("a file that everybody can change is taken")
	}
}
