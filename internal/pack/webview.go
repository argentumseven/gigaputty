package main

// Build-time only. The desktop never installs or fetches a web view.
// WebView2.Runtime on NuGet is a third-party split of Microsoft's fixed
// version. Pin the complete archives, extract only runtime content, and
// verify Microsoft signatures in the Windows CI job before running the UI.

import (
	"archive/zip"
	"debug/pe"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const webviewVersion = "159.0.4402.78"

var webviewHashes = map[string]string{
	"x64":        "b98b1508dc2c4f66bed92102896ce8b162f1e5cac57d828ad2f9efe6d88e7ad7",
	"x64.core":   "e22b5c82c7fce18f00de7396d751e4e6683f130f7e0fcbe2f36743a8a8809f15",
	"arm64":      "03e84d24b99c0f09456663b2f5b22ce261df6e05bce4e0e1807fe0fa50196b1b",
	"arm64.core": "b4a92a69a723ae0093d2f71f706b2659ad1bfc6572a3e1a2450cdee16c8721cf",
	"locales":    "1a332d24f5f11ed3570e13106abf24a7f933c057aea983f82aec2288a3b4089a",
}

func webview(out, arch, cache string) ([]part, error) {
	cpu := map[string]string{"amd64": "x64", "arm64": "arm64"}[arch]
	if cpu == "" {
		return nil, fmt.Errorf("no fixed web view for %s", arch)
	}
	offline := cache != ""
	if !offline {
		cache = filepath.Join("dist", ".runtime-cache")
		if err := os.MkdirAll(cache, 0o700); err != nil {
			return nil, err
		}
	}
	root := filepath.Join(out, "webview2")
	var parts []part
	for _, key := range []string{cpu, cpu + ".core", "locales"} {
		id := "webview2.runtime." + key
		file := id + "." + webviewVersion + ".nupkg"
		path := filepath.Join(cache, file)
		hash := webviewHashes[key]
		if _, err := os.Stat(path); os.IsNotExist(err) && !offline {
			url := "https://api.nuget.org/v3-flatcontainer/" + id + "/" + webviewVersion + "/" + file
			if err := fetchRuntime(url, path, hash); err != nil {
				return nil, err
			}
		}
		if err := verifyRuntime(path, hash); err != nil {
			return nil, err
		}
		if err := unpackRuntime(path, root, key); err != nil {
			return nil, err
		}
		parts = append(parts, part{name: id, version: webviewVersion, kind: "nuget", sha256: hash, dir: root})
	}
	want := map[string]uint16{"x64": pe.IMAGE_FILE_MACHINE_AMD64, "arm64": pe.IMAGE_FILE_MACHINE_ARM64}[cpu]
	for _, filename := range []string{"msedgewebview2.exe", "msedge.dll", "EBWebView/" + cpu + "/EmbeddedBrowserWebView.dll"} {
		f, err := pe.Open(filepath.Join(root, filename))
		if err != nil {
			return nil, err
		}
		f.Close()
		if f.Machine != want {
			return nil, fmt.Errorf("wrong architecture for %s", filename)
		}
	}
	return parts, nil
}

func verifyRuntime(path, digest string) error {
	got, err := sha(path)
	if err != nil {
		return err
	}
	if got != digest {
		return fmt.Errorf("wrong SHA-256 for %s", path)
	}
	return nil
}

func fetchRuntime(url, path, digest string) error {
	c := &http.Client{Timeout: 10 * time.Minute}
	r, err := c.Get(url)
	if err != nil {
		return err
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: %s", url, r.Status)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".nupkg-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, io.LimitReader(r.Body, 300<<20))
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := verifyRuntime(f.Name(), digest); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func unpackRuntime(path, root, key string) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, "contentFiles/any/any/WebView2/")
		switch {
		case f.Name == "LICENSE.txt" && (key == "x64" || key == "arm64"):
			name = "LICENSE.txt"
		case !ok || f.FileInfo().IsDir():
			continue
		case key == "locales" && name == "Locales/en-US.pak":
			continue // already in the architecture-specific package
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:") || !f.Mode().IsRegular() {
			return fmt.Errorf("invalid runtime file %q", f.Name)
		}
		rel, err := filepath.Localize(name)
		if err != nil {
			return err
		}
		dst := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		src, err := f.Open()
		if err != nil {
			return err
		}
		err = writeRuntimeFile(dst, src)
		src.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func writeRuntimeFile(path string, src io.Reader) error {
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	return err
}
