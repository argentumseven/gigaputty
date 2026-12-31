// Package diff compares two texts line by line, and changed lines word by word.
package diff

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Pair is a line on both sides, or on one: numbers count from 1, 0 is none.
type Pair struct {
	A, B int
	Same bool
}

// Piece is a part of a line. Changed says that the other line does not have it.
type Piece struct {
	Text    string
	Changed bool
}

// common finds what both sides have by the way of Myers. It gives up beyond a
// number of differences.
func common(a, b []int, limit int) [][2]int {
	n, m := len(a), len(b)
	most := min(n+m, limit)
	mid := most + 1
	v := make([]int32, 2*most+3)
	var trail [][]int32
	for d := 0; d <= most; d++ {
		trail = append(trail, slices.Clone(v[mid-d-1:mid+d+2]))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || k != d && v[mid+k-1] < v[mid+k+1] {
				x = int(v[mid+k+1])
			} else {
				x = int(v[mid+k-1]) + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x, y = x+1, y+1
			}
			v[mid+k] = int32(x)
			if x < n || y < m {
				continue
			}
			var out [][2]int
			for e := d; e >= 0; e-- {
				w := trail[e]
				at := func(q int) int { return int(w[q+e+1]) }
				q := x - y
				from := q - 1
				if q == -e || q != e && at(q-1) < at(q+1) {
					from = q + 1
				}
				px, py := 0, 0
				if e > 0 {
					px = at(from)
					py = px - from
				}
				for x > px && y > py && x > 0 && y > 0 && a[x-1] == b[y-1] {
					x, y = x-1, y-1
					out = append(out, [2]int{x, y})
				}
				if e > 0 {
					x, y = px, py
				}
			}
			slices.Reverse(out)
			return out
		}
	}
	return nil
}

// anchors are lines that are there once on each side, in an order that both
// have. They hold large texts together.
func anchors(a, b []int) [][2]int {
	type seen struct{ na, nb, a, b int }
	count := map[int]*seen{}
	for i, x := range a {
		c := count[x]
		if c == nil {
			c = &seen{}
			count[x] = c
		}
		c.na++
		c.a = i
	}
	for i, x := range b {
		if c := count[x]; c != nil {
			c.nb++
			c.b = i
		}
	}
	var both []*seen
	for _, c := range count {
		if c.na == 1 && c.nb == 1 {
			both = append(both, c)
		}
	}
	slices.SortFunc(both, func(x, y *seen) int { return x.a - y.a })
	var tops []int
	back := make([]int, len(both))
	for i, c := range both {
		lo := sort.Search(len(tops), func(k int) bool { return both[tops[k]].b >= c.b })
		back[i] = -1
		if lo > 0 {
			back[i] = tops[lo-1]
		}
		if lo == len(tops) {
			tops = append(tops, i)
		} else {
			tops[lo] = i
		}
	}
	var out [][2]int
	if len(tops) > 0 {
		for i := tops[len(tops)-1]; i >= 0; i = back[i] {
			out = append(out, [2]int{both[i].a, both[i].b})
		}
	}
	slices.Reverse(out)
	return out
}

func match(a, b []string, limit int) [][2]int {
	ids := map[string]int{}
	number := func(list []string) []int {
		out := make([]int, len(list))
		for i, s := range list {
			n, ok := ids[s]
			if !ok {
				n = len(ids)
				ids[s] = n
			}
			out[i] = n
		}
		return out
	}
	x, y := number(a), number(b)
	var out [][2]int
	var part func(a0, a1, b0, b1 int)
	part = func(a0, a1, b0, b1 int) {
		for a0 < a1 && b0 < b1 && x[a0] == y[b0] {
			out = append(out, [2]int{a0, b0})
			a0, b0 = a0+1, b0+1
		}
		tail := 0
		for a0 < a1 && b0 < b1 && x[a1-1] == y[b1-1] {
			a1, b1, tail = a1-1, b1-1, tail+1
		}
		if a0 < a1 && b0 < b1 {
			if hold := anchors(x[a0:a1], y[b0:b1]); len(hold) > 0 {
				i, j := a0, b0
				for _, h := range hold {
					part(i, a0+h[0], j, b0+h[1])
					out = append(out, [2]int{a0 + h[0], b0 + h[1]})
					i, j = a0+h[0]+1, b0+h[1]+1
				}
				part(i, a1, j, b1)
			} else {
				for _, h := range common(x[a0:a1], y[b0:b1], limit) {
					out = append(out, [2]int{a0 + h[0], b0 + h[1]})
				}
			}
		}
		for i := range tail {
			out = append(out, [2]int{a1 + i, b1 + i})
		}
	}
	part(0, len(x), 0, len(y))
	return out
}

