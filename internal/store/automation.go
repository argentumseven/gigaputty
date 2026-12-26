package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
)

// Automation is what the user has set up to work with other tools.
type Automation struct {
	Connections []model.Connection `json:"connections"`
	Requests    []model.Request    `json:"requests"`
	API         model.LocalAPI     `json:"api"`
}

func newAutomation() Automation {
	return Automation{Connections: []model.Connection{}, Requests: []model.Request{}, API: model.LocalAPI{Open: true}}
}

func (s *Store) Automation() (Automation, error) {
	v := newAutomation()
	err := read(s, fileAutomation, &v)
	return v, err
}

func (s *Store) automation(fn func(*Automation) error) error {
	v := newAutomation()
	return update(s, fileAutomation, &v, func() error { return fn(&v) })
}

func put[T any](list []T, v T, id func(*T) *string) []T {
	if i := slices.IndexFunc(list, func(x T) bool { return *id(&x) == *id(&v) }); i >= 0 {
		list[i] = v
		return list
	}
	return append(list, v)
}

func (s *Store) SaveConnection(c model.Connection) error {
	return s.automation(func(a *Automation) error {
		a.Connections = put(a.Connections, c, func(c *model.Connection) *string { return &c.ID })
		return nil
	})
}

// DeleteConnection removes a connection with the sessions it has found.
func (s *Store) DeleteConnection(id string) error {
	var removed *model.Connection
	index := 0
	err := s.automation(func(a *Automation) error {
		for i, c := range a.Connections {
			if c.ID == id {
				removed = &c
				index = i
				a.Connections = slices.Delete(a.Connections, i, i+1)
				break
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	err = s.foundFile(func(f *foundFile) error {
		for _, x := range f.By[id].Sessions {
			delete(f.Changes, x.ID)
		}
		delete(f.By, id)
		return nil
	})
	if err == nil || removed == nil {
		return err
	}
	undo := s.automation(func(a *Automation) error {
		for _, c := range a.Connections {
			if c.ID == id {
				return errors.New("could not restore the connection because another window changed it")
			}
		}
		a.Connections = slices.Insert(a.Connections, min(index, len(a.Connections)), *removed)
		return nil
	})
	return errors.Join(err, undo)
}

func (s *Store) SaveRequest(r model.Request) error {
	return s.automation(func(a *Automation) error {
		a.Requests = put(a.Requests, r, func(r *model.Request) *string { return &r.ID })
		return nil
	})
}

func (s *Store) DeleteRequest(id string) error {
	return s.automation(func(a *Automation) error {
		a.Requests = slices.DeleteFunc(a.Requests, func(r model.Request) bool { return r.ID == id })
		return nil
	})
}

func (s *Store) SaveLocalAPI(v model.LocalAPI) error {
	return s.automation(func(a *Automation) error { a.API = v; return nil })
}

var errFound = errors.New("these sessions come from a connection to another tool: change what it looks for under Automation")

// foundFile holds the sessions that connections have found and, apart from
// them, what the user has changed, so that it survives the next look.
type foundFile struct {
	By      map[string]Found           `json:"by"`      // connection
	Changes map[string]json.RawMessage `json:"changes"` // session
}

// Found is the result of one connection.
type Found struct {
	At       time.Time       `json:"at"`
	Sessions []model.Session `json:"sessions"`
}

func (s *Store) foundFile(fn func(*foundFile) error) error {
	f := foundFile{}
	return update(s, fileFound, &f, func() error {
		if f.By == nil {
			f.By = map[string]Found{}
		}
		if f.Changes == nil {
			f.Changes = map[string]json.RawMessage{}
		}
		return fn(&f)
	})
}

// SetFound replaces what a connection has found.
func (s *Store) SetFound(connection string, list []model.Session) error {
	return s.foundFile(func(f *foundFile) error {
		for i := range list {
			list[i].Source, list[i].Folder = connection, cleanFolder(list[i].Folder)
		}
		f.By[connection] = Found{At: time.Now(), Sessions: list}
		return nil
	})
}

// FoundAt tells when each connection has looked last, and how much it found.
func (s *Store) FoundAt() map[string]Found {
	f := foundFile{}
	read(s, fileFound, &f)
	return f.By
}

func (s *Store) found() ([]model.Session, error) {
	f := foundFile{}
	if err := read(s, fileFound, &f); err != nil {
		return nil, err
	}
	var out []model.Session
	for _, b := range f.By {
		for _, x := range b.Sessions {
			if c := f.Changes[x.ID]; c != nil {
				id, source := x.ID, x.Source
				x = merge(x, c)
				x.ID, x.Source = id, source
			}
			out = append(out, x)
		}
	}
	slices.SortStableFunc(out, func(a, b model.Session) int { return strings.Compare(a.Folder+"/"+a.Name, b.Folder+"/"+b.Name) })
	return out, nil
}

func (s *Store) holdsFound(folder string) bool {
	list, _ := s.found()
	return slices.ContainsFunc(list, func(x model.Session) bool {
		return x.Folder == folder || strings.HasPrefix(x.Folder, folder+"/")
	})
}

// override remembers how a session differs from what its connection has found.
func (s *Store) override(v model.Session) error {
	v.Folder = cleanFolder(v.Folder)
	return s.foundFile(func(f *foundFile) error {
		for _, x := range f.By[v.Source].Sessions {
			if x.ID != v.ID {
				continue
			}
			d := difference(fields(x), fields(v))
			if len(d) == 0 {
				delete(f.Changes, v.ID)
				return nil
			}
			b, err := json.Marshal(d)
			f.Changes[v.ID] = b
			return err
		}
		return errors.New("this session does not exist any more")
	})
}

func fields(v model.Session) (m map[string]any) {
	b, _ := json.Marshal(v)
	json.Unmarshal(b, &m)
	return m
}

// difference is a merge patch (RFC 7396) that turns a into b.
func difference(a, b map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range b {
		x, y := a[k], v
		mx, ok1 := x.(map[string]any)
		my, ok2 := y.(map[string]any)
		if ok1 && ok2 {
			if d := difference(mx, my); len(d) > 0 {
				out[k] = d
			}
		} else if !reflect.DeepEqual(x, y) {
			out[k] = y
		}
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			out[k] = nil
		}
	}
	return out
}

func patch(m, p map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	for k, v := range p {
		switch v := v.(type) {
		case nil:
			delete(m, k)
		case map[string]any:
			inner, _ := m[k].(map[string]any)
			m[k] = patch(inner, v)
		default:
			m[k] = v
		}
	}
	return m
}

func merge(x model.Session, change json.RawMessage) model.Session {
	var p map[string]any
	if json.Unmarshal(change, &p) != nil {
		return x
	}
	b, err := json.Marshal(patch(fields(x), p))
	if err != nil {
		return x
	}
	var out model.Session
	if json.NewDecoder(bytes.NewReader(b)).Decode(&out) != nil {
		return x
	}
	return out
}
