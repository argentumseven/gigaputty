package importer

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// Look is a window theme in a file of its own. Colors are [dark, light], or a
// single one when they come from a terminal that has only one set.
type Look struct {
	Format   string              `json:"format"`
	Name     string              `json:"name"`
	From     string              `json:"from,omitempty"` // the theme it is based on
	Colors   map[string][]string `json:"colors"`
	Old      map[string][]string `json:"colours,omitempty"` // the name of Colors in files of the first versions
	Shape    map[string]int      `json:"shape,omitempty"`
	Backdrop string              `json:"backdrop,omitempty"`
	Glow     *bool               `json:"glow,omitempty"`
	Rules    map[string][]string `json:"rules,omitempty"` // colors of the highlighting
}

const lookFormat = "gigaputty-theme"

// WriteLook saves a theme.
func WriteLook(path string, l Look) error {
	l.Format = lookFormat
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return disk.Write(path, append(b, '\n'))
}

// Looks reads theme files: the program's own, Windows Terminal schemes,
// .itermcolors and lists of colors as in Xresources and Kitty.
func Looks(path string) ([]Look, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8<<20))
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	var out []Look
	switch {
	case bytes.HasPrefix(b, []byte("{")) || bytes.HasPrefix(b, []byte("//")) || bytes.HasPrefix(b, []byte("/*")):
		out, err = jsonLooks(b)
	case bytes.HasPrefix(b, []byte("<")):
		out, err = itermLook(b)
	default:
		out = []Look{listLook(string(b))}
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	keep := out[:0]
	for _, l := range out {
		l.clean()
		if l.Name == "" {
			l.Name = name
		}
		if len(l.Colors) > 0 {
			keep = append(keep, l)
		}
	}
	if len(keep) == 0 {
		return nil, fmt.Errorf("%s holds no colors that can be read", filepath.Base(path))
	}
	return keep, nil
}

