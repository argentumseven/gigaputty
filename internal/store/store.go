// Package store manages profile data, optionally sealed before it reaches disk.
package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/vault"
)

const (
	fileSettings    = "settings.json"
	fileSessions    = "sessions.json"
	fileCredentials = "credentials.json"
	fileButtons     = "buttons.json"
	fileSnippets    = "snippets.json"
	fileTriggers    = "triggers.json"
	fileState       = "state.json"
	fileAutomation  = "automation.json"
	fileFound       = "found.json"
	fileConfigs     = "configs.json"
)

// Store is the configuration directory.
type Store struct {
	Dir     string
	Profile *vault.Profile
}

// DefaultDir keeps a profile with the application. Never silently switch to
// a different profile (including a different trust store) on a read-only disk.
func DefaultDir() (string, error) {
	if d := os.Getenv("GIGAPUTTY_HOME"); d != "" {
		return filepath.Abs(d)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return beside(exe, runtime.GOOS), nil
}

func beside(exe, platform string) string {
	dir := filepath.Dir(exe)
	// Do not modify the signed contents of a macOS application bundle.
	if platform == "darwin" && filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" {
		if app := filepath.Dir(filepath.Dir(dir)); filepath.Ext(app) == ".app" {
			dir = filepath.Dir(app)
		}
	}
	return filepath.Join(dir, "gigaputty-data")
}

// Open prepares the directory.
func Open(dir string) (*Store, error) { return OpenProfile(dir, nil) }

