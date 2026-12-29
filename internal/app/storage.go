package app

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/store"
)

// Kept is one kind of thing that the program has left on this computer.
type Kept struct {
	ID    string `json:"id"`
	Path  string `json:"path"`
	Count int    `json:"count"`
	Size  int64  `json:"size"`
	Next  bool   `json:"next,omitempty"` // it is emptied at the next start
}

// Kept lists everything that the program has left on this computer. What the
// user has put somewhere, such as key files or revocation lists, is not part of
// it: the program only reads those.
func (a *App) Kept() ([]Kept, error) {
	dir := a.store.Dir
	in := func(names ...string) (n int64) {
		for _, name := range names {
			n += sizeOf(filepath.Join(dir, name))
		}
		return n
	}
	out := []Kept{}
	add := func(id, path string, count int, size int64) {
		out = append(out, Kept{ID: id, Path: path, Count: count, Size: size})
	}

	logs, err := a.Logs()
	if err != nil {
		return nil, err
	}
	var size int64
	for _, l := range logs.Files {
		size += l.Size
	}
	add("logs", logs.Folder, len(logs.Files), size)
	entries, _ := a.ActivityLog(1 << 30)
	configs := a.configFiles()
	size = 0
	for _, p := range configs {
		size += sizeOf(p)
	}
	add("configs", a.configFolder(), len(configs), size)
	add("activity", a.logFile(), len(entries), logs.Activity)
	crashes := a.crashes()
	size = 0
	for _, p := range crashes {
		size += sizeOf(p)
	}
	add("crashes", dir, len(crashes), size)
	hosts, _ := a.hosts.List()
	add("hosts", a.hosts.Path, len(hosts), sizeOf(a.hosts.Path))
	authorities, _ := a.hosts.ListX509()
	add("authorities", a.hosts.Authorities, len(authorities), sizeOf(a.hosts.Authorities))
	secrets, _ := a.SavedSecrets()
	add("vault", filepath.Join(dir, "vault.json"), len(secrets), in("vault.json"))
	tree, _ := a.store.Sessions()
	add("sessions", filepath.Join(dir, "sessions.json"), len(tree.Sessions), in("sessions.json", "credentials.json"))
	saved, _ := disk.Glob(a.memory.saved.Dir, "*.sealed")
	add("commands", a.memory.saved.Dir, len(saved), sizeOf(a.memory.saved.Dir))
	add("recent", filepath.Join(dir, "state.json"), len(a.store.Recent()), in("state.json"))
	add("other", dir, 0, in("settings.json", "buttons.json", "snippets.json", "triggers.json", "automation.json", "found.json", "logs.json", "configs.json", "highlight"))
	if p := a.pythonDir(); isFile(venvPython(p)) {
		n, _ := disk.Glob(p, "*/*/site-packages/*.dist-info")
		m, _ := disk.Glob(p, "Lib/site-packages/*.dist-info")
		add("python", p, len(n)+len(m), sizeOf(p))
	}
	scripts := or(a.settings().ScriptDir, filepath.Join(dir, "scripts"))
	add("scripts", scripts, countFiles(scripts), sizeOf(scripts))
	if p := filepath.Join(dir, "shared"); countFiles(p) > 0 {
		add("shared", p, countFiles(p), sizeOf(p))
	}
	cache := filepath.Join(dir, cacheFolder)
	add("window", cache, countFiles(cache), sizeOf(cache))
	out[len(out)-1].Next = isFile(cache + ".clear")
	return out, nil
}

// ClearKept empties one of them. The others have pages of their own, where what
// is in them can be looked at first.
func (a *App) ClearKept(id string) error {
	switch id {
	case "activity":
		return a.ClearActivity()
	case "crashes":
		for _, p := range a.crashes() {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	case "recent":
		return a.changed("recent", a.store.SetUIState("recent", nil))
	case "commands":
		return a.PurgeAllCommands()
	case "window":
		// The window has files open there for as long as the program runs.
		return os.WriteFile(filepath.Join(a.store.Dir, cacheFolder+".clear"), nil, 0o600)
	}
	return errors.New("this cannot be emptied here")
}

// cacheFolder holds what the window can always make again: the list of the
// installed fonts and, on Linux, what the graphics driver prepares.
const cacheFolder = "cache"

// CacheFolder returns that folder, and empties it first if the user has asked
// for that. It must be called before the window is there. Earlier versions had
// a web view with a folder of its own, which nothing needs any more.
func CacheFolder(dir string) string {
	os.RemoveAll(filepath.Join(dir, "webview"))
	os.Remove(filepath.Join(dir, "webview.clear"))
	p := filepath.Join(dir, cacheFolder)
	if isFile(p + ".clear") {
		if err := os.RemoveAll(p); err == nil {
			os.Remove(p + ".clear")
		}
	}
	return p
}

func (a *App) crashes() []string {
	all, _ := disk.Glob(a.store.Dir, "crash-*.log")
	return all
}

func sizeOf(path string) (n int64) {
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

func countFiles(path string) (n int) {
	filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			n++
		}
		return nil
	})
	return n
}

// keepTidy removes what nobody would miss, soon after the start and then once
// a day.
func (a *App) keepTidy() {
	wait := 5 * time.Second
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
			a.tidy(time.Now())
			wait = 24 * time.Hour
		}
	}
}

// leftover is a file of ours that was being replaced when the program or the
// computer stopped.
var leftover = regexp.MustCompile(`^.+\.(json|ini|pem|known_hosts|sealed)\.\d+\.tmp$|^known_hosts\.\d+\.tmp$|^.+\.(json|ini|pem|sealed)\.lock$|^known_hosts\.lock$`)

func (a *App) tidy(now time.Time) {
	for _, dir := range []string{a.store.Dir, a.hosts.Authorities, filepath.Join(a.store.Dir, "highlight"), filepath.Join(a.store.Dir, "highlight", "keywords"), a.memory.saved.Dir} {
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if i, err := f.Info(); err == nil && i.Mode().IsRegular() && leftover.MatchString(f.Name()) && now.Sub(i.ModTime()) > 24*time.Hour {
				path := filepath.Join(dir, f.Name())
				if strings.HasSuffix(f.Name(), ".lock") {
					disk.CleanLock(path)
				} else {
					os.Remove(path)
				}
			}
		}
	}
	a.tidyCommands(now)
	list, _ := a.store.LogFiles()
	var old, gone []string
	days := a.settings().KeepLogDays
	for _, l := range list {
		i, err := os.Lstat(l.Path)
		switch {
		case errors.Is(err, fs.ErrNotExist) && deleted(l.Path):
			gone = append(gone, l.Path)
		case err == nil && days > 0 && now.Sub(i.ModTime()) > time.Duration(days)*24*time.Hour:
			old = append(old, l.Path)
		}
	}
	if gone != nil {
		a.store.EditLogFiles(func(list []store.LogFile) []store.LogFile {
			return slices.DeleteFunc(list, func(l store.LogFile) bool { return slices.Contains(gone, l.Path) })
		})
	}
	if old != nil {
		n, _ := a.DeleteLogs(old)
		text := fmt.Sprintf("%d old logs were deleted, as the settings say", n)
		if n == 1 {
			text = "One old log was deleted, as the settings say"
		}
		if n > 0 {
			a.shell.Emit("notice", map[string]string{"text": text})
		}
	}
}

// deleted tells a file that was deleted from one whose disk or share is not
// there at the moment: its folder must still be there.
func deleted(path string) bool {
	i, err := os.Stat(filepath.Dir(path))
	return err == nil && i.IsDir()
}
