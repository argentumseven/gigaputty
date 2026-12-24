package importer

import (
	"encoding/xml"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
)

// node is an element of an export: a key with more of them inside, or a string,
// dword, array or binary with a value.
type node struct {
	XMLName xml.Name
	Name    string `xml:"name,attr"`
	Text    string `xml:",chardata"`
	Nodes   []node `xml:",any"`
}

func (n node) child(name string) *node {
	for i := range n.Nodes {
		if n.Nodes[i].XMLName.Local == "key" && strings.EqualFold(n.Nodes[i].Name, name) {
			return &n.Nodes[i]
		}
	}
	return nil
}

// holder finds the key that has the one called name in it, the outermost first.
func (n *node) holder(name string) *node {
	if n.child(name) != nil {
		return n
	}
	for i := range n.Nodes {
		if h := n.Nodes[i].holder(name); h != nil {
			return h
		}
	}
	return nil
}

// entries turns the values of a key into the lines of an .ini file.
func (n node) entries() (out []entry) {
	for _, c := range n.Nodes {
		e := entry{key: c.Name, value: c.Text}
		switch c.XMLName.Local {
		case "string":
			e.kind = "S"
		case "dword":
			// Plain numbers, but eight digits with zeros in front are what the
			// .ini files have, and those are hexadecimal.
			e.kind, e.value = "D", strings.TrimSpace(c.Text)
			if base := 10; e.value != "" {
				if len(e.value) == 8 && e.value[0] == '0' {
					base = 16
				}
				x, _ := strconv.ParseUint(e.value, base, 32)
				e.value = strconv.FormatUint(x, 10)
			}
		case "array":
			e.kind, e.value = "Z", ""
			for _, item := range c.Nodes {
				e.list = append(e.list, item.Text)
			}
		case "binary":
			e.kind, e.value, e.list = "B", "", []string{c.Text}
		default:
			continue
		}
		out = append(out, e)
	}
	return out
}

// Settings reads the .xml file into which such a program exports its settings.
func Settings(data []byte) (Result, error) {
	r := newResult()
	var root node
	d := xml.NewDecoder(strings.NewReader(text(data)))
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // text has converted it
	if err := d.Decode(&root); err != nil {
		return r, errors.New("the file is not a readable .xml export: " + err.Error())
	}
	top := root.holder("Sessions")
	if top == nil {
		return r, errors.New("the file contains no sessions")
	}
	a := newArchive(&r)
	for _, name := range []string{"Global", "SSH2"} {
		if k := top.child(name); k != nil {
			a.options(k.entries())
		}
	}
	if k := top.child("Color Schemes"); k != nil {
		a.colours(k.entries())
	}
	var walk func(n node, folder string)
	walk = func(n node, folder string) {
		for _, c := range n.Nodes {
			if c.XMLName.Local != "key" || template(folder, c.Name) {
				continue
			}
			list := c.entries()
			if slices.ContainsFunc(list, func(e entry) bool { return e.key == "Protocol Name" || e.key == "Hostname" }) {
				a.session(folder, c.Name, list)
			}
			walk(c, strings.Trim(folder+"/"+c.Name, "/"))
		}
	}
	walk(*top.child("Sessions"), "")
	for _, c := range top.Nodes {
		if c.XMLName.Local == "key" && buttonKey.MatchString(c.Name) {
			r.buttons(c.entries())
		}
	}
	a.finish()
	if r.empty() {
		return r, errors.New("the file contains no sessions")
	}
	return r, nil
}
