package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/store"
)

func TestKept(t *testing.T) {
	a, _ := open(t)
	if err := os.WriteFile(filepath.Join(a.store.Dir, "crash-1.log"), []byte("oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.store.SetUIState("recent", json.RawMessage(`[{"id":"x"}]`))
	kept := func(id string) Kept {
		t.Helper()
		l, err := a.Kept()
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(l, func(k Kept) bool { return k.ID == id })
		if i < 0 {
			t.Fatalf("%s is not listed", id)
		}
		return l[i]
	}
	if k := kept("crashes"); k.Count != 1 || k.Size != 4 {
		t.Fatal(k)
	}
	for _, id := range []string{"crashes", "recent", "activity"} {
		if err := a.ClearKept(id); err != nil {
			t.Fatal(id, err)
		}
		if k := kept(id); k.Count != 0 {
			t.Fatal(k)
		}
	}
	// What has a page of its own is not emptied without being looked at.
	for _, id := range []string{"sessions", "vault", "hosts", "../x"} {
		if a.ClearKept(id) == nil {
			t.Fatal(id, "was emptied")
		}
	}
}

func TestCacheFolder(t *testing.T) {
	a, _ := open(t)
	dir := a.store.Dir
	p, old := filepath.Join(dir, "cache", "x"), filepath.Join(dir, "webview", "x")
	os.MkdirAll(p, 0o700)
	os.MkdirAll(old, 0o700)
	if CacheFolder(dir) != filepath.Dir(p) || !isFolder(p) {
		t.Fatal("it was emptied without being asked")
	}
	if isFolder(filepath.Dir(old)) {
		t.Fatal("the folder of earlier versions is left")
	}
	if err := a.ClearKept("window"); err != nil {
		t.Fatal(err)
	}
	if CacheFolder(dir); isFolder(p) || isFile(filepath.Join(dir, "cache.clear")) {
		t.Fatal("it was not emptied")
	}
	os.MkdirAll(p, 0o700)
	if CacheFolder(dir); !isFolder(p) {
		t.Fatal("it was emptied twice")
	}
}

func isFolder(p string) bool { i, err := os.Stat(p); return err == nil && i.IsDir() }

func TestTidy(t *testing.T) {
	a, _ := open(t)
	now := time.Now()
	logs := t.TempDir()
	away := filepath.Join(logs, "share")
	os.Mkdir(away, 0o700)
	file := func(path string, days int) string {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		at := now.Add(-time.Duration(days) * 24 * time.Hour)
		os.Chtimes(path, at, at)
		return path
	}
	dir := a.store.Dir
	junk := []string{file(filepath.Join(dir, "vault.json.123.tmp"), 3), file(filepath.Join(dir, "sessions.json.lock"), 3), file(filepath.Join(dir, "known_hosts.77.tmp"), 3)}
	mine := []string{file(filepath.Join(dir, "vault.json.9.tmp"), 0), file(filepath.Join(dir, "notes.tmp"), 300), file(filepath.Join(dir, "my.lock"), 300), file(filepath.Join(logs, "never-ours.log"), 900)}
	old, young, gone := file(filepath.Join(logs, "old.log"), 91), file(filepath.Join(logs, "young.log"), 89), filepath.Join(logs, "gone.log")
	far := filepath.Join(away, "far.log")
	a.store.EditLogFiles(func([]store.LogFile) []store.LogFile {
		return []store.LogFile{{Path: old}, {Path: young}, {Path: gone}, {Path: far}}
	})
	os.Remove(away) // a share that is not connected now
	index := func() string {
		l, _ := a.store.LogFiles()
		var s []string
		for _, f := range l {
			s = append(s, strings.TrimSuffix(filepath.Base(f.Path), ".log"))
		}
		return strings.Join(s, " ")
	}

	a.tidy(now)
	for _, p := range junk {
		if isFile(p) {
			t.Error(p, "is still there")
		}
	}
	for _, p := range append(mine, old, young) {
		if !isFile(p) {
			t.Error(p, "was deleted")
		}
	}
	if got := index(); got != "old young far" {
		t.Fatal(got)
	}

	s := a.settings()
	s.KeepLogDays = 90
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	if isFile(old) || !isFile(young) || !isFile(mine[3]) || index() != "young far" {
		t.Fatal(isFile(old), isFile(young), isFile(mine[3]), index())
	}
}