// beside puts changed lines next to each other when they are about the same
// thing: they begin with the same word.
func beside(a, b []string, a0, a1, b0, b1 int, out []Pair) []Pair {
	first := func(s string) string {
		s = strings.TrimSpace(s)
		if i := strings.IndexAny(s, " \t"); i > 0 {
			return s[:i]
		}
		return s
	}
	var twins [][2]int
	where := map[string][]int{}
	for k := b0; k < b1; k++ {
		if w := first(b[k]); w != "" {
			where[w] = append(where[w], k)
		}
	}
	j := b0
	for i := a0; i < a1; i++ {
		w := first(a[i])
		l := where[w]
		for len(l) > 0 && l[0] < j {
			l = l[1:]
		}
		if len(l) > 0 {
			twins = append(twins, [2]int{i, l[0]})
			j = l[0] + 1
			l = l[1:]
		}
		where[w] = l
	}
	// With no common leading words, pair replacements in order. Keep
	// any extra lines on their original side, including unequal excerpts.
	if len(twins) == 0 {
		for i := range min(a1-a0, b1-b0) {
			twins = append(twins, [2]int{a0 + i, b0 + i})
		}
	}
	i, k := a0, b0
	for _, t := range append(twins, [2]int{a1, b1}) {
		for ; i < t[0]; i++ {
			out = append(out, Pair{A: i + 1})
		}
		for ; k < t[1]; k++ {
			out = append(out, Pair{B: k + 1})
		}
		if t[0] < a1 {
			i, k = i+1, k+1
			out = append(out, Pair{A: i, B: k})
		}
	}
	return out
}

// Compare compares lines. Lines with the same key are the same.
func Compare(a, b []string, key func(string) string) []Pair {
	x, y := a, b
	if key != nil {
		x, y = make([]string, len(a)), make([]string, len(b))
		for i, s := range a {
			x[i] = key(s)
		}
		for i, s := range b {
			y[i] = key(s)
		}
	}
	var out []Pair
	i, j := 0, 0
	for _, m := range append(match(x, y, 1500), [2]int{len(a), len(b)}) {
		out = beside(a, b, i, m[0], j, m[1], out)
		if m[0] < len(a) && m[1] < len(b) {
			out = append(out, Pair{A: m[0] + 1, B: m[1] + 1, Same: true})
		}
		i, j = m[0]+1, m[1]+1
	}
	return out
}

var word = regexp.MustCompile(`[\w./:-]+|\s+|[^\w\s]`)

// Pieces are the parts of two lines.
func Pieces(a, b string) (left, right []Piece) {
	x, y := word.FindAllString(a, -1), word.FindAllString(b, -1)
	inA, inB := map[int]bool{}, map[int]bool{}
	for _, m := range match(x, y, 200) {
		inA[m[0]], inB[m[1]] = true, true
	}
	side := func(list []string, same map[int]bool) (out []Piece) {
		for i, w := range list {
			if n := len(out); n > 0 && out[n-1].Changed != same[i] {
				out[n-1].Text += w
			} else {
				out = append(out, Piece{w, !same[i]})
			}
		}
		return out
	}
	return side(x, inA), side(y, inB)
}

var gaps = regexp.MustCompile(`\s+`)

// Key says what counts in a line: all but what a pattern matches, and how it
// is spaced.
func Key(spaces bool, pattern string) (func(string) string, error) {
	var re *regexp.Regexp
	if pattern != "" {
		var err error
		if re, err = regexp.Compile(pattern); err != nil {
			return nil, err
		}
	}
	return func(s string) string {
		if re != nil {
			s = re.ReplaceAllLiteralString(s, "")
		}
		if spaces {
			s = gaps.ReplaceAllLiteralString(strings.TrimSpace(s), " ")
		}
		return s
	}, nil
}

// Lines are those of a text, without what only a terminal needs.
func Lines(text string) []string {
	text = strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	out := strings.Split(text, "\n")
	for i := range out {
		out[i] = strings.TrimRight(out[i], " \t")
	}
	return out
}

// Report is the differences as text, to paste somewhere.
func Report(a, b []string, list []Pair, left, right string) string {
	var s strings.Builder
	fmt.Fprintf(&s, "--- %s\n+++ %s\n", left, right)
	number := func(n int) string {
		if n == 0 {
			return "-"
		}
		return fmt.Sprint(n)
	}
	gap := true
	for _, p := range list {
		if p.Same {
			gap = true
			continue
		}
		if gap {
			fmt.Fprintf(&s, "@@ line %s / %s @@\n", number(p.A), number(p.B))
		}
		gap = false
		if p.A > 0 {
			s.WriteString("- " + a[p.A-1] + "\n")
		}
		if p.B > 0 {
			s.WriteString("+ " + b[p.B-1] + "\n")
		}
	}
	return s.String()
}