var (
	hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)
	lookKey  = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}$`)
)

// clean drops everything that is not a plain color or number, because the
// values end up in style sheets.
func (l *Look) clean() {
	for _, m := range []map[string][]string{l.Colors, l.Rules} {
		for k, v := range m {
			ok := lookKey.MatchString(k) && (len(v) == 1 || len(v) == 2)
			for i := range v {
				v[i] = strings.ToLower(v[i])
				if len(v[i]) == 9 { // with opacity
					v[i] = v[i][:7]
				}
				if len(v[i]) == 4 {
					v[i] = string([]byte{'#', v[i][1], v[i][1], v[i][2], v[i][2], v[i][3], v[i][3]})
				}
				ok = ok && hexColor.MatchString(v[i])
			}
			if !ok {
				delete(m, k)
			}
		}
	}
	for k, v := range l.Shape {
		l.Shape[k] = min(max(v, 0), 40)
	}
	if !lookKey.MatchString(l.From) {
		l.From = ""
	}
	if !lookKey.MatchString(l.Backdrop) {
		l.Backdrop = ""
	}
	if r := []rune(strings.TrimSpace(l.Name)); len(r) > 60 {
		l.Name = string(r[:60])
	}
}

// Names of the colors in Windows Terminal and, with other spelling, in lists.
var schemeKeys = map[string]string{
	"background": "term", "foreground": "tink", "cursorcolor": "cur", "cursor": "cur", "cursor_text_color": "curt", "selectionbackground": "selb", "selection_background": "selb",
	"black": "a0", "red": "a1", "green": "a2", "yellow": "a3", "blue": "a4", "purple": "a5", "cyan": "a6", "white": "a7",
	"brightblack": "a8", "brightred": "a9", "brightgreen": "a10", "brightyellow": "a11", "brightblue": "a12", "brightpurple": "a13", "brightcyan": "a14", "brightwhite": "a15",
}

func jsonLooks(b []byte) ([]Look, error) {
	var own Look
	if json.Unmarshal(b, &own) == nil && own.Format == lookFormat {
		if own.Colors == nil {
			own.Colors = own.Old
		}
		own.Old = nil
		return []Look{own}, nil
	}
	// Either one scheme or the whole settings file.
	var file struct {
		Schemes []map[string]any `json:"schemes"`
	}
	b = withoutComments(b)
	if err := json.Unmarshal(b, &file); err != nil {
		return nil, err
	}
	if file.Schemes == nil {
		var one map[string]any
		if err := json.Unmarshal(b, &one); err != nil {
			return nil, err
		}
		file.Schemes = append(file.Schemes, one)
	}
	var out []Look
	for _, s := range file.Schemes {
		l := Look{Colors: map[string][]string{}}
		l.Name, _ = s["name"].(string)
		for k, v := range s {
			c, _ := v.(string)
			if id := schemeKeys[strings.ToLower(k)]; id != "" && c != "" {
				l.Colors[id] = []string{c}
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// withoutComments removes // and /* */ comments and commas before a closing
// bracket, which the settings of Windows Terminal may have.
func withoutComments(b []byte) []byte {
	out := make([]byte, 0, len(b))
	text := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case text && c == '\\' && i+1 < len(b):
			out = append(out, c)
			i++
			c = b[i]
		case c == '"':
			text = !text
		case text:
		case bytes.HasPrefix(b[i:], []byte("//")):
			for i < len(b) && b[i] != '\n' {
				i++
			}
			continue
		case bytes.HasPrefix(b[i:], []byte("/*")):
			n := bytes.Index(b[i+2:], []byte("*/"))
			if n < 0 {
				return out
			}
			i += n + 3
			continue
		case c == '}' || c == ']':
			if t := bytes.TrimRight(out, " \t\r\n"); bytes.HasSuffix(t, []byte(",")) {
				out = t[:len(t)-1]
			}
		}
		out = append(out, c)
	}
	return out
}

func itermLook(b []byte) ([]Look, error) {
	keys := map[string]string{"Background Color": "term", "Foreground Color": "tink", "Cursor Color": "cur", "Cursor Text Color": "curt", "Selection Color": "selb"}
	for i := range 16 {
		keys[fmt.Sprintf("Ansi %d Color", i)] = "a" + strconv.Itoa(i)
	}
	l := Look{Colors: map[string][]string{}}
	d := xml.NewDecoder(bytes.NewReader(b))
	var depth int
	var name, part, text string
	rgb := map[string]float64{}
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return []Look{l}, nil
		}
		if err != nil {
			return nil, err
		}
		switch t := t.(type) {
		case xml.StartElement:
			text = ""
			if t.Name.Local == "dict" {
				if depth++; depth == 2 {
					clear(rgb)
				}
			}
		case xml.CharData:
			text += string(t)
		case xml.EndElement:
			switch t.Name.Local {
			case "key":
				if depth == 1 {
					name = strings.TrimSpace(text)
				} else {
					part = strings.TrimSpace(text)
				}
			case "real", "integer":
				rgb[part], _ = strconv.ParseFloat(strings.TrimSpace(text), 64)
			case "dict":
				if id := keys[name]; depth == 2 && id != "" {
					n := func(k string) int { return int(min(max(rgb[k+" Component"], 0), 1)*255 + 0.5) }
					l.Colors[id] = []string{fmt.Sprintf("#%02x%02x%02x", n("Red"), n("Green"), n("Blue"))}
				}
				depth--
			}
		}
	}
}

var listLine = regexp.MustCompile(`(?im)^\s*(?:[\w*.?-]*[*.])?(color\d+|background|foreground|cursorcolor|cursor|cursor_text_color|selection_background)\s*[:=\s]\s*["']?(#[0-9a-f]{6}|#[0-9a-f]{3})\b`)

func listLook(s string) Look {
	l := Look{Colors: map[string][]string{}}
	for _, m := range listLine.FindAllStringSubmatch(s, -1) {
		k := strings.ToLower(m[1])
		id := schemeKeys[k]
		if n, ok := strings.CutPrefix(k, "color"); ok && id == "" {
			if i, _ := strconv.Atoi(n); i < 16 {
				id = "a" + strconv.Itoa(i)
			}
		}
		if id != "" {
			l.Colors[id] = []string{m[2]}
		}
	}
	return l
}
