package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/argentumseven/gigaputty/internal/keywords"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// A manual exchange has no persistent service, stored passphrase, or plaintext
// staging directory. Project again on import, even for authenticated content.
type portable struct {
	Tree       Tree
	Appearance string
	FontSize   float64
	Bars       []model.ButtonBar
	Themes     []theme
	Rules      []keywords.Set
}
type theme struct {
	ID       string               `json:"id"`
	Name     string               `json:"name"`
	From     string               `json:"from"`
	Colors   map[string][2]string `json:"colors"`
	Shape    map[string]int       `json:"shape"`
	Backdrop string               `json:"backdrop,omitempty"`
	Glow     bool                 `json:"glow,omitempty"`
}
type Preview struct {
	ID        string   `json:"id"`
	Items     []string `json:"items"`
	Conflicts []string `json:"conflicts"`
}
type change struct {
	path          string
	before, after []byte
}
type Exchange struct {
	profile *vault.Profile
	Preview
	check   *change
	changes []change
}

func (x *Exchange) add(path string, before, after []byte) {
	if !bytes.Equal(before, after) {
		x.changes = append(x.changes, change{path, before, after})
	}
}

func (x *Exchange) Apply(undo bool) error {
	if !undo && x.check != nil {
		got, err := readArchive(x.check.path)
		if err != nil || !bytes.Equal(got, x.check.before) {
			return errors.New("the shared file changed. Preview it again")
		}
	}
	for i, c := range x.changes {
		before, after := c.before, c.after
		if undo {
			before, after = after, before
		}
		if err := x.profile.ReplaceIf(c.path, before, after); err != nil {
			for j := i - 1; j >= 0; j-- {
				r := x.changes[j]
				b, a := r.before, r.after
				if undo {
					b, a = a, b
				}
				if rollback := x.profile.ReplaceIf(r.path, a, b); rollback != nil {
					err = errors.Join(err, fmt.Errorf("could not restore %s: %w", filepath.Base(r.path), rollback))
				}
			}
			return err
		}
	}
	return nil
}

const maxArchive = 32 << 20

func readArchive(path string) ([]byte, error) {
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > maxArchive {
		return nil, errors.New("choose a regular configuration file up to 32 MiB")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxArchive+1))
	if len(b) > maxArchive {
		return nil, errors.New("the configuration exceeds 32 MiB")
	}
	return b, err
}

var plainID = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]{0,127}$`)
var color = regexp.MustCompile(`^#[0-9a-fA-F]{3,8}$`)

func portableSession(s model.Session) (model.Session, bool) {
	switch s.Protocol {
	case "", model.ProtoSSH, model.ProtoSFTP, model.ProtoSCP, model.ProtoTelnet, model.ProtoTelnetS, model.ProtoRlogin, model.ProtoFTP, model.ProtoFTPS, model.ProtoRaw, model.ProtoSerial:
	default:
		return model.Session{}, false
	}
	if !plainID.MatchString(s.ID) || s.Source != "" || s.Proxy.Kind != "" || len(s.SSH.Jump) > 0 || s.Port < 0 || s.Port > 65535 || strings.ContainsAny(s.Host, "@/?#\r\n") || strings.ContainsAny(s.Username, "\r\n:") {
		return model.Session{}, false
	}
	if s.Protocol == model.ProtoSerial {
		if s.Serial.Device == "" {
			return model.Session{}, false
		}
	} else if s.Host == "" {
		return model.Session{}, false
	}
	v := AddressOnly(s)
	v.ID, v.Name, v.Folder, v.Tags = s.ID, s.Name, cleanFolder(s.Folder), s.Tags
	if color.MatchString(s.Color) {
		v.Color = s.Color
	}
	if s.Terminal.FontSize >= 6 && s.Terminal.FontSize <= 72 {
		v.Terminal.FontSize = s.Terminal.FontSize
	}
	if plainID.MatchString(s.Terminal.Theme) {
		v.Terminal.Theme = s.Terminal.Theme
	}
	v.Highlight = s.Highlight
	v.ButtonBar = s.ButtonBar
	return v, true
}

func safeBar(b model.ButtonBar, commands bool) model.ButtonBar {
	out := model.ButtonBar{ID: b.ID, Name: b.Name}
	for _, btn := range b.Buttons {
		switch btn.Action {
		case "command":
			if !slices.Contains([]string{"open", "palette", "find", "settings", "highlighting", "files", "tunnels", "buttons", "rules", "appearance"}, btn.Value) {
				continue
			}
		case "session":
			if !plainID.MatchString(btn.Value) {
				continue
			}
		case "send", "insert":
			if !commands || btn.Action == "insert" && !btn.ValidInsert() {
				continue
			}
		default:
			continue
		}
		safe := model.Button{ID: btn.ID, Label: btn.Label, Action: btn.Action, Value: btn.Value, Ask: "always"}
		if btn.Action == "send" && btn.Target == "single" {
			safe.Target = "single"
		}
		out.Buttons = append(out.Buttons, safe)
	}
	return out
}

