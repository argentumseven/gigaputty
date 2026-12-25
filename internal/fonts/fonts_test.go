package fonts

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestInstalled(t *testing.T) {
	got := Monospaced()
	t.Logf("%q", got)
	out, err := exec.Command("fc-list", "--format", "%{family[0]}\n", ":spacing=100:lang=en:scalable=true:fontformat=TrueType").Output()
	if err != nil {
		return
	}
	for name := range strings.Lines(string(out)) {
		if name = strings.TrimSpace(name); name != "" && !slices.Contains(got, name) {
			t.Errorf("%s is missing", name)
		}
	}
}

// Whatever is in a file, nothing may break.
func TestDamaged(t *testing.T) {
	var font []byte
	for _, dir := range folders() {
		filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && font == nil && strings.HasSuffix(p, "Mono.ttf") {
				font, _ = os.ReadFile(p)
			}
			return nil
		})
	}
	if font == nil {
		t.Skip("no font to damage")
	}
	font = font[:min(len(font), 4000)]
	p := filepath.Join(t.TempDir(), "x.ttf")
	for i := range min(len(font), 700) {
		for _, v := range []byte{0, 0x7f, 0xff} {
			b := slices.Clone(font)
			b[i] = v
			os.WriteFile(p, b, 0o600)
			families(p)
		}
	}
	for i := range 300 {
		os.WriteFile(p, font[:i*len(font)/300], 0o600)
		families(p)
	}
}
