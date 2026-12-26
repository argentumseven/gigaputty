package desktop

import (
	"strings"
	"unicode/utf8"
)

// console shows lines of output in the terminal font. Long ones are broken, and
// it stays at the end while more comes, unless one has scrolled away from it.
func (c canvas) console(k *keep, name string, x, y, w, h int, lines []string, col func(string) ink) {
	const line, pad = 17, 12
	tw, _ := c.measure(strings.Repeat("0", 100), 12, true, 0)
	cols := max(10, (w-2*pad-8)*100/max(1, tw))
	s := k.scroll(name)
	follow := s.total == 0 || s.atEnd()
	if len(s.heights) != len(lines)+1 {
		s.heights = make([]int, len(lines)+1)
	}
	total := 0
	for i := range lines {
		s.heights[i] = max(1, (utf8.RuneCountInString(lines[i])+cols-1)/cols) * line
		total += c.p(s.heights[i])
	}
	s.heights[len(lines)] = 10
	if total += c.p(10); follow || s.total > total {
		s.view = c.p(h)
		s.total = total
		s.off = float32(max(0, total-s.view))
	}
	c.list(s, x, y, w, h, len(lines)+1, func(c canvas, i int) int {
		if i == len(lines) {
			return 10
		}
		fg := c.fg
		if col != nil {
			fg = col(lines[i])
		}
		r := []rune(lines[i])
		for row := 0; len(r) > 0; row++ {
			n := min(cols, len(r))
			c.mono(pad, row*line, w-pad, line, fg, string(r[:n]))
			r = r[n:]
		}
		return s.heights[i]
	})
}

// addLines puts text at the end of a list of lines that is kept short.
func addLines(list []string, text string, most int) []string {
	text, _, _ = cleanText(text)
	for l := range strings.SplitSeq(strings.TrimSuffix(text, "\n"), "\n") {
		list = append(list, expand(l))
	}
	if n := len(list) - most; n > 0 {
		list = list[n:]
	}
	return list
}