func (s *Store) portable(lib *keywords.Library, commands bool) (portable, error) {
	var p portable
	var t Tree
	if err := read(s, fileSessions, &t); err != nil {
		return p, err
	}
	p.Tree.Folders = t.Folders
	for _, row := range t.Sessions {
		if v, ok := portableSession(row); ok {
			p.Tree.Sessions = append(p.Tree.Sessions, v)
		}
	}
	g, err := s.Settings()
	if err != nil {
		return p, err
	}
	p.Appearance, p.FontSize = g.Appearance, g.Terminal.FontSize
	bars, err := s.ButtonBars()
	if err != nil {
		return p, err
	}
	for _, bar := range bars {
		if !bar.Builtin {
			b := safeBar(bar, commands)
			if len(b.Buttons) > 0 {
				p.Bars = append(p.Bars, b)
			}
		}
	}
	raw, err := s.UIState("window")
	if err != nil {
		return p, err
	}
	var win struct{ Look struct{ Custom []theme } }
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &win); err != nil {
			return p, err
		}
	}
	p.Themes = win.Look.Custom
	sets, problems := lib.List()
	if len(problems) > 0 {
		return p, errors.New(problems[0])
	}
	for _, set := range sets {
		if !set.Builtin {
			set.Samples = nil
			p.Rules = append(p.Rules, set)
		}
	}
	return p, nil
}

// PrepareExchange stages every affected file in memory. Existing definitions
// win on conflict. A new address never inherits a local password by ID.
func (s *Store) PrepareExchange(lib *keywords.Library, path, pass string, export, commands bool) (*Exchange, error) {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".gpsync") {
		return nil, errors.New("choose a .gpsync file with its full path")
	}
	raw, err := readArchive(path)
	if err != nil {
		return nil, err
	}
	x := &Exchange{Preview: Preview{ID: NewID(), Items: []string{}, Conflicts: []string{}}}
	var p portable
	if raw != nil {
		data, err := vault.OpenPortable(pass, raw)
		if err != nil {
			return nil, err
		}
		defer clear(data)
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, err
		}
	} else if !export {
		return nil, os.ErrNotExist
	} else if r := vault.Rate(pass); !r.OK { // a file that is there keeps its passphrase
		return nil, errors.New(r.Text)
	}
	if export {
		if raw != nil {
			x.Conflicts = append(x.Conflicts, "Replace the existing shared snapshot")
		}
		p, err = s.portable(lib, commands)
		if err != nil {
			return nil, err
		}
		plain, err := json.Marshal(p)
		if err != nil {
			return nil, err
		}
		defer clear(plain)
		if len(plain) > maxArchive-256 {
			return nil, errors.New("the export exceeds 32 MiB")
		}
		data, err := vault.SealPortable(pass, plain)
		if err != nil {
			return nil, err
		}
		for _, r := range p.Tree.Sessions {
			x.Items = append(x.Items, "Session · "+r.Name+" · "+r.Host)
		}
		for _, r := range p.Bars {
			x.Items = append(x.Items, "Button bar · "+r.Name)
		}
		for _, r := range p.Rules {
			x.Items = append(x.Items, "Highlighting · "+r.Name)
		}
		for _, r := range p.Themes {
			x.Items = append(x.Items, "Theme · "+r.Name)
		}
		x.Items = append(x.Items, fmt.Sprintf("%d folders, appearance and terminal font size", len(p.Tree.Folders)))
		x.add(path, raw, data)
		return x, nil
	}
	x.check = &change{path: path, before: raw}
	x.profile = s.Profile
	if err := s.mergePortable(x, lib, p, commands); err != nil {
		return nil, err
	}
	return x, nil
}

