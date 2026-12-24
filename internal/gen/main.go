// Command gen writes frontend/src/api.ts from the exported methods of the
// application. Run it with "go run ./internal/gen" in the repository root.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"log"
	"os"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/serve"
)

var (
	names   = map[reflect.Type]string{}
	taken   = map[string]bool{}
	bodies  = map[string]string{}
	errType = reflect.TypeOf((*error)(nil)).Elem()
	rawType = reflect.TypeOf(json.RawMessage{})
	timeT   = reflect.TypeOf(time.Time{})
)

func main() {
	args := paramNames("internal/app")
	t := reflect.TypeOf(&app.App{})
	var methods bytes.Buffer
	for i := 0; i < t.NumMethod(); i++ {
		m := t.Method(i)
		if m.Name == "Shutdown" {
			continue
		}
		var params, values []string
		for k := 1; k < m.Type.NumIn(); k++ {
			n := args[m.Name][k-1]
			params = append(params, n+": "+ts(m.Type.In(k)))
			values = append(values, n)
		}
		out := "void"
		if n := m.Type.NumOut(); n > 0 && m.Type.Out(0) != errType {
			out = ts(m.Type.Out(0))
		}
		fmt.Fprintf(&methods, "  %s: (%s) => call<%s>('%s', [%s]),\n", m.Name, strings.Join(params, ", "), out, m.Name, strings.Join(values, ", "))
	}
	ts(reflect.TypeOf(serve.Event{}))
	var b bytes.Buffer
	b.WriteString("// Written by internal/gen. Do not edit.\nimport { call } from './bridge';\n\n")
	var list []string
	for n := range bodies {
		list = append(list, n)
	}
	sort.Strings(list)
	for _, n := range list {
		fmt.Fprintf(&b, "export interface %s {%s}\n", n, bodies[n])
	}
	fmt.Fprintf(&b, "\nexport const api = {\n%s};\n", methods.String())
	if err := os.WriteFile("frontend/src/api.ts", b.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

// ts returns the TypeScript type and records structs.
func ts(t reflect.Type) string {
	switch {
	case t == rawType:
		return "unknown"
	case t == timeT:
		return "string"
	}
	switch t.Kind() {
	case reflect.Pointer:
		return ts(t.Elem()) + " | null"
	case reflect.Bool:
		return "boolean"
	case reflect.String:
		return "string"
	case reflect.Slice, reflect.Array:
		if t.Elem().Kind() == reflect.Uint8 {
			return "string"
		}
		e := ts(t.Elem())
		if strings.Contains(e, " ") {
			e = "(" + e + ")"
		}
		return e + "[]"
	case reflect.Map:
		return "Record<string, " + ts(t.Elem()) + ">"
	case reflect.Interface:
		return "unknown"
	case reflect.Struct:
		if n := names[t]; n != "" {
			return n
		}
		n := t.Name()
		if n == "" {
			return "{" + fields(t) + "}"
		}
		n = strings.ToUpper(n[:1]) + n[1:]
		if taken[n] {
			p := t.PkgPath()
			p = p[strings.LastIndex(p, "/")+1:]
			n = strings.ToUpper(p[:1]) + p[1:] + n
		}
		names[t], taken[n] = n, true
		bodies[n] = fields(t)
		return n
	}
	return "number"
}

func fields(t reflect.Type) string {
	var b strings.Builder
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := strings.Split(f.Tag.Get("json"), ",")
		if tag[0] == "-" {
			continue
		}
		if f.Anonymous && tag[0] == "" {
			b.WriteString(fields(f.Type))
			continue
		}
		name := tag[0]
		if name == "" {
			name = f.Name
		}
		opt := ""
		if len(tag) > 1 && strings.Contains(strings.Join(tag[1:], ","), "omit") {
			opt = "?"
		}
		typ := ts(f.Type)
		if opt != "" {
			typ = strings.TrimSuffix(typ, " | null")
		} else if k := f.Type.Kind(); k == reflect.Slice && f.Type != rawType || k == reflect.Map {
			typ += " | null" // nil in Go
		}
		fmt.Fprintf(&b, " %s%s: %s;", name, opt, typ)
	}
	return b.String() + " "
}

func paramNames(dir string) map[string][]string {
	out := map[string][]string{}
	pkgs, err := parser.ParseDir(token.NewFileSet(), dir, nil, 0)
	if err != nil {
		log.Fatal(err)
	}
	for _, f := range pkgs["app"].Files {
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || !fn.Name.IsExported() {
				continue
			}
			if s, ok := fn.Recv.List[0].Type.(*ast.StarExpr); !ok || s.X.(*ast.Ident).Name != "App" {
				continue
			}
			for _, p := range fn.Type.Params.List {
				for _, n := range p.Names {
					name := n.Name
					if name == "new" || name == "default" {
						name += "_"
					}
					out[fn.Name.Name] = append(out[fn.Name.Name], name)
				}
			}
		}
	}
	return out
}
