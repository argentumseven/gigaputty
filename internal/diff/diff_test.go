package diff

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
)

func changed(list []Pair) string {
	var out []string
	for _, p := range list {
		if !p.Same {
			out = append(out, fmt.Sprintf("%d/%d", p.A, p.B))
		}
	}
	return strings.Join(out, " ")
}

// sound: each line is there once and in order, and what is called the same is.
func sound(t *testing.T, a, b []string, list []Pair) {
	t.Helper()
	i, j := 0, 0
	for _, p := range list {
		if p.A > 0 {
			if i++; p.A != i {
				t.Fatalf("left line %d comes at %d", p.A, i)
			}
		}
		if p.B > 0 {
			if j++; p.B != j {
				t.Fatalf("right line %d comes at %d", p.B, j)
			}
		}
		if p.Same && a[p.A-1] != b[p.B-1] {
			t.Fatalf("%q and %q are not the same", a[p.A-1], b[p.B-1])
		}
	}
	if i != len(a) || j != len(b) {
		t.Fatalf("%d of %d and %d of %d lines", i, len(a), j, len(b))
	}
}

func TestCompare(t *testing.T) {
	for _, c := range []struct{ a, b, want string }{
		{"a b c", "a b c", ""}, {"", "", ""},
		{"", "a b", "0/1 0/2"}, {"a b", "", "1/0 2/0"},
		{"a b c d", "a c d", "2/0"}, {"a c d", "a b c d", "0/2"},
	} {
		a, b := strings.Fields(c.a), strings.Fields(c.b)
		if got := changed(Compare(a, b, nil)); got != c.want {
			t.Errorf("%q and %q: %s, not %s", c.a, c.b, got, c.want)
		}
	}
	if got := changed(Compare([]string{"x", "Gi1/0/3 up up", "y"}, []string{"x", "Gi1/0/3 down down", "y"}, nil)); got != "2/2" {
		t.Error(got)
	}
	// The one that changed stands beside itself, not beside the new one.
	if got := changed(Compare([]string{"x", "Gi3 up", "y"}, []string{"x", "Gi2 up", "Gi3 down", "y"}, nil)); got != "0/2 2/3" {
		t.Error(got)
	}
	key, err := Key(true, "uptime is .*")
	if err != nil {
		t.Fatal(err)
	}
	if got := changed(Compare([]string{"sw uptime is 3 days", "a  b"}, []string{"sw uptime is 4 days", "a b"}, key)); got != "" {
		t.Error(got)
	}
	if _, err := Key(false, "("); err == nil {
		t.Error("( is a pattern")
	}
}

func TestRandom(t *testing.T) {
	r := rand.New(rand.NewSource(7))
	for range 5000 {
		kinds := 2 + r.Intn(12)
		side := func() (out []string) {
			for range r.Intn(14) {
				out = append(out, fmt.Sprint("l", r.Intn(kinds)))
			}
			return out
		}
		a, b := side(), side()
		if r.Intn(2) == 0 {
			b = nil
			for _, x := range a {
				if r.Intn(4) > 0 {
					b = append(b, x)
				}
				if r.Intn(5) == 0 {
					b = append(b, fmt.Sprint("n", r.Intn(3)))
				}
			}
		}
		sound(t, a, b, Compare(a, b, nil))
	}
}

func TestLarge(t *testing.T) {
	var a, b, c, d []string
	for i := range 30000 {
		s := fmt.Sprintf("interface %d %d", i, i%7)
		a = append(a, s)
		if i%100 == 0 {
			s += " changed"
		}
		if i%1000 != 5 {
			b = append(b, s)
		}
	}
	for i := range 8000 {
		c, d = append(c, fmt.Sprint("a", i%40)), append(d, fmt.Sprint("b", i%40))
	}
	start := time.Now()
	list := Compare(a, b, nil)
	sound(t, c, d, Compare(c, d, nil))
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("it took %v", took)
	}
	if n := len(strings.Fields(changed(list))); n != 330 {
		t.Errorf("%d differences", n)
	}
	sound(t, a, b, list)
}

func TestText(t *testing.T) {
	_, right := Pieces("Gi1/0/3 up up", "Gi1/0/3 down down")
	if want := []Piece{{"Gi1/0/3 ", false}, {"down", true}, {" ", false}, {"down", true}}; !reflect.DeepEqual(right, want) {
		t.Errorf("%+v", right)
	}
	a, b := Lines("x\r\nold  \ny\n\n"), Lines("x\nnew\ny")
	if got, want := Report(a, b, Compare(a, b, nil), "before", "after"), "--- before\n+++ after\n@@ line 2 / 2 @@\n- old\n+ new\n"; got != want {
		t.Errorf("%q", got)
	}
	if Lines("") != nil {
		t.Error("nothing has no lines")
	}
}
