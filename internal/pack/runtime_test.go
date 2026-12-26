package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestKeepProfilesOutOfPackages(t *testing.T) {
	t.Chdir(t.TempDir())
	out := filepath.Join("dist", "gigaputty-1-windows-amd64")
	dir := filepath.Join(out, "gigaputty-data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := pack("windows", "amd64", "1"); err == nil || !strings.Contains(err.Error(), "existing profile") {
		t.Fatalf("overwrote a profile: %v", err)
	}
	for _, asZip := range []bool{false, true} {
		if _, err := archive(out, asZip); err == nil {
			t.Fatalf("included profile in archive, zip=%t", asZip)
		}
	}
	if entries, err := os.ReadDir("dist"); err != nil || len(entries) != 1 {
		t.Fatalf("partial archives: %v, %v", entries, err)
	}
}

func TestArchivesRejectLinks(t *testing.T) {
	base := t.TempDir()
	out := filepath.Join(base, "program")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "outside")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(out, "copy")); err != nil {
		t.Skipf("cannot create a test link: %v", err)
	}
	for _, asZip := range []bool{false, true} {
		if _, err := archive(out, asZip); err == nil {
			t.Fatalf("archive followed link, zip=%t", asZip)
		}
	}
}

// The copy of the README in a package has no links to files that are not there.
func TestReadmeWithoutPictures(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range regexp.MustCompile(`\]\(((?:docs/images|download)/[^)]+)\)`).FindAllStringSubmatch(string(b), -1) {
		if _, err := os.Stat(filepath.Join("..", "..", link[1])); err != nil {
			t.Error(err)
		}
	}
	got := string(offline(b))
	if strings.Contains(got, "docs/images") || strings.Contains(got, "download/") || strings.Contains(got, "web -->") {
		t.Error("the downloads or the pictures are still there")
	}
	if !strings.HasPrefix(got, "# GigaPuTTY\n") || !strings.Contains(got, "## Offline use") {
		t.Error("too much is gone")
	}
}
