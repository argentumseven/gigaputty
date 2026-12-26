package main

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// part is something of others that the program contains.
type part struct {
	name, version, kind string
	license             string // SPDX, as far as it is stated
	sha256              string // pinned build input for the desktop runtime
	sha512              string // of the package, in hex
	dir                 string // where its license lies
}

var licenseFile = regexp.MustCompile(`(?i)^(licen[sc]e|copying|notice|ofl|ufl|patents)([.-].*)?$`)

// parts lists what is really in the built program, not what the build uses.
func parts(exe string) ([]part, error) {
	info, err := buildinfo.ReadFile(exe)
	if err != nil {
		return nil, err
	}
	out := []part{{name: "go", version: strings.TrimPrefix(info.GoVersion, "go"), kind: "golang", license: "BSD-3-Clause", dir: runtime.GOROOT()}}
	for _, m := range info.Deps {
		// A folder in its place holds a changed copy of the same module.
		var dir []byte
		if m.Replace != nil && (strings.HasPrefix(m.Replace.Path, "./") || filepath.IsAbs(m.Replace.Path)) {
			dir = []byte(m.Replace.Path)
		} else {
			path := m.Path
			if m.Replace != nil {
				m = m.Replace
			}
			// Ask about the module used by this build, without a version
			// query to the network when the build cache is complete.
			if dir, err = exec.Command("go", "list", "-m", "-f", "{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}", path).Output(); err != nil {
				return nil, fmt.Errorf("%s: %w", m.Path, err)
			}
		}
		out = append(out, part{name: m.Path, version: m.Version, kind: "golang", dir: strings.TrimSpace(string(dir))})
	}
	b, err := os.ReadFile("frontend/package-lock.json")
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]struct {
			Version, License, Integrity      string
			Dev, Optional, DevOptional, Peer bool
		}
	}
	if err := json.Unmarshal(b, &lock); err != nil {
		return nil, err
	}
	for p, v := range lock.Packages {
		if p == "" || v.Dev || v.Optional || v.DevOptional || v.Peer {
			continue
		}
		x := part{name: p[strings.LastIndex(p, "node_modules/")+len("node_modules/"):], version: v.Version, kind: "npm", license: v.License, dir: filepath.Join("frontend", filepath.FromSlash(p))}
		if h, ok := strings.CutPrefix(v.Integrity, "sha512-"); ok {
			if raw, err := base64.StdEncoding.DecodeString(h); err == nil {
				x.sha512 = hex.EncodeToString(raw)
			}
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b part) int { return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.name, b.name)) })
	return out, nil
}

// licenses writes the text of every license. A part without one stops the
// build, because it must not be passed on then.
func licenses(path string, list []part) error {
	type text struct {
		of   []string
		body string
	}
	var all []*text
	for _, p := range list {
		files, err := os.ReadDir(p.dir)
		if err != nil {
			return err
		}
		found := false
		for _, f := range files {
			if f.IsDir() || !licenseFile.MatchString(f.Name()) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(p.dir, f.Name()))
			if err != nil {
				return err
			}
			found = true
			body, name := strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), p.name+" "+p.version
			if i := slices.IndexFunc(all, func(t *text) bool { return t.body == body }); i >= 0 {
				all[i].of = append(all[i].of, name)
			} else {
				all = append(all, &text{[]string{name}, body})
			}
		}
		if !found {
			return fmt.Errorf("%s %s has no license text in %s", p.name, p.version, p.dir)
		}
	}
	var b bytes.Buffer
	b.WriteString("GigaPuTTY contains software and fonts of others, under these licenses.\n")
	for _, t := range all {
		fmt.Fprintf(&b, "\n%s\n%s\n\n%s\n", strings.Repeat("=", 78), strings.Join(t.of, "\n"), t.body)
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

// bill writes the bill of materials as CycloneDX, which scanners read.
func bill(path, exe, ver string, list []part) error {
	type hash struct {
		Alg     string `json:"alg"`
		Content string `json:"content"`
	}
	type component struct {
		Type     string `json:"type"`
		Ref      string `json:"bom-ref,omitempty"`
		Name     string `json:"name"`
		Version  string `json:"version"`
		PURL     string `json:"purl,omitempty"`
		Hashes   []hash `json:"hashes,omitempty"`
		Licenses []any  `json:"licenses,omitempty"`
	}
	sum, err := sha(exe)
	if err != nil {
		return err
	}
	var items []component
	for _, p := range list {
		name := p.name
		if p.name == "go" {
			name = "stdlib"
		}
		url := "pkg:" + p.kind + "/" + strings.Replace(name, "@", "%40", 1) + "@" + strings.ReplaceAll(p.version, ":", "%3A")
		c := component{Type: "library", Ref: url, Name: name, Version: p.version, PURL: url}
		if p.sha256 != "" {
			c.Hashes = []hash{{"SHA-256", p.sha256}}
		}
		if p.sha512 != "" {
			c.Hashes = []hash{{"SHA-512", p.sha512}}
		}
		if p.license != "" {
			c.Licenses = []any{map[string]any{"license": map[string]string{"id": p.license}}}
			if strings.HasPrefix(p.license, "UFL") {
				c.Licenses = []any{map[string]any{"license": map[string]string{"name": p.license}}}
			}
		}
		items = append(items, c)
	}
	b, err := json.MarshalIndent(map[string]any{
		"bomFormat": "CycloneDX", "specVersion": "1.5", "version": 1,
		"metadata":   map[string]any{"component": component{Type: "application", Name: "GigaPuTTY", Version: ver, Hashes: []hash{{"SHA-256", sum}}}},
		"components": items,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

func sha(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
