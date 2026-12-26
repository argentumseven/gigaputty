package main

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixedRuntimeCache(t *testing.T) {
	cache, out := t.TempDir(), t.TempDir()
	if _, err := webview(out, "amd64", cache); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing package: %v", err)
	}
	file := filepath.Join(cache, "webview2.runtime.x64."+webviewVersion+".nupkg")
	if err := os.WriteFile(file, []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := webview(out, "amd64", cache); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("bad package: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, "webview2")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("wrote files before validation: %v", err)
	}
}

func TestRejectUnsafeRuntimePaths(t *testing.T) {
	for _, name := range []string{"../escape", "/escape", "a\\escape", "C:escape"} {
		dir := t.TempDir()
		f, err := os.Create(filepath.Join(dir, "bad.nupkg"))
		if err != nil {
			t.Fatal(err)
		}
		w := zip.NewWriter(f)
		if _, err := w.Create("contentFiles/any/any/WebView2/" + name); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if err := unpackRuntime(f.Name(), filepath.Join(dir, "webview2"), "x64"); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}

func TestKeepProfilesOutOfPackages(t *testing.T) {
	t.Chdir(t.TempDir())
	out := filepath.Join("dist", "gigaputty-1-windows-amd64")
	dir := filepath.Join(out, "gigaputty-data")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := pack("windows", "amd64", "1", true, t.TempDir()); err == nil || !strings.Contains(err.Error(), "existing profile") {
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
