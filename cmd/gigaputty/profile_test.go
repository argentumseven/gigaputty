package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortableProfile(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("GIGAPUTTY_HOME", "alternative")
	for arg, expected := range map[string]string{"explicit": "explicit", "": "alternative"} {
		want, err := filepath.Abs(expected)
		if err != nil {
			t.Fatal(err)
		}
		dir, err := profile(arg)
		if err != nil || !filepath.IsAbs(dir) {
			t.Fatalf("profile(%q) = %q, %v", arg, dir, err)
		}
		// EvalSymlinks can expand a short Windows temporary directory name.
		expectedInfo, err := os.Stat(want)
		if err != nil {
			t.Fatal(err)
		}
		actualInfo, err := os.Stat(dir)
		if err != nil || !os.SameFile(expectedInfo, actualInfo) {
			t.Fatalf("profile(%q) = %q, want directory %q, %v", arg, dir, want, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("profile probe left files: %v, %v", entries, err)
		}
	}
	if err := os.WriteFile("file", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := profile(filepath.Join("file", "blocked")); err == nil {
		t.Fatal("unwritable profile silently redirected")
	}
}

func TestExclusiveNativeWindow(t *testing.T) {
	dir := t.TempDir()
	release, err := lockProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if unlock, err := lockProfile(dir); err == nil {
		unlock()
		release()
		t.Fatal("two windows acquired the same profile")
	}
	release()
	unlock, err := lockProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	unlock()
}
