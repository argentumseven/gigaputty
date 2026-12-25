package keywords

import (
	"os"
	"testing"
)

// What was changed by hand, with a mistake, is not written over.
func TestMistake(t *testing.T) {
	l, err := NewLibrary(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const text = `{"palette": oops}`
	if err := os.WriteFile(l.cfg, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	name := l.Palette()[0].Name
	if err := l.SetPalette(name, "#112233", "#112233"); err == nil {
		t.Error("written over")
	}
	if data, _ := os.ReadFile(l.cfg); string(data) != text {
		t.Errorf("%s", data)
	}
	os.Remove(l.cfg)
	if err := l.SetPalette(name, "#112233", "#112233"); err != nil {
		t.Error(err)
	}
}