func OpenProfile(dir string, p *vault.Profile) (*Store, error) {
	if err := p.CheckDir(dir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return &Store{Dir: dir, Profile: p}, nil
}

// Only paths managed inside the profile move with it. Preserve absolute
// destinations chosen elsewhere, including logs from earlier versions.
func (s *Store) storedPath(path, folder string) string {
	if rel, err := filepath.Rel(filepath.Join(s.Dir, folder), path); err == nil && rel != "." && filepath.IsLocal(rel) {
		return folder + "/" + filepath.ToSlash(rel)
	}
	return path
}

func (s *Store) resolvedPath(path, folder string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	rel, ok := strings.CutPrefix(path, folder+"/")
	local, err := filepath.Localize(rel)
	if !ok || err != nil || local == "." || !filepath.IsLocal(local) {
		return "", fmt.Errorf("invalid relative path in %s", folder)
	}
	return filepath.Join(s.Dir, folder, local), nil
}

// NewID returns a random identifier.
func NewID() string {
	b := make([]byte, 6)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func read[T any](s *Store, name string, v *T) error {
	data, err := s.Profile.Read(filepath.Join(s.Dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")), v); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

func update[T any](s *Store, name string, v *T, fn func() error) error {
	return s.Profile.Update(filepath.Join(s.Dir, name), func(old []byte) ([]byte, error) {
		if old != nil {
			// A damaged file is kept for inspection, never overwritten silently.
			if err := json.Unmarshal(bytes.TrimPrefix(old, []byte("\xef\xbb\xbf")), v); err != nil {
				return nil, fmt.Errorf("%s is damaged, fix or remove it: %w", name, err)
			}
		}
		if err := fn(); err != nil {
			return nil, err
		}
		return json.MarshalIndent(v, "", "  ")
	})
}

// Versions returns modification stamps so other windows can detect changes.
func (s *Store) Versions() map[string]int64 {
	out := map[string]int64{}
	for _, f := range []string{fileSettings, fileSessions, fileCredentials, fileButtons, fileSnippets, fileTriggers, fileAutomation, fileFound, "highlight.json", "vault.json"} {
		if st, err := os.Stat(filepath.Join(s.Dir, f)); err == nil {
			out[strings.TrimSuffix(f, ".json")] = st.ModTime().UnixNano()
		}
	}
	return out
}

func (s *Store) defaults() model.Settings {
	v := model.DefaultSettings()
	if s.Profile.Automatic() {
		v.VaultLockMin = 0
	}
	return v
}

// Settings returns the active user's settings merged over the defaults.
func (s *Store) Settings() (model.Settings, error) {
	v := s.defaults()
	err := read(s, fileSettings, &v)
	return normalized(v), err
}

func normalized(v model.Settings) model.Settings {
	if v.ConnectSec == 20 || v.ConnectSec == 0 { // the first versions wrote this and offered no way to choose it
		v.ConnectSec = model.ConnectSec
	}
	if v.PasteGuard == "never" {
		v.PasteGuard = "production"
	}
	return v
}

// ChangeSettings compares and replaces under the same file lock across windows.
func (s *Store) ChangeSettings(previous, next model.Settings) error {
	current := s.defaults()
	return update(s, fileSettings, &current, func() error {
		before, _ := json.Marshal(normalized(current))
		expected, _ := json.Marshal(previous)
		if !bytes.Equal(before, expected) {
			return errors.New("settings changed in another window. Review the refreshed settings and try again")
		}
		current = next
		return nil
	})
}

// SaveSettings replaces the global settings.
func (s *Store) SaveSettings(v model.Settings) error {
	var old model.Settings
	return update(s, fileSettings, &old, func() error { old = v; return nil })
}

// Tree is the saved session list.
type Tree struct {
	Folders  []string        `json:"folders"`
	Sessions []model.Session `json:"sessions"`
}

func CleanFolder(f string) string { return cleanFolder(f) }

func cleanFolder(f string) string {
	var parts []string
	for _, p := range strings.Split(f, "/") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, "/")
}

func (t *Tree) addFolder(f string) { t.addFolders([]string{f}) }

func (t *Tree) addFolders(paths []string) {
	if len(paths) == 0 {
		return
	}
	seen := make(map[string]bool, len(t.Folders))
	for _, p := range t.Folders {
		seen[p] = true
	}
	for _, f := range paths {
		for f != "" && !seen[f] {
			seen[f] = true
			t.Folders = append(t.Folders, f)
			i := strings.LastIndexByte(f, '/')
			if i < 0 {
				break
			}
			f = f[:i]
		}
	}
	slices.SortFunc(t.Folders, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
}

func selectedIDs(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// Sessions returns all sessions: the saved ones and those that connections to
// other tools have found.
func (s *Store) Sessions() (Tree, error) {
	t := Tree{Folders: []string{}, Sessions: []model.Session{}}
	if err := read(s, fileSessions, &t); err != nil {
		return t, err
	}
	list, err := s.found()
	folders := make([]string, len(list))
	for i := range list {
		folders[i] = list[i].Folder
	}
	t.addFolders(folders)
	t.Sessions = append(t.Sessions, list...)
	for i := range t.Sessions {
		t.Sessions[i].NormalizeDeviceLabels()
	}
	return t, err
}

func (s *Store) tree(fn func(t *Tree) error) error {
	t := Tree{Folders: []string{}, Sessions: []model.Session{}}
	return update(s, fileSessions, &t, func() error {
		if err := fn(&t); err != nil {
			return err
		}
		for i := range t.Sessions {
			t.Sessions[i].NormalizeDeviceLabels()
		}
		return nil
	})
}

// SaveSessions adds or replaces sessions and returns them with their IDs.
func (s *Store) SaveSessions(in ...model.Session) ([]model.Session, error) {
	own := false
	found := map[string]model.Session{}
	for i := range in {
		in[i].NormalizeDeviceLabels()
		v := in[i]
		if v.Source != "" && v.ID != "" {
			found[v.ID] = v
		} else {
			own = true
		}
	}
	err := s.withOverrides(found, func() error {
		if !own {
			return nil
		}
		return s.tree(func(t *Tree) error {
			index := make(map[string]int, len(t.Sessions))
			for i := range t.Sessions {
				index[t.Sessions[i].ID] = i
			}
			var folders []string
			for i := range in {
				v := &in[i]
				if v.Source != "" && v.ID != "" {
					continue
				}
				v.Source = "" // a copy of a session that was found is an ordinary one
				v.Folder = cleanFolder(v.Folder)
				v.Name = strings.TrimSpace(v.Name)
				if v.Name == "" {
					if v.Name = v.Host; v.Name == "" {
						v.Name = v.Protocol
					}
				}
				if v.ID == "" {
					v.ID = NewID()
				}
				folders = append(folders, v.Folder)
				if j, ok := index[v.ID]; ok {
					t.Sessions[j] = *v
				} else {
					index[v.ID] = len(t.Sessions)
					t.Sessions = append(t.Sessions, *v)
				}
			}
			t.addFolders(folders)
			return nil
		})
	})
	return in, err
}

// EditSessions applies fn to the sessions with the given IDs.
func (s *Store) EditSessions(ids []string, fn func(*model.Session)) error {
	list, err := s.found()
	if err != nil {
		return err
	}
	selected := selectedIDs(ids)
	found := map[string]model.Session{}
	for _, x := range list {
		if selected[x.ID] {
			fn(&x)
			found[x.ID] = x
		}
	}
	return s.withOverrides(found, func() error {
		if len(found) == len(selected) {
			return nil
		}
		return s.tree(func(t *Tree) error {
			var folders []string
			for i := range t.Sessions {
				x := &t.Sessions[i]
				if selected[x.ID] {
					fn(x)
					x.Folder = cleanFolder(x.Folder)
					folders = append(folders, x.Folder)
				}
			}
			t.addFolders(folders)
			return nil
		})
	})
}

// DeleteSessions removes sessions.
func (s *Store) DeleteSessions(ids []string) error {
	selected := selectedIDs(ids)
	list, err := s.found()
	if err != nil {
		return err
	}
	if slices.ContainsFunc(list, func(x model.Session) bool { return selected[x.ID] }) {
		return errFound
	}
	return s.tree(func(t *Tree) error {
		t.Sessions = slices.DeleteFunc(t.Sessions, func(x model.Session) bool { return selected[x.ID] })
		return nil
	})
}

// AddFolder creates an empty folder.
func (s *Store) AddFolder(path string) error {
	path = cleanFolder(path)
	if path == "" {
		return errors.New("the folder needs a name")
	}
	return s.tree(func(t *Tree) error { t.addFolder(path); return nil })
}

// RenameFolder moves a folder with everything below it.
func (s *Store) RenameFolder(from, to string) error {
	from, to = cleanFolder(from), cleanFolder(to)
	if from == "" || to == "" {
		return errors.New("the folder needs a name")
	}
	if to == from {
		return nil
	}
	if strings.HasPrefix(to, from+"/") {
		return errors.New("a folder cannot be moved into itself")
	}
	if s.holdsFound(from) {
		return errFound
	}
	return s.tree(func(t *Tree) error {
		move := func(f string) string {
			if f == from || strings.HasPrefix(f, from+"/") {
				return to + f[len(from):]
			}
			return f
		}
		old := t.Folders
		t.Folders = []string{}
		for _, f := range old {
			t.addFolder(move(f))
		}
		for i := range t.Sessions {
			t.Sessions[i].Folder = move(t.Sessions[i].Folder)
			t.addFolder(t.Sessions[i].Folder)
		}
		return nil
	})
}

// DeleteFolder removes a folder with all sessions in it.
func (s *Store) DeleteFolder(path string) error {
	path = cleanFolder(path)
	if path == "" {
		return errors.New("the folder needs a name")
	}
	in := func(f string) bool { return f == path || strings.HasPrefix(f, path+"/") }
	if s.holdsFound(path) {
		return errFound
	}
	return s.tree(func(t *Tree) error {
		t.Folders = slices.DeleteFunc(t.Folders, in)
		t.Sessions = slices.DeleteFunc(t.Sessions, func(x model.Session) bool { return in(x.Folder) })
		return nil
	})
}

type list[T any] struct {
	Items []T `json:"items"`
}

func items[T any](s *Store, file string) ([]T, error) {
	l := list[T]{Items: []T{}}
	err := read(s, file, &l)
	return l.Items, err
}

func saveItem[T any](s *Store, file string, v T, id func(*T) *string) (T, error) {
	l := list[T]{Items: []T{}}
	err := update(s, file, &l, func() error {
		if *id(&v) == "" {
			*id(&v) = NewID()
		}
		for i := range l.Items {
			if *id(&l.Items[i]) == *id(&v) {
				l.Items[i] = v
				return nil
			}
		}
		l.Items = append(l.Items, v)
		return nil
	})
	return v, err
}

func deleteItem[T any](s *Store, file, key string, id func(*T) *string) error {
	l := list[T]{Items: []T{}}
	return update(s, file, &l, func() error {
		l.Items = slices.DeleteFunc(l.Items, func(x T) bool { return *id(&x) == key })
		return nil
	})
}

func credID(c *model.Credential) *string { return &c.ID }
func barID(c *model.ButtonBar) *string   { return &c.ID }
func snipID(c *model.Snippet) *string    { return &c.ID }
func trigID(c *model.Trigger) *string    { return &c.ID }

func (s *Store) Credentials() ([]model.Credential, error) {
	return items[model.Credential](s, fileCredentials)
}
func (s *Store) SaveCredential(c model.Credential) (model.Credential, error) {
	return saveItem(s, fileCredentials, c, credID)
}
func (s *Store) DeleteCredential(id string) error {
	return deleteItem(s, fileCredentials, id, credID)
}

func (s *Store) Snippets() ([]model.Snippet, error) { return items[model.Snippet](s, fileSnippets) }
func (s *Store) SaveSnippet(c model.Snippet) (model.Snippet, error) {
	return saveItem(s, fileSnippets, c, snipID)
}
func (s *Store) DeleteSnippet(id string) error { return deleteItem(s, fileSnippets, id, snipID) }

func (s *Store) Triggers() ([]model.Trigger, error) { return items[model.Trigger](s, fileTriggers) }
func (s *Store) SaveTrigger(c model.Trigger) (model.Trigger, error) {
	return saveItem(s, fileTriggers, c, trigID)
}
func (s *Store) DeleteTrigger(id string) error { return deleteItem(s, fileTriggers, id, trigID) }

// ButtonBars returns the built-in bars, replaced by user versions where they
// exist, followed by the bars the user created.
func (s *Store) ButtonBars() ([]model.ButtonBar, error) {
	user, err := items[model.ButtonBar](s, fileButtons)
	out := BuiltinBars()
	for _, u := range user {
		for i := range u.Buttons {
			if b := &u.Buttons[i]; b.Confirm { // from the first versions
				b.Confirm, b.Ask = false, "always"
			}
		}
		if i := slices.IndexFunc(out, func(b model.ButtonBar) bool { return b.ID == u.ID }); i >= 0 {
			u.Builtin, u.Group = true, out[i].Group
			out[i] = u
		} else {
			u.Builtin, u.Group = false, ""
			out = append(out, u)
		}
	}
	return out, err
}

// SaveButtonBar stores a bar; saving a built-in bar shadows it.
func (s *Store) SaveButtonBar(b model.ButtonBar) (model.ButtonBar, error) {
	if strings.TrimSpace(b.Name) == "" {
		return b, errors.New("the button bar needs a name")
	}
	for i := range b.Buttons {
		if b.Buttons[i].ID == "" {
			b.Buttons[i].ID = NewID()
		}
	}
	return saveItem(s, fileButtons, b, barID)
}

// DeleteButtonBar removes a user bar or restores a built-in one.
func (s *Store) DeleteButtonBar(id string) error { return deleteItem(s, fileButtons, id, barID) }

// UIState returns a value saved by the user interface.
func (s *Store) UIState(key string) (json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	err := read(s, fileState, &m)
	return m[key], err
}

// SetUIState saves a user interface value.
func (s *Store) SetUIState(key string, v json.RawMessage) error {
	m := map[string]json.RawMessage{}
	return update(s, fileState, &m, func() error {
		if len(v) == 0 || string(v) == "null" {
			delete(m, key)
		} else {
			m[key] = v
		}
		return nil
	})
}

// Recent is a connection that was made. A saved session is named by its ID, any
// other is kept with its address and settings, never with a password.
type Recent struct {
	ID      string         `json:"id,omitempty"`
	Session *model.Session `json:"session,omitempty"`
	At      time.Time      `json:"at"`
}

// maxRecent is how many are kept, of the saved and of the others.
const maxRecent = 30

// same tells whether x stands for the connection s.
func (x Recent) same(s *model.Session) bool {
	if s.ID != "" || x.Session == nil {
		return s.ID != "" && x.ID == s.ID
	}
	return Address(x.Session) == Address(s)
}

// Address tells connections apart that are not saved.
func Address(s *model.Session) string {
	if s.Protocol == model.ProtoSerial {
		return s.Protocol + " " + s.Serial.Device
	}
	port := s.Port
	if port == 0 {
		port = model.DefaultPort(s.Protocol)
	}
	return fmt.Sprintf("%s %s@%s %d", s.Protocol, s.Username, strings.ToLower(s.Host), port)
}

// Covers tells whether x is a connection to what s describes. Without a user
// name s is for any.
func Covers(s, x *model.Session) bool {
	c := *s
	if c.Username == "" {
		c.Username = x.Username
	}
	return Address(&c) == Address(x)
}

// AddressOnly is the allowlist for unsaved sessions, never an entire profile.
func AddressOnly(x model.Session) model.Session {
	x.NormalizeDeviceLabels()
	return model.Session{Name: x.Host, Host: x.Host, Port: x.Port, Username: x.Username, Protocol: x.Protocol, Production: x.Production, Criticality: x.Criticality, Serial: x.Serial}
}

// Recent returns the connections that were made last, newest first.
func (s *Store) Recent() []Recent {
	raw, _ := s.UIState("recent")
	var r []Recent
	json.Unmarshal(raw, &r)
	for i, x := range r {
		if x.Session != nil {
			clean := AddressOnly(*x.Session)
			r[i].Session = &clean
		}
	}
	return slices.DeleteFunc(r, func(x Recent) bool { return x.ID == "" && x.Session == nil })
}

func (s *Store) editRecent(f func([]Recent) []Recent) error {
	m := map[string]json.RawMessage{}
	return update(s, fileState, &m, func() error {
		var r []Recent
		json.Unmarshal(m["recent"], &r)
		saved, others := 0, 0
		r = slices.DeleteFunc(f(r), func(x Recent) bool {
			n := &saved
			if x.ID == "" {
				n = &others
			}
			*n++
			return *n > maxRecent
		})
		m["recent"], _ = json.Marshal(r)
		return nil
	})
}

// Touch records that a connection was made.
func (s *Store) Touch(x *model.Session) error {
	if x.ID == "" && (x.Protocol == model.ProtoLocal || x.Protocol == model.ProtoKube || x.Proxy.Kind != "" || len(x.SSH.Jump) > 0) {
		return nil
	}
	entry := Recent{ID: x.ID, At: time.Now()}
	if x.ID == "" {
		c := AddressOnly(*x)
		entry.Session = &c
	}
	return s.editRecent(func(r []Recent) []Recent {
		return append([]Recent{entry}, slices.DeleteFunc(r, func(y Recent) bool { return y.same(x) })...)
	})
}

// Forget removes a connection from those that were made last.
func (s *Store) Forget(x *model.Session) error {
	return s.editRecent(func(r []Recent) []Recent { return slices.DeleteFunc(r, func(y Recent) bool { return y.same(x) }) })
}

// Adopt names a connection that is saved now by the ID of its session.
func (s *Store) Adopt(from, to *model.Session) error {
	return s.editRecent(func(r []Recent) []Recent {
		var out []Recent
		there := false
		for _, x := range r {
			if x.ID == to.ID || x.ID == "" && x.Session != nil && Covers(from, x.Session) {
				if there {
					continue
				}
				x.ID, x.Session, there = to.ID, nil, true
			}
			out = append(out, x)
		}
		return out
	})
}

func (s *Store) ForgetIDs(ids []string) error {
	return s.editRecent(func(list []Recent) []Recent {
		return slices.DeleteFunc(list, func(r Recent) bool { return slices.Contains(ids, r.ID) })
	})
}
