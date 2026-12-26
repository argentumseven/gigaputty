package desktop

import (
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/history"
)

// Searching and grouping of commands. Nothing here is kept anywhere.

// given is a command, with the number of the earlier session it is from,
// counted from 1.
type given struct {
	history.Typed
	visit int
}

func givens(list []history.Typed, visit int) []given {
	out := make([]given, len(list))
	for i, e := range list {
		out[i] = given{e, visit}
	}
	return out
}

func rightsName(e history.Typed) string {
	switch e.Level {
	case "user":
		return "not enabled"
	case "enable":
		return "enabled"
	case "config":
		return "configuration"
	case "root":
		return firstIf(e.User == "root", "", "as root")
	}
	return e.Level
}

// fitsWords is true when all words are there, in any order, in the command or
// in where and by whom it was given.
func fitsWords(e history.Typed, words []string) bool {
	if len(words) == 0 {
		return true
	}
	about := append([]string{e.Command, e.User, e.Host, e.Dir, e.Level, rightsName(e), e.When, firstIf(e.Refused != "", "refused", "")}, e.Path...)
	text := strings.ToLower(strings.Join(about, "\n"))
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

// atLevel is true when a command belongs to what is shown: all, config or root.
func atLevel(e history.Typed, only string) bool {
	switch only {
	case "config":
		return e.Level == "config"
	case "root":
		return e.Level == "root" || strings.HasPrefix(e.Level, "as ")
	}
	return true
}

// where is who gave commands that follow each other, and where.
type where struct {
	visit int // set at the first place of an earlier session
	who   string
	way   []string
	list  []given
}

func places(list []given) []where {
	var out []where
	last, key := 0, ""
	for i, e := range list {
		who := e.User
		if e.Host != "" {
			who = firstIf(e.User != "", e.User+"@"+e.Host, e.Host)
		}
		if l := rightsName(e.Typed); l != "" {
			who = firstIf(who != "", who+", "+l, l)
		}
		way := append([]string{}, e.Path...)
		if e.Dir != "" {
			way = append(way, e.Dir)
		}
		k := who + "\x00" + strings.Join(way, "\x00")
		if i > 0 && k == key && e.visit == last {
			out[len(out)-1].list = append(out[len(out)-1].list, e)
			continue
		}
		p := where{who: who, way: way, list: []given{e}}
		if e.visit != last {
			p.visit = e.visit
		}
		out = append(out, p)
		last, key = e.visit, k
	}
	return out
}

// onceEach returns the latest first, and every command once. The same command
// by somebody else or at another place is another one.
func onceEach(list []history.Typed) []history.Typed {
	seen := map[string]bool{}
	var out []history.Typed
	for i := len(list) - 1; i >= 0; i-- {
		e := list[i]
		k := strings.Join(append([]string{e.Command, e.User, e.Level, e.Dir}, e.Path...), "\x00")
		if !seen[k] {
			seen[k] = true
			out = append(out, e)
		}
	}
	return out
}

// withWay is a command with the commands that lead to its level, each one
// deeper than the one before.
func withWay(e history.Typed) string {
	var b strings.Builder
	for i, s := range append(append([]string{}, e.Path...), e.Command) {
		b.WriteString(strings.Repeat(" ", i) + s + "\n")
	}
	return b.String()
}

// clockTime is the time of day, with the date when it was another day.
func clockTime(ms int64, now time.Time) string {
	t := time.UnixMilli(ms).Local()
	if t.Format(time.DateOnly) == now.Local().Format(time.DateOnly) {
		return t.Format(time.TimeOnly)
	}
	return t.Format("01-02 15:04:05")
}

// visitTime says when an earlier session was.
func visitTime(v history.Visit, now time.Time) string {
	if len(v.List) == 0 {
		return ""
	}
	a, b := time.UnixMilli(v.List[0].At).Local(), time.UnixMilli(v.List[len(v.List)-1].At).Local()
	day := func(t time.Time) string {
		return t.Format(firstIf(t.Year() == now.Local().Year(), "Mon, Jan 2", "Mon, Jan 2, 2006"))
	}
	from, to := a.Format("15:04"), b.Format("15:04")
	switch {
	case day(a) != day(b):
		return day(a) + ", " + from + " to " + day(b) + ", " + to
	case from != to:
		return day(a) + ", " + from + " to " + to
	}
	return day(a) + ", " + from
}

type piece struct {
	text string
	on   bool
}

// foundIn cuts a text into pieces, with those that were searched for marked.
func foundIn(text string, words []string) []piece {
	low := strings.ToLower(text)
	if len(words) == 0 || len(low) != len(text) {
		return []piece{{text, false}}
	}
	on := make([]bool, len(text))
	for _, w := range words {
		for i := 0; w != "" && i+len(w) <= len(low); i++ {
			if low[i:i+len(w)] == w {
				for k := i; k < i+len(w); k++ {
					on[k] = true
				}
			}
		}
	}
	var out []piece
	for i := 0; i < len(text); {
		j := i
		for j < len(text) && on[j] == on[i] {
			j++
		}
		out = append(out, piece{text[i:j], on[i]})
		i = j
	}
	return out
}