// stage preserves the original bytes, including missing files, for rollback.
func stage[T any](x *Exchange, path string, v T, edit func(*T) error) error {
	old, err := x.profile.Read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if old != nil {
		if err := json.Unmarshal(bytes.TrimPrefix(old, []byte("\xef\xbb\xbf")), &v); err != nil {
			return fmt.Errorf("repair %s before importing: %w", filepath.Base(path), err)
		}
	}
	previous, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := edit(&v); err != nil {
		return err
	}
	next, err := json.Marshal(v)
	if err != nil || bytes.Equal(previous, next) {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	x.add(path, old, data)
	return nil
}

func (s *Store) mergePortable(x *Exchange, lib *keywords.Library, p portable, commands bool) error {
	local := func(file string) string { return filepath.Join(s.Dir, file) }
	add := func(kind, name string) { x.Items = append(x.Items, kind+" · "+name) }
	conflict := func(kind, name string) { x.Conflicts = append(x.Conflicts, "Keep local "+kind+" · "+name) }
	found, err := s.found()
	if err != nil {
		return err
	}
	known := map[string]model.Session{}
	for _, v := range found {
		known[v.ID] = v
	}
	err = stage(x, local(fileSessions), Tree{}, func(t *Tree) error {
		for _, v := range t.Sessions {
			known[v.ID] = v
		}
		var folders []string
		for _, f := range p.Tree.Folders {
			folders = append(folders, cleanFolder(f))
		}
		for _, row := range p.Tree.Sessions {
			v, ok := portableSession(row)
			if !ok {
				return errors.New("the file contains an unsupported session")
			}
			if prev, exists := known[v.ID]; exists {
				if safe, _ := portableSession(prev); !reflect.DeepEqual(safe, v) {
					conflict("session", prev.Name)
				}
				continue
			}
			known[v.ID] = v
			t.Sessions = append(t.Sessions, v)
			folders = append(folders, v.Folder)
			add("Session", v.Name+" · "+v.Host)
		}
		n := len(t.Folders)
		t.addFolders(folders)
		if count := len(t.Folders) - n; count > 0 {
			add("Folders", fmt.Sprint(count))
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = stage(x, local(fileSettings), model.DefaultSettings(), func(g *model.Settings) error {
		if !slices.Contains([]string{"system", "dark", "light"}, p.Appearance) || p.FontSize < 6 || p.FontSize > 72 {
			return errors.New("invalid display preferences")
		}
		if g.Appearance != p.Appearance || g.Terminal.FontSize != p.FontSize {
			add("Update display", fmt.Sprintf("%s, font size %g", p.Appearance, p.FontSize))
			g.Appearance, g.Terminal.FontSize = p.Appearance, p.FontSize
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = stage(x, local(fileButtons), list[model.ButtonBar]{}, func(l *list[model.ButtonBar]) error {
		seen := map[string]model.ButtonBar{}
		for _, b := range append(BuiltinBars(), l.Items...) {
			seen[b.ID] = b
		}
		for _, b := range p.Bars {
			if !plainID.MatchString(b.ID) {
				return errors.New("invalid button bar identifier")
			}
			safe := safeBar(b, commands)
			if len(safe.Buttons) != len(b.Buttons) {
				x.Conflicts = append(x.Conflicts, "Omit unsupported or unselected buttons · "+b.Name)
			}
			if len(safe.Buttons) == 0 {
				continue
			}
			if current, ok := seen[b.ID]; ok {
				if !reflect.DeepEqual(current, safe) {
					conflict("button bar", b.Name)
				}
				continue
			}
			l.Items = append(l.Items, safe)
			seen[b.ID] = safe
			add("Button bar", b.Name)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, r := range p.Rules {
		path, err := lib.UserFile(r.ID)
		if err != nil {
			return err
		}
		r.Samples = nil
		data := keywords.Format(&r)
		if _, err := keywords.Parse(r.ID, data); err != nil {
			return err
		}
		old, err := x.profile.Read(path)
		if err == nil {
			if !bytes.Equal(data, old) {
				conflict("highlighting", r.Name)
			}
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		add("Highlighting", r.Name)
		x.add(path, nil, data)
	}
	if len(p.Themes) == 0 {
		return nil
	}
	return stage(x, local(fileState), map[string]json.RawMessage{}, func(m *map[string]json.RawMessage) error {
		window, look := map[string]json.RawMessage{}, map[string]json.RawMessage{}
		if *m == nil {
			return errors.New("repair state.json before importing")
		}
		if b := (*m)["window"]; len(b) > 0 && (json.Unmarshal(b, &window) != nil || window == nil) {
			return errors.New("invalid window preferences")
		}
		if b := window["look"]; len(b) > 0 && (json.Unmarshal(b, &look) != nil || look == nil) {
			return errors.New("invalid theme preferences")
		}
		var custom []json.RawMessage
		if b := look["custom"]; len(b) > 0 && json.Unmarshal(b, &custom) != nil {
			return errors.New("invalid custom themes")
		}
		seen := map[string]theme{}
		for _, data := range custom {
			var t theme
			if err := json.Unmarshal(data, &t); err != nil {
				return err
			}
			seen[t.ID] = t
		}
		added := false
		for _, t := range p.Themes {
			if !plainID.MatchString(t.ID) || t.Colors == nil || t.Shape == nil {
				return errors.New("invalid theme")
			}
			for _, pair := range t.Colors {
				if !color.MatchString(pair[0]) || !color.MatchString(pair[1]) {
					return errors.New("invalid theme color")
				}
			}
			if old, ok := seen[t.ID]; ok {
				if !reflect.DeepEqual(old, t) {
					conflict("theme", t.Name)
				}
				continue
			}
			data, err := json.Marshal(t)
			if err != nil {
				return err
			}
			custom = append(custom, data)
			seen[t.ID] = t
			added = true
			add("Theme", t.Name)
		}
		if added {
			look["custom"], err = json.Marshal(custom)
			if err != nil {
				return err
			}
			window["look"], err = json.Marshal(look)
			if err != nil {
				return err
			}
			(*m)["window"], err = json.Marshal(window)
		}
		return err
	})
}
