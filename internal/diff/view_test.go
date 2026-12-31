package diff

import (
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func TestAlignWithExclusions(t *testing.T) {
	r := rand.New(rand.NewSource(34))
	for range 3000 {
		view := func() (View, []string) {
			v := View{Ignored: map[int]bool{}}
			var kept []string
			for i := 1; i <= 1+r.Intn(35); i++ {
				s := string(rune('a' + r.Intn(4)))
				v.Lines = append(v.Lines, s)
				if r.Intn(4) == 0 {
					continue
				}
				v.Numbers = append(v.Numbers, i)
				if r.Intn(3) == 0 {
					v.Ignored[i] = true
				} else {
					kept = append(kept, s)
				}
			}
			return v, kept
		}
		a, l := view()
		b, rhs := view()
		var left, right []int
		var active []Pair
		x, y := 0, 0
		for _, p := range Align(a, b, nil) {
			if p.A != 0 {
				left = append(left, p.A)
			}
			if p.B != 0 {
				right = append(right, p.B)
			}
			if a.Ignored[p.A] || b.Ignored[p.B] {
				if !p.Same || p.A != 0 && !a.Ignored[p.A] || p.B != 0 && !b.Ignored[p.B] {
					t.Fatalf("mixed row %+v", p)
				}
				continue
			}
			if p.A != 0 {
				x++
				p.A = x
			}
			if p.B != 0 {
				y++
				p.B = y
			}
			active = append(active, p)
		}
		if !slices.Equal(left, a.Numbers) || !slices.Equal(right, b.Numbers) || !slices.Equal(active, Compare(l, rhs, nil)) {
			t.Fatalf("lost line or changed alignment %+v %+v", a, b)
		}
	}
}

func TestSectionsAndMetadata(t *testing.T) {
	cases := []struct {
		body, key string
		want      []int
	}{
		{"!\ninterface Gi1\n switchport\n!\ninterface Gi2\n shutdown", "interface Gi1", []int{2, 3}},
		{"set protocols bgp group CORE neighbor 1\nset system host-name X\nset protocols bgp group CORE import Y", "protocols bgp group CORE", []int{1, 3}},
		{"[server]\nport=0\n[server2]\nport=1", "[server2]", []int{3, 4}},
	}
	for _, c := range cases {
		if got := Sections(strings.Split(c.body, "\n"))[c.key]; !slices.Equal(got, c.want) {
			t.Fatal(c.key, got)
		}
	}
	for _, c := range [][2]string{{"Current configuration : 3000 bytes", "Current configuration : 100 bytes"}, {"! Last configuration change at 08:04:03 UTC Fri Jan 1 2027 by admin", "! Last configuration change at 09:06:08 UTC Wed Jan 6 2027 by admin"}, {"## Last commit: 2027-01-06 09:01:30 UTC by root", "## Last commit: 2026-12-02 03:48:02 UTC by root"}} {
		if MetadataKey(c[0]) != MetadataKey(c[1]) || MetadataKey(c[0]) == MetadataKey(c[1]+" other") {
			t.Fatal(c, MetadataKey(c[0]), MetadataKey(c[1]))
		}
	}
}
