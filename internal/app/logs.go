package app

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/fonts"
	"github.com/argentumseven/gigaputty/internal/store"
)

// LogFile is a file that the output of a session was written to.
type LogFile struct {
	Path    string    `json:"path"`
	Session string    `json:"session"`
	Time    time.Time `json:"time"` // of the last line
	Size    int64     `json:"size"`
	Open    bool      `json:"open"` // is being written
}

// Logs lists the session logs that are still there, the latest first, and how
// large the activity log is.
type Logs struct {
	Files    []LogFile `json:"files"`
	Activity int64     `json:"activity"`
	Folder   string    `json:"folder"`
}

// logFolder is where logs go when their name is not a full path.
func (a *App) logFolder() string {
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("GIGAPUTTY_HOME") == "" {
		return filepath.Join(home, "GigaPuTTY logs")
	}
	return filepath.Join(a.store.Dir, "logs")
}

func (a *App) Logs() (Logs, error) {
	out := Logs{Files: []LogFile{}, Folder: a.logFolder()}
	for _, p := range []string{a.logFile(), a.logFile() + ".1"} {
		if i, err := os.Lstat(p); err == nil {
			out.Activity += i.Size()
		}
	}
	open := a.openLogs()
	list, err := a.store.LogFiles()
	for _, l := range list {
		if i, err := os.Lstat(l.Path); err == nil && i.Mode().IsRegular() {
			out.Files = append(out.Files, LogFile{l.Path, l.Session, i.ModTime(), i.Size(), open[l.Path]})
		}
	}
	slices.SortStableFunc(out.Files, func(x, y LogFile) int { return y.Time.Compare(x.Time) })
	return out, err
}

func (a *App) openLogs() map[string]bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := map[string]bool{}
	for _, t := range a.tabs {
		t.mu.Lock()
		if t.log != nil {
			m[t.log.Path] = true
		}
		t.mu.Unlock()
	}
	return m
}

// DeleteLogs deletes session logs, and returns how many. Only files that this
// program has written are deleted, whatever is asked for, and none that is
// being written.
func (a *App) DeleteLogs(paths []string) (int, error) {
	open := a.openLogs()
	n := 0
	var failed []string
	err := a.store.EditLogFiles(func(list []store.LogFile) []store.LogFile {
		return slices.DeleteFunc(list, func(l store.LogFile) bool {
			if !slices.Contains(paths, l.Path) || open[l.Path] {
				return false
			}
			i, err := os.Lstat(l.Path)
			if err == nil && !i.Mode().IsRegular() {
				return true // something else took its place, which is not ours
			}
			if err == nil {
				err = os.Remove(l.Path)
				if err == nil {
					n++
					os.Remove(filepath.Dir(l.Path)) // the folder of the session, when nothing is left in it
				}
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				failed = append(failed, filepath.Base(l.Path))
				return false
			}
			return true
		})
	})
	if err == nil && failed != nil {
		err = errors.New("could not delete " + strings.Join(failed, ", "))
	}
	return n, err
}

// ClearActivity empties the log of what was done with other tools.
func (a *App) ClearActivity() error {
	a.links.logMu.Lock()
	defer a.links.logMu.Unlock()
	for _, p := range []string{a.logFile() + ".1", a.logFile()} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return a.changed("activity", nil)
}

// Fonts lists the installed fonts that suit a terminal.
func (a *App) Fonts() []string { return fonts.Monospaced() }
