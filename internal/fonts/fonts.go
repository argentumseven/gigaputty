// Package fonts finds the fonts of this computer whose characters all have the
// same width.
package fonts

import (
	"encoding/binary"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf16"
)

// Monospaced returns the names of the families.
func Monospaced() []string { return scan(folders()) }

func folders() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		return []string{filepath.Join(os.Getenv("WINDIR"), "Fonts"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts")}
	case "darwin":
		return []string{"/System/Library/Fonts", "/Library/Fonts", filepath.Join(home, "Library", "Fonts")}
	}
	return []string{"/usr/share/fonts", "/usr/local/share/fonts", filepath.Join(home, ".fonts"), filepath.Join(home, ".local", "share", "fonts")}
}

func scan(folders []string) []string {
	found := map[string]bool{}
	for _, dir := range folders {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !slices.Contains([]string{".ttf", ".otf", ".ttc", ".otc"}, strings.ToLower(filepath.Ext(path))) {
				return nil
			}
			for _, name := range families(path) {
				if !strings.Contains(name, "Emoji") && !strings.Contains(name, "Symbol") { // pictures, no letters
					found[name] = true
				}
			}
			return nil
		})
	}
	out := []string{}
	for name := range found {
		out = append(out, name)
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out
}

// families reads the monospaced fonts of a file.
func families(path string) (out []string) {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	head, err := part(f, 0, 12)
	if err != nil {
		return nil
	}
	starts := []int64{0}
	if string(head[:4]) == "ttcf" {
		n := binary.BigEndian.Uint32(head[8:])
		list, err := part(f, 12, int(min(n, 64))*4)
		if err != nil {
			return nil
		}
		starts = nil
		for i := 0; i < len(list); i += 4 {
			starts = append(starts, int64(binary.BigEndian.Uint32(list[i:])))
		}
	}
	for _, at := range starts {
		if name, err := family(f, at); err == nil && name != "" {
			out = append(out, name)
		}
	}
	return out
}

var errFont = errors.New("not a font that can be read")

func part(r io.ReaderAt, at int64, n int) ([]byte, error) {
	if n < 0 || n > 1<<20 {
		return nil, errFont
	}
	b := make([]byte, n)
	_, err := r.ReadAt(b, at)
	return b, err
}

// family gives the name of the family of a font, or nothing when its
// characters have different widths.
func family(r io.ReaderAt, at int64) (string, error) {
	head, err := part(r, at, 12)
	if err != nil {
		return "", err
	}
	n := int(binary.BigEndian.Uint16(head[4:]))
	dir, err := part(r, at+12, n*16)
	if err != nil {
		return "", err
	}
	table := func(tag string, most int) []byte {
		for i := 0; i+16 <= len(dir); i += 16 {
			if string(dir[i:i+4]) == tag {
				b, err := part(r, int64(binary.BigEndian.Uint32(dir[i+8:])), min(int(binary.BigEndian.Uint32(dir[i+12:])), most))
				if err == nil {
					return b
				}
			}
		}
		return nil
	}
	fixed := false
	if post := table("post", 32); len(post) >= 16 {
		fixed = binary.BigEndian.Uint32(post[12:]) != 0
	}
	if os2 := table("OS/2", 64); len(os2) >= 42 && os2[32] == 2 && os2[35] == 9 { // PANOSE: Latin text, monospaced
		fixed = true
	}
	if !fixed {
		return "", nil
	}
	return familyName(table("name", 1<<20)), nil
}

// familyName reads the name table. The typographic family (16) goes before the
// old one (1), and English before other languages.
func familyName(b []byte) string {
	if len(b) < 6 {
		return ""
	}
	texts := int(binary.BigEndian.Uint16(b[4:]))
	best, name := 0, ""
	for i := range int(binary.BigEndian.Uint16(b[2:])) {
		at := 6 + i*12
		if at+12 > len(b) {
			break
		}
		get := func(k int) int { return int(binary.BigEndian.Uint16(b[at+2*k:])) }
		platform, language, id, size, from := get(0), get(2), get(3), get(4), texts+get(5)
		if id != 1 && id != 16 || from+size > len(b) {
			continue
		}
		rank := 1
		if id == 16 {
			rank += 4
		}
		if platform == 3 && language == 0x409 {
			rank += 2
		}
		if rank <= best {
			continue
		}
		raw := b[from : from+size]
		text := string(raw)
		if platform != 1 {
			u := make([]uint16, len(raw)/2)
			for k := range u {
				u[k] = binary.BigEndian.Uint16(raw[2*k:])
			}
			text = string(utf16.Decode(u))
		}
		if text = strings.TrimSpace(text); text != "" && !strings.HasPrefix(text, ".") && !strings.ContainsAny(text, "\"\\;{}\n\x00") {
			best, name = rank, text
		}
	}
	return name
}
