package history

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/argentumseven/gigaputty/internal/vault"
)

const (
	mostKept = 20000 // commands of one session
	mostIn   = 64    // blocks, before they are put together
)

// Keeper remembers the commands of one session after their output is gone, so
// that there is a history of a device that has none. Shells have a history of
// their own, so their commands are forgotten together with their output.
//
// All of it is encrypted, also in memory, with a key that only this Keeper has
// and that is wiped by Forget and Close. The zero value is ready to use.
type Keeper struct {
	box    *vault.Box // made when there is something to keep
	blocks []block    // the commands
	next   []byte     // what was known at the line from
	from   int        // the first line that has not been read
	closed bool
}

// block has some commands of one kind.
type block struct {
	data  []byte
	n     int
	last  int // the line of the last one
	shell bool
	saved bool // it is on disk as well
}

// record is a command with the line it was in.
type record struct {
	Row int `json:"row"`
	Typed
}

func (k *Keeper) seal(v any) []byte {
	if k.box == nil {
		k.box = vault.NewBox()
	}
	plain, err := json.Marshal(v)
	if err != nil {
		panic(err) // there is nothing in it that cannot be encoded
	}
	return k.box.Seal(plain)
}

func (k *Keeper) open(data []byte, v any) {
	if k.box == nil || data == nil {
		return
	}
	plain, err := k.box.Open(data)
	if err != nil {
		panic(err) // only this program had it
	}
	json.Unmarshal(plain, v)
	clear(plain)
}

func (k *Keeper) add(list []record, saved bool) {
	for _, shell := range []bool{false, true} {
		var some []record
		for _, r := range list {
			if r.Shell == shell {
				some = append(some, r)
			}
		}
		if n := len(some); n > 0 {
			k.blocks = append(k.blocks, block{data: k.seal(some), n: n, last: some[n-1].Row, shell: shell, saved: saved})
		}
	}
}

// From is the first line that Take wants to see.
func (k *Keeper) From() int { return max(k.from-1, 0) }

// Take reads the lines that came since the last time. base is the number of the
// first of these lines in the session, and spots are counted in the same way.
// oldest is the first line that is still in memory. The latest lines wait until
// more has come after them, unless end is set.
func (k *Keeper) Take(base int, lines []Line, spots []Spot, now string, cols, oldest int, end bool) {
	if k.closed {
		return
	}
	until := base + len(lines)
	if !end {
		until -= 5 // the answer to the last command
	}
	from := max(k.from, base)
	if until > from {
		var before, next state
		k.open(k.next, &before)
		k.open(k.next, &next)
		near := relative(spots, base)
		var found []record
		for _, e := range next.read(lines, near, now, cols, from-base, until-base) {
			found = append(found, record{e.at + base, protected(e)})
		}
		k.add(found, false)
		// What was typed in the lines that wait is counted when it is their turn.
		before.believe(lines, slices.DeleteFunc(near, func(s Spot) bool { return s.Line >= until-base }), "")
		next.Typed = before.Typed
		if len(near) == 0 && len(found) == 0 {
			next.Sent = 0 // it was for something else, such as a pager
		}
		k.next, k.from = k.seal(next), until
	}
	k.drop(oldest)
}

// Break is for the end of a connection. Whoever comes back is not in the middle
// of a configuration.
func (k *Keeper) Break() {
	if k.next != nil {
		var s state
		k.open(k.next, &s)
		s.Sent, s.Places, s.Open = 0, nil, nil
		k.next = k.seal(s)
	}
}

// All returns every command that is known, the oldest first. lines are all that
// are in memory, and base the number of the first one.
func (k *Keeper) All(base int, lines []Line, spots []Spot, now string, cols int) []Typed {
	if k.closed {
		return nil
	}
	k.drop(base)
	var list []record
	for _, b := range k.blocks {
		var some []record
		k.open(b.data, &some)
		for _, r := range some {
			if r.Row >= base || !r.Shell {
				list = append(list, r)
			}
		}
	}
	slices.SortStableFunc(list, func(a, b record) int { return cmp.Compare(a.Row, b.Row) })
	var s state
	k.open(k.next, &s)
	out := make([]Typed, 0, len(list))
	for _, r := range list {
		r.at = r.Row
		out = append(out, r.Typed)
	}
	for _, e := range s.read(lines, relative(spots, base), now, cols, min(max(k.from-base, 0), len(lines)), len(lines)) {
		e.at += base
		out = append(out, protected(e))
	}
	locate(out, lines, base)
	return out
}

// Unsaved returns the commands of devices that are not on disk yet, and the line
// of the last one.
func (k *Keeper) Unsaved() (list []Typed, last int) {
	for _, b := range k.blocks {
		if b.shell || b.saved {
			continue
		}
		var some []record
		k.open(b.data, &some)
		for _, r := range some {
			list = append(list, r.Typed)
		}
		last = b.last
	}
	return list, last
}

// Saved marks the commands up to a line as saved.
func (k *Keeper) Saved(last int) {
	for i, b := range k.blocks {
		if !b.shell && b.last <= last {
			k.blocks[i].saved = true
		}
	}
}

// Forget leaves out everything up to a line. Nothing of it can be read again.
func (k *Keeper) Forget(line int) {
	var s state
	k.open(k.next, &s)
	k.box.Close()
	k.box, k.blocks, k.next, k.from = nil, nil, nil, max(k.from, line)
	if !k.closed {
		// The names of devices, but not where one was in the configuration.
		k.next = k.seal(state{Real: s.Real, Typed: s.Typed, Names: s.Names})
	}
}

// Close forgets all for good.
func (k *Keeper) Close() {
	k.closed = true
	k.Forget(k.from)
}

// drop forgets the commands of shells whose output is gone, and the oldest when
// there are too many.
func (k *Keeper) drop(oldest int) {
	n := 0
	k.blocks = slices.DeleteFunc(k.blocks, func(b block) bool {
		gone := b.shell && b.last < oldest
		if !gone {
			n += b.n
		}
		return gone
	})
	for len(k.blocks) > 1 && n-k.blocks[0].n >= mostKept {
		n -= k.blocks[0].n
		k.blocks = slices.Delete(k.blocks, 0, 1)
	}
	if len(k.blocks) <= mostIn {
		return
	}
	blocks := k.blocks
	k.blocks = nil
	for _, saved := range []bool{true, false} {
		var list []record
		for _, b := range blocks {
			if b.saved == saved {
				var some []record
				k.open(b.data, &some)
				list = append(list, some...)
			}
		}
		slices.SortStableFunc(list, func(a, b record) int { return cmp.Compare(a.Row, b.Row) })
		// Not all in one, so that the oldest can go.
		for part := range slices.Chunk(list, mostKept/16) {
			k.add(part, saved)
		}
	}
}

func relative(spots []Spot, base int) []Spot {
	out := make([]Spot, 0, len(spots))
	for _, s := range spots {
		if s.Line >= base {
			out = append(out, Spot{s.Line - base, s.Col, s.Enters})
		}
	}
	return out
}
