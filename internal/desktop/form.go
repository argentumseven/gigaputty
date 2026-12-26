package desktop

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Forms work on detached values. A cancelled child editor must never change
// the live settings, a connected session, or even its parent's draft.
func detached(v reflect.Value) reflect.Value {
	out := reflect.New(v.Type()).Elem()
	out.Set(v)
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanInterface() {
				out.Field(i).Set(detached(v.Field(i)))
			}
		}
	case reflect.Slice:
		if !v.IsNil() {
			out.Set(reflect.MakeSlice(v.Type(), v.Len(), v.Len()))
			for i := range v.Len() {
				out.Index(i).Set(detached(v.Index(i)))
			}
		}
	case reflect.Map:
		if !v.IsNil() {
			out.Set(reflect.MakeMap(v.Type()))
			for _, k := range v.MapKeys() {
				out.SetMapIndex(k, detached(v.MapIndex(k)))
			}
		}
	}
	return out
}

func clone[T any](a T) T { return detached(reflect.ValueOf(a)).Interface().(T) }
func friendly(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && unicode.IsUpper(r) && (unicode.IsLower(rune(name[i-1])) || i+1 < len(name) && unicode.IsLower(rune(name[i+1]))) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	return b.String()
}

var choices = map[string][]string{
	"Button.Ask":        {"", "always", "many", "never"},
	"LogOptions.Format": {"", "clean", "raw", "cast"}, "LogStart.Format": {"clean", "raw", "cast"},
	"LogStart.Exists": {"replace", "add"}, "Auto": {"", "on", "off"}, "Overwrite": {"", "on", "off"},
	"Appearance": {"dark", "light"}, "RightClick": {"menu", "paste"}, "MiddleClick": {"paste", "none"}, "OnEnd": {"auto", "stay", "close"},
	"PasteGuard": {"multiline", "always", "production"}, "BellStyle": {"visual", "none"},
	"Algorithms":            {"", "standard", "modern", "legacy", "custom"},
	"HighlightOptions.Mode": {"", "auto", "manual", "off"},
	"SerialOptions.Flow":    {"", "none", "rtscts", "xonxoff", "rtscts+xonxoff"}, "Parity": {"", "none", "even", "odd", "mark", "space"}, "StopBits": {"", "1", "1.5", "2"},
	"Button.Action": {"send", "insert", "session", "command", "script", "request"}, "Button.Target": {"", "single", "all"},
	"CursorStyle": {"", "block", "bar", "underline"}, "Backspace": {"", "del", "bs"}, "EnterSends": {"", "cr", "lf", "crlf"},
	"Pace": {"", "strict", "echo", "fixed", "fast"}, "LocalEcho": {"", "auto", "on", "off"},
	"CursorBlink": {"", "on", "off"}, "ImplicitCR": {"", "on", "off"}, "Timestamps": {"", "off", "on"},
	"PortForward.Kind": {"local", "remote", "dynamic"}, "ProxyOptions.Kind": {"", "socks5", "socks4", "http"},
	"Connection.Kind":       {"ansible", "terraform", "aws", "proxmox", "netbox", "vault"},
	"Request.Method":        {"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"},
	"TerminalOptions.Theme": {"", "giga-dark", "giga-light", "black", "solarized"},
}

func (u *UI) reference(d *dialog, label, value string, names map[string]string) *field {
	f := d.item("down", label, first(names[value], value, "Use default"), nil)
	f.data = value
	f.click = func() {
		p := u.menu(label)
		selectID := func(id string) { u.finish(p); f.data = id; f.detail = first(names[id], id, "Use default") }
		p.item("refresh", "Use default", "", func() { selectID("") })
		var keys []string
		for id := range names {
			keys = append(keys, id)
		}
		slices.SortFunc(keys, func(i, j string) int { return strings.Compare(names[i], names[j]) })
		for _, id := range keys {
			p.item("", names[id], id, func() { selectID(id) })
		}
	}
	return f
}

func (u *UI) option(d *dialog, section, key, text string) func() string {
	label := friendly(key)
	refs := map[string]string{}
	switch section + "." + key {
	case "RuleSet.ID", "Include.ID", "Fill.RuleSet":
		for _, r := range u.rules.Sets {
			refs[r.ID] = r.Name
		}
	case "Session.CredentialID", "Fill.CredentialID":
		for _, c := range u.state.Credentials {
			refs[c.ID] = c.Name
		}
	case "Session.ButtonBar", "Fill.ButtonBar":
		for _, b := range u.state.Bars {
			refs[b.ID] = b.Name
		}
	default:
		refs = nil
	}
	if refs != nil {
		f := u.reference(d, label, text, refs)
		return func() string { return f.data }
	}
	opts := choices[section+"."+key]
	if opts == nil {
		opts = choices[key]
	}
	if opts != nil {
		return u.choice(d, label, text, opts...).value
	}
	if slices.Contains([]string{"Body", "Send", "Notes", "Description", "Value"}, key) || strings.Contains(text, "\n") {
		return d.area(label, text, false).value
	}
	f := d.edit(label, text, "")
	if key == "IdentityFile" || key == "Dir" || key == "ScriptDir" || key == "PythonPath" || key == "X509" {
		dirs := key == "Dir" || key == "ScriptDir"
		d.item("folder", "Browse…", "", func() {
			u.picker(label, f.value(), dirs, false, false, func(p []string) {
				if len(p) > 0 {
					f.set(p[0])
				}
			})
		})
	}
	return f.value
}

