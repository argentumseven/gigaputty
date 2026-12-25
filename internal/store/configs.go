package store

import (
	"slices"
	"time"
)

// ConfigFile is where the configuration of a device was saved the last time.
type ConfigFile struct {
	ID       string    `json:"id"` // of the session, or its address
	Commands string    `json:"commands"`
	Path     string    `json:"path"`
	At       time.Time `json:"at"`
}

const maxConfigFiles = 2000

func (s *Store) ConfigFiles() ([]ConfigFile, error) { return items[ConfigFile](s, fileConfigs) }

// ConfigFile returns nil when there was none.
func (s *Store) ConfigFile(id string) (*ConfigFile, error) {
	list, err := s.ConfigFiles()
	if i := slices.IndexFunc(list, func(c ConfigFile) bool { return c.ID == id }); i >= 0 {
		return &list[i], err
	}
	return nil, err
}

func (s *Store) SaveConfigFile(c ConfigFile) error {
	l := list[ConfigFile]{}
	return update(s, fileConfigs, &l, func() error {
		l.Items = slices.DeleteFunc(l.Items, func(x ConfigFile) bool { return x.ID == c.ID })
		l.Items = append(l.Items, c)
		l.Items = l.Items[max(0, len(l.Items)-maxConfigFiles):]
		return nil
	})
}
