package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultProfile(t *testing.T) {
	dir := t.TempDir()
	want := filepath.Join(dir, "gigaputty-data")
	for platform, name := range map[string]string{"linux": "gigaputty", "windows": "GigaPuTTY.exe", "darwin": "GigaPuTTY.app/Contents/MacOS/gigaputty"} {
		if got := beside(filepath.Join(dir, name), platform); got != want {
			t.Errorf("%s profile %q, want %q", platform, got, want)
		}
	}
	t.Setenv("GIGAPUTTY_HOME", dir)
	if got, err := DefaultDir(); err != nil || got != dir {
		t.Fatalf("override: %q, %v", got, err)
	}
}

func TestMoveProfile(t *testing.T) {
	base := t.TempDir()
	from, to := filepath.Join(base, "first copy"), filepath.Join(base, "new [copy]")
	s, err := Open(from)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(base, "logs", "chosen.log")
	for _, path := range []string{filepath.Join(from, "logs", "site", "test.log"), outside} {
		if err := s.AddLogFile(path, "session"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveConfigFile(ConfigFile{ID: "site", Path: filepath.Join(from, "configurations", "site.txt")}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	s, err = Open(to)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := s.LogFiles()
	if err != nil || len(logs) != 2 || logs[0].Path != filepath.Join(to, "logs", "site", "test.log") || logs[1].Path != outside {
		t.Fatalf("after move: %+v, %v", logs, err)
	}
	if err := s.AddLogFile(logs[0].Path, "new session"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LogFiles(); err != nil || len(got) != 2 || got[1].Session != "new session" {
		t.Fatalf("after edit: %+v %v", got, err)
	}
	c, err := s.ConfigFile("site")
	if err != nil || c == nil || c.Path != filepath.Join(to, "configurations", "site.txt") {
		t.Fatalf("after move: %+v, %v", c, err)
	}
	for _, unsafe := range []string{"logs/../outside", "logs//path", "other/file", "logs/."} {
		if _, err := s.resolvedPath(unsafe, "logs"); err == nil {
			t.Errorf("accepted %q", unsafe)
		}
	}
}
