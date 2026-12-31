package desktop

import (
	"errors"
	"fmt"
	"slices"
)

// Blocks belong to the immutable snapshot. Never interpret a line printed by
// the remote host as a command boundary or as a command to send on refresh.
type commandBlock struct {
	command string
	first   int // one-based line in the document, including any heading
	lines   []string
}

func (s source) commandAt(line int) int {
	if s.document == nil || line <= 0 || line > len(s.lines) {
		return 0
	}
	for i := len(s.blocks) - 1; i >= 0; i-- {
		if line >= s.blocks[i].first {
			return i + 1
		}
	}
	return 0
}

func (s source) commandCount() int {
	if s.document == nil {
		return 0
	}
	return len(s.blocks)
}

// Reassemble the display from immutable replies. A selected step is one-based,
// zero captures all commands. Check the combined limits after a partial refresh.
func commandSource(old source, name string, commands, replies []string, step int, numbered bool) (source, error) {
	invalid := errors.New("capture does not match the reviewed commands")
	if len(commands) == 0 || len(commands) != len(replies) {
		return source{}, invalid
	}
	blocks := make([]commandBlock, len(commands))
	if step != 0 {
		if step < 1 || step > old.commandCount() || len(commands) != 1 || old.blocks[step-1].command != commands[0] {
			return source{}, invalid
		}
		blocks = slices.Clone(old.blocks)
	}
	s := source{document: &document{blocks: blocks}}
	for i, reply := range replies {
		part, err := newSource(name, reply)
		if err != nil {
			return source{}, err
		}
		s.name = part.name
		at := i
		if step > 0 {
			at = step - 1
		}
		blocks[at] = commandBlock{command: commands[i], lines: part.lines}
	}
	for i := range blocks {
		blocks[i].first = len(s.lines) + 1
		if numbered {
			s.lines = append(s.lines, fmt.Sprintf("----- Command %d -----", i+1))
		}
		s.lines = append(s.lines, blocks[i].lines...)
		if len(s.lines) > maxCompareLines {
			return source{}, errors.New("combined output exceeds 100,000 lines")
		}
	}
	for _, line := range s.lines {
		s.bytes += len(line) + 1
		if s.bytes > maxCompareBytes {
			return source{}, errors.New("combined output exceeds 8 MiB")
		}
	}
	return s, nil
}

// Keep marks with their original text as earlier blocks grow or shrink.
// Never hide new output just because it inherited an ignored line number.
func (v *compareState) refreshSide(i int, next source) {
	old := v.sides[i]
	for j, block := range old.blocks {
		replacement := next.blocks[j]
		same := slices.Equal(block.lines, replacement.lines)
		delta := replacement.first - block.first
		end := len(old.lines) + 1
		if j+1 < len(old.blocks) {
			end = old.blocks[j+1].first
		}
		if same && len(old.ignored) > 0 {
			for n := block.first; n < end; n++ {
				if old.ignored[n] {
					if next.ignored == nil {
						next.ignored = make(map[int]bool)
					}
					next.ignored[n+delta] = true
				}
			}
		}
	}
	if v.span[1] > 0 && v.span[0] == i {
		a, b := old.commandAt(v.span[1]), old.commandAt(v.span[2])
		if a > 0 && a == b && slices.Equal(old.blocks[a-1].lines, next.blocks[a-1].lines) {
			delta := next.blocks[a-1].first - old.blocks[a-1].first
			v.span[1] += delta
			v.span[2] += delta
		} else {
			v.span = [3]int{}
		}
	}
	v.sides[i] = next
}