// Bind only plain, exported configuration fields. Secrets are separate
// explicit password controls and are never serialized as part of a draft.
func (u *UI) only(d *dialog, ptr any, keys ...string) func() error {
	t := reflect.TypeOf(ptr).Elem()
	var skip []string
	for i := range t.NumField() {
		name := t.Field(i).Name
		if !slices.Contains(keys, name) {
			skip = append(skip, name)
		}
	}
	return u.fields(d, ptr, skip...)
}

func (u *UI) fields(d *dialog, ptr any, skip ...string) func() error {
	v := reflect.ValueOf(ptr).Elem()
	kind := v.Type().Name()
	var commit []func() error
	for i := range v.NumField() {
		key := v.Type().Field(i).Name
		if slices.Contains(skip, key) || key == "ID" && kind != "RuleSet" && kind != "Include" || key == "Builtin" || key == "Source" || !v.Field(i).CanSet() {
			continue
		}
		dest := v.Field(i)
		label := friendly(key)
		switch dest.Kind() {
		case reflect.String:
			get := u.option(d, kind, key, dest.String())
			commit = append(commit, func() error { dest.SetString(get()); return nil })
		case reflect.Bool:
			f := d.toggle(label, dest.Bool())
			commit = append(commit, func() error { dest.SetBool(f.check); return nil })
		case reflect.Int, reflect.Int64, reflect.Float64:
			initial := fmt.Sprint(dest.Interface())
			if initial == "0" {
				initial = ""
			}
			f := d.edit(label, initial, "0")
			commit = append(commit, func() error {
				value := first(strings.TrimSpace(f.value()), "0")
				if dest.Kind() == reflect.Float64 {
					num, err := strconv.ParseFloat(value, 64)
					if err != nil || math.IsNaN(num) || math.IsInf(num, 0) {
						return errors.New(label + " needs a number")
					}
					dest.SetFloat(num)
				} else {
					n, err := strconv.ParseInt(value, 10, dest.Type().Bits())
					if err != nil {
						return errors.New(label + " needs a whole number")
					}
					if strings.Contains(key, "Port") && (n < 0 || n > 65535) {
						return errors.New(label + " must be 0 to 65535")
					}
					dest.SetInt(n)
				}
				return nil
			})
		case reflect.Struct:
			d.item("settings", label, "", func() {
				s := u.show(label)
				draft := detached(dest)
				apply := u.fields(s, draft.Addr().Interface())
				s.ok("Apply", func() error {
					if err := apply(); err != nil {
						return err
					}
					dest.Set(draft)
					return nil
				})
			})
		case reflect.Slice:
			f := d.item("list", label, strconv.Itoa(dest.Len()), nil)
			f.click = func() { u.listEditor(label, dest, func() { f.detail = strconv.Itoa(dest.Len()) }) }
		}
	}
	return func() error {
		for _, fn := range commit {
			if err := fn(); err != nil {
				return err
			}
		}
		return nil
	}
}

func (u *UI) listEditor(label string, dest reflect.Value, changed func()) {
	if dest.Type() == reflect.TypeOf([]string{}) {
		d := u.show(label)
		initial := strings.Join(dest.Interface().([]string), "\n")
		f := d.area("One entry per line", initial, false)
		if label == "Identity Files" || label == "Certificates" {
			d.item("folder", "Add files…", "", func() {
				u.picker(label, "", false, true, false, func(paths []string) {
					if len(paths) > 0 {
						f.set(strings.TrimPrefix(f.value()+"\n"+strings.Join(paths, "\n"), "\n"))
					}
				})
			})
		}
		d.ok("Apply", func() error {
			if text := f.value(); text != initial {
				var values []string
				if text != "" {
					values = strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
				}
				dest.Set(reflect.ValueOf(values))
				changed()
			}
			return nil
		})
		return
	}
	if dest.Type().Elem().Kind() != reflect.Struct {
		return
	}
	list := detached(dest)
	d := u.menu(label)
	var rebuild func()
	edit := func(i int) {
		draft := reflect.New(list.Type().Elem()).Elem()
		if i >= 0 {
			draft = detached(list.Index(i))
		}
		p := u.show(friendly(draft.Type().Name()))
		apply := u.fields(p, draft.Addr().Interface())
		p.ok("Apply", func() error {
			if err := apply(); err != nil {
				return err
			}
			if i < 0 {
				list.Set(reflect.Append(list, draft))
			} else {
				list.Index(i).Set(draft)
			}
			rebuild()
			return nil
		})
		if i >= 0 {
			p.alt("Remove", func() {
				list.Set(reflect.AppendSlice(list.Slice(0, i), list.Slice(i+1, list.Len())))
				u.finish(p)
				rebuild()
			})
			if i > 0 {
				p.item("back", "Move up", "", func() {
					if err := apply(); err != nil {
						p.problem = err.Error()
						return
					}
					list.Index(i).Set(list.Index(i - 1))
					list.Index(i - 1).Set(draft)
					u.finish(p)
					rebuild()
				})
			}
		}
	}
	rebuild = func() {
		d.fields = nil
		d.item("add", "Add entry", "", func() { edit(-1) })
		for i := range list.Len() {
			x := list.Index(i)
			name := ""
			for _, key := range []string{"Label", "Name", "Expect", "Folder", "ID", "Kind", "Host", "Pattern"} {
				if v := x.FieldByName(key); v.IsValid() && v.Kind() == reflect.String && v.String() != "" {
					name = v.String()
					break
				}
			}
			d.item("edit", fmt.Sprintf("%d   %s", i+1, first(name, label)), "", func() { edit(i) })
		}
	}
	rebuild()
	d.ok("Apply", func() error { dest.Set(list); changed(); return nil })
}
