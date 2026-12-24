// Command pack builds the program for this or another system:
//
//	go run ./internal/pack [-os windows] [-arch amd64] [-version 1.0.0]
//
// It builds the user interface, adds the icon and the version and leaves an
// archive in dist/. Windows can be built from every system. Linux and macOS
// need their own system because the window uses its libraries.
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"flag"
	"fmt"
	"image/png"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

const pkg = "github.com/argentumseven/gigaputty"

func main() {
	log.SetFlags(0)
	goos := flag.String("os", runtime.GOOS, "windows, linux or darwin")
	arch := flag.String("arch", runtime.GOARCH, "amd64 or arm64")
	ver := flag.String("version", "0.1.0", "version")
	skip := flag.Bool("skip-ui", false, "keep the user interface that is built already")
	flag.Parse()
	if err := pack(*goos, *arch, strings.TrimPrefix(*ver, "v"), *skip); err != nil {
		log.Fatal(err)
	}
}

func run(env []string, dir, name string, args ...string) error {
	log.Printf("%s %s", name, strings.Join(args, " "))
	c := exec.Command(name, args...)
	c.Dir, c.Stdout, c.Stderr, c.Env = dir, os.Stdout, os.Stderr, append(os.Environ(), env...)
	return c.Run()
}

func pack(goos, arch, ver string, skip bool) error {
	if !skip {
		npm := "npm"
		if runtime.GOOS == "windows" {
			npm = "npm.cmd"
		}
		if err := run(nil, "frontend", npm, "ci", "--no-audit", "--no-fund"); err != nil {
			return err
		}
		if err := run(nil, "frontend", npm, "run", "build"); err != nil {
			return err
		}
	}
	out := filepath.Join("dist", fmt.Sprintf("gigaputty-%s-%s-%s", ver, goos, arch))
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	ldflags := "-s -w -X " + pkg + "/internal/app.Version=" + ver
	tags, exe, cgo := "desktop,production", filepath.Join(out, "gigaputty"), "1"
	switch goos {
	case "windows":
		exe, cgo = filepath.Join(out, "GigaPuTTY.exe"), "0"
		ldflags += " -H windowsgui"
		syso := filepath.Join("cmd", "gigaputty", "rsrc_windows_"+arch+".syso")
		defer os.Remove(syso)
		if err := resources(syso, arch, ver); err != nil {
			return err
		}
	case "linux":
		tags += ",webkit2_41"
	case "darwin":
		app := filepath.Join(out, "GigaPuTTY.app", "Contents")
		for _, d := range []string{"MacOS", "Resources"} {
			if err := os.MkdirAll(filepath.Join(app, d), 0o755); err != nil {
				return err
			}
		}
		exe = filepath.Join(app, "MacOS", "gigaputty")
		if err := os.WriteFile(filepath.Join(app, "Info.plist"), fmt.Appendf(nil, plist, ver, ver), 0o644); err != nil {
			return err
		}
		if err := run(nil, "", "sips", "-s", "format", "icns", "build/icon.png", "--out", filepath.Join(app, "Resources", "icon.icns")); err != nil {
			return err
		}
	}
	env := []string{"GOOS=" + goos, "GOARCH=" + arch, "CGO_ENABLED=" + cgo}
	if goos == "darwin" {
		env = append(env, "CGO_LDFLAGS=-framework UniformTypeIdentifiers")
	}
	if err := run(env, "", "go", "build", "-trimpath", "-tags", tags, "-ldflags", ldflags, "-o", exe, "./cmd/gigaputty"); err != nil {
		return err
	}
	if goos == "darwin" {
		// Without a signature macOS on ARM refuses to start the program.
		if err := run(nil, "", "codesign", "--force", "--deep", "--sign", "-", filepath.Join(out, "GigaPuTTY.app")); err != nil {
			return err
		}
	}
	extra := map[string]string{"README.md": "README.md"}
	if goos == "linux" {
		extra["build/icon.png"], extra["build/gigaputty.desktop"] = "gigaputty.png", "gigaputty.desktop"
	}
	for src, dst := range extra {
		if err := copyFile(src, filepath.Join(out, dst)); err != nil {
			return err
		}
	}
	name, err := archive(out, goos != "linux")
	if err != nil {
		return err
	}
	log.Print("built ", name)
	return nil
}

// resources writes the icon, the version and the manifest for Windows.
func resources(path, arch, ver string) error {
	f, err := os.Open("build/icon.png")
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	icon, err := winres.NewIconFromResizedImage(img, nil)
	if err != nil {
		return err
	}
	rs := &winres.ResourceSet{}
	// The window takes its icon from number 3.
	if err := rs.SetIcon(winres.ID(3), icon); err != nil {
		return err
	}
	rs.SetManifest(winres.AppManifest{
		Description: "GigaPuTTY", ExecutionLevel: winres.AsInvoker, DPIAwareness: winres.DPIPerMonitorV2,
		UseCommonControlsV6: true, LongPathAware: true, Compatibility: winres.Win10AndAbove,
	})
	vi := version.Info{}
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for k, v := range map[string]string{"ProductName": "GigaPuTTY", "FileDescription": "GigaPuTTY terminal", "FileVersion": ver, "ProductVersion": ver, "OriginalFilename": "GigaPuTTY.exe"} {
		if err := vi.Set(version.LangDefault, k, v); err != nil {
			return err
		}
	}
	rs.SetVersionInfo(vi)
	o, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := rs.WriteObject(o, winres.Arch(arch)); err != nil {
		o.Close()
		return err
	}
	return o.Close()
}

func copyFile(src, dst string) error {
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, b, 0o644)
}

// archive packs a folder. A zip for Windows and macOS, a tar for Linux.
func archive(dir string, asZip bool) (string, error) {
	name := dir + ".tar.gz"
	if asZip {
		name = dir + ".zip"
	}
	f, err := os.Create(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var add func(rel string, i os.FileInfo) (io.Writer, error)
	var done []func() error
	if asZip {
		z := zip.NewWriter(f)
		done = append(done, z.Close)
		add = func(rel string, i os.FileInfo) (io.Writer, error) {
			h, err := zip.FileInfoHeader(i)
			if err != nil {
				return nil, err
			}
			h.Name, h.Method = rel, zip.Deflate
			return z.CreateHeader(h)
		}
	} else {
		g := gzip.NewWriter(f)
		t := tar.NewWriter(g)
		done = append(done, t.Close, g.Close)
		add = func(rel string, i os.FileInfo) (io.Writer, error) {
			return t, t.WriteHeader(&tar.Header{Name: rel, Size: i.Size(), Mode: int64(i.Mode().Perm()), ModTime: time.Now(), Typeflag: tar.TypeReg})
		}
	}
	err = filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(dir), p)
		if err != nil {
			return err
		}
		w, err := add(filepath.ToSlash(rel), i)
		if err != nil {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(w, src)
		return err
	})
	for _, fn := range done {
		if e := fn(); err == nil {
			err = e
		}
	}
	return name, err
}

const plist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>GigaPuTTY</string>
<key>CFBundleExecutable</key><string>gigaputty</string>
<key>CFBundleIdentifier</key><string>com.github.argentumseven.gigaputty</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleIconFile</key><string>icon</string>
<key>CFBundleVersion</key><string>%s</string>
<key>CFBundleShortVersionString</key><string>%s</string>
<key>LSMinimumSystemVersion</key><string>11.0</string>
<key>NSHighResolutionCapable</key><true/>
</dict></plist>
`
