package store

import (
	"slices"
	"time"
)

const fileLogs = "logs.json"

// LogFile is a session log that was begun. The list is kept so that exactly
// these files can be deleted again, wherever the user has put them.
type LogFile struct {
	Path    string    `json:"path"`
	Session string    `json:"session"`
	Time    time.Time `json:"time"`
}

func (s *Store) LogFiles() ([]LogFile, error) { return items[LogFile](s, fileLogs) }

// AddLogFile remembers a log.
func (s *Store) AddLogFile(path, session string) error {
	return s.EditLogFiles(func(l []LogFile) []LogFile {
		l = slices.DeleteFunc(l, func(x LogFile) bool { return x.Path == path })
		return append(l, LogFile{path, session, time.Now()})
	})
}

func (s *Store) EditLogFiles(fn func([]LogFile) []LogFile) error {
	l := list[LogFile]{Items: []LogFile{}}
	return update(s, fileLogs, &l, func() error { l.Items = fn(l.Items); return nil })
}
