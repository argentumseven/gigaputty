// Command dump prints the built-in rules and buttons as JSON for the tests of
// the user interface, which has its own highlighter and macro editor.
package main

import (
	"encoding/json"
	"log"
	"os"

	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/macro"
	"github.com/argentumseven/gigaputty/internal/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "macros" {
		list := []string{}
		for _, b := range store.BuiltinBars() {
			for _, x := range b.Buttons {
				list = append(list, x.Value)
			}
		}
		for _, s := range macro.Help() {
			for _, e := range s.Entries {
				if e.Example != "" {
					list = append(list, e.Example)
				}
			}
		}
		json.NewEncoder(os.Stdout).Encode(list)
		return
	}
	dir, err := os.MkdirTemp("", "rules")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := keywords.NewLibrary(dir)
	if err != nil {
		log.Fatal(err)
	}
	out := map[string]map[int][]keywords.Rule{}
	sets, _ := l.List()
	for _, s := range sets {
		out[s.ID] = map[int][]keywords.Rule{}
		for level := 1; level <= keywords.MaxLevel; level++ {
			out[s.ID][level] = l.Resolve([]keywords.Ref{{ID: s.ID, Level: level}})
		}
	}
	json.NewEncoder(os.Stdout).Encode(out)
}
