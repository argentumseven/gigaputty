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

func (s *Store) LogFiles() ([]LogFile, error) {
	logs, err := items[LogFile](s, fileLogs)
	if err != nil {
		return nil, err
	}
	if err := s.resolveLogs(logs); err != nil {
		return nil, err
	}
	return logs, nil
}

func (s *Store) resolveLogs(logs []LogFile) error {
	for i := range logs {
		path, err := s.resolvedPath(logs[i].Path, "logs")
		if err != nil {
			return err
		}
		logs[i].Path = path
	}
	return nil
}

// AddLogFile remembers a log.
func (s *Store) AddLogFile(path, session string) error {
	return s.EditLogFiles(func(l []LogFile) []LogFile {
		l = slices.DeleteFunc(l, func(x LogFile) bool { return x.Path == path })
		return append(l, LogFile{path, session, time.Now()})
	})
}

func (s *Store) EditLogFiles(fn func([]LogFile) []LogFile) error {
	l := list[LogFile]{Items: []LogFile{}}
	return update(s, fileLogs, &l, func() error {
		if err := s.resolveLogs(l.Items); err != nil {
			return err
		}
		l.Items = fn(l.Items)
		for i := range l.Items {
			l.Items[i].Path = s.storedPath(l.Items[i].Path, "logs")
		}
		return nil
	})
}
