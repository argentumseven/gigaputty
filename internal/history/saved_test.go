package history

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaved(t *testing.T) {
	s := Saved{t.TempDir()}
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseKey(key.String())
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	list := func(n int) []Typed {
		return []Typed{{Command: fmt.Sprintf("show vlan id %d", n), Host: "sw-01", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true, At: int64(n)}}
	}
	must(s.Add(key.Public(), nil, "abc", Visit{"t1", list(1)}))
	must(s.Add(key.Public(), nil, "abc", Visit{"t2", list(2)}))
	must(s.Add(key.Public(), nil, "abc", Visit{"t1", list(3)}))
	visits, damaged, err := s.Read(again, "abc")
	if err != nil || damaged != 0 || len(visits) != 2 || len(visits[0].List) != 2 || visits[0].List[1].At != 3 || !visits[0].List[0].Known || visits[0].List[0].Path[0] != "interface Gi1/0/3" {
		t.Fatal(visits, damaged, err)
	}
	path := filepath.Join(s.Dir, "abc.sealed")
	data, _ := os.ReadFile(path)
	raw := ""
	for _, l := range strings.Fields(string(data)) {
		b, _ := base64.StdEncoding.DecodeString(l)
		raw += string(b)
	}
	for _, x := range []string{"show vlan", "interface", "Gi1/0", "command"} {
		if strings.Contains(string(data)+raw, x) {
			t.Errorf("%s can be read", x)
		}
	}
	if st, _ := os.Stat(path); st.Mode().Perm()&0o077 != 0 && os.PathSeparator == '/' {
		t.Error(st.Mode())
	}
	// Another key, another session, and one changed character.
	other, _ := NewKey()
	if visits, damaged, _ := s.Read(other, "abc"); len(visits) != 0 || damaged != 3 {
		t.Error("another key opens it", visits, damaged)
	}
	must(os.WriteFile(filepath.Join(s.Dir, "xyz.sealed"), data, 0o600))
	if visits, damaged, _ := s.Read(key, "xyz"); len(visits) != 0 || damaged != 3 {
		t.Error("it can be moved to another session", visits, damaged)
	}
	first, _, _ := strings.Cut(string(data), "\n")
	for _, at := range []int{0, len(first) / 2, len(first) - 8} {
		b := []byte(first)
		b[at] ^= 1
		must(os.WriteFile(path, append(b, "\nhalf a li"...), 0o600)) // and the rest of a crash
		if visits, damaged, _ := s.Read(key, "abc"); len(visits) != 0 || damaged == 0 {
			t.Error("a change was not seen", at, visits, damaged)
		}
	}
	// It goes on behind a damaged part.
	must(s.Add(key.Public(), nil, "abc", Visit{"t3", list(4)}))
	if visits, damaged, _ := s.Read(key, "abc"); len(visits) != 1 || visits[0].List[0].At != 4 || damaged == 0 {
		t.Error(visits, damaged)
	}
	must(s.Delete("abc"))
	if s.Has("abc") {
		t.Error("still there")
	}
	must(s.Delete("abc"))
	for _, bad := range []string{"", "../x", "a/b", `a\b`, "a.b"} {
		if s.Add(key.Public(), nil, bad, Visit{}) == nil {
			t.Errorf("%q", bad)
		}
	}
}

func TestSavedLimits(t *testing.T) {
	s := Saved{t.TempDir()}
	key, _ := NewKey()
	lines := func() int {
		data, _ := os.ReadFile(filepath.Join(s.Dir, "abc.sealed"))
		return len(strings.Fields(string(data)))
	}
	for i := range manyPart + 5 {
		if err := s.Add(key.Public(), nil, "abc", Visit{"t", []Typed{{Command: "x", At: int64(i)}}}); err != nil {
			t.Fatal(err)
		}
	}
	if n := lines(); n != manyPart+5 {
		t.Fatal(n)
	}
	// With the key they are put together, and nothing is lost.
	if err := s.Add(key.Public(), key, "abc", Visit{"t", []Typed{{Command: "x", At: 99}}}); err != nil {
		t.Fatal(err)
	}
	visits, _, _ := s.Read(key, "abc")
	if lines() != 1 || len(visits) != 1 || len(visits[0].List) != manyPart+6 || visits[0].List[manyPart+5].At != 99 {
		t.Fatal(lines(), visits)
	}
	// Without it the oldest parts go when the file is too large.
	big := make([]Typed, 9000)
	for i := range big {
		big[i] = Typed{Command: "show ip interface brief", Level: "config", Path: []string{"interface Gi1/0/3"}, Known: true}
	}
	for i := range 6 {
		big[len(big)-1].At = int64(1000 + i)
		if err := s.Add(key.Public(), nil, "abc", Visit{"b", big}); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := os.Stat(filepath.Join(s.Dir, "abc.sealed"))
	visits, damaged, _ := s.Read(key, "abc")
	if st.Size() > biggest || damaged != 0 || len(visits) != 1 || visits[0].List[len(visits[0].List)-1].At != 1005 {
		t.Fatal(st.Size(), damaged, len(visits))
	}
}

func TestPortableHistory(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	orig, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	before := Saved{filepath.Join(from, "commands")}
	if err := before.Add(orig.Public(), nil, "session1", Visit{"test", []Typed{{Command: "show interfaces terse"}}}); err != nil {
		t.Fatal(err)
	}
	src, err := os.OpenRoot(from)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dst, err := os.OpenRoot(to)
	if err != nil {
		t.Fatal(err)
	}
	defer dst.Close()
	value, err := Transfer(src, dst, orig.String())
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := ParseKey(value)
	if err != nil {
		t.Fatal(err)
	}
	after := Saved{filepath.Join(to, "commands")}
	got, bad, err := after.Read(fresh, "session1")
	if err != nil || bad != 0 || len(got) != 1 || len(got[0].List) != 1 || got[0].List[0].Command != "show interfaces terse" {
		t.Fatal("missing history", err)
	}
	if _, bad, err := after.Read(orig, "session1"); err != nil || bad != 1 {
		t.Fatal("history opened with old key")
	}
}
