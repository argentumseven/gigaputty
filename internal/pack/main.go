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
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	ver := flag.String("version", "0.1.20", "version")
	flag.Parse()
	if err := pack(*goos, *arch, strings.TrimPrefix(*ver, "v")); err != nil {
		log.Fatal(err)
	}
}

func run(env []string, dir, name string, args ...string) error {
	log.Printf("%s %s", name, strings.Join(args, " "))
	c := exec.Command(name, args...)
	c.Dir, c.Stdout, c.Stderr, c.Env = dir, os.Stdout, os.Stderr, append(os.Environ(), env...)
	return c.Run()
}

func pack(goos, arch, ver string) error {
	if !filepath.IsLocal(ver) || strings.ContainsAny(ver+arch+goos, `/\:`) || strings.TrimSpace(ver) == "" {
		return fmt.Errorf("invalid package target")
	}
	out := filepath.Join("dist", fmt.Sprintf("gigaputty-%s-%s-%s", ver, goos, arch))
	// People may have run the previous portable build right here.
	if _, err := os.Lstat(filepath.Join(out, "gigaputty-data")); !os.IsNotExist(err) {
		return fmt.Errorf("refusing to replace %s with an existing profile. Move the previous folder first", out)
	}
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	// Keep function names in the Windows program, so that anyone who examines it
	// can match what it does to this source.
	strip := "-s -w"
	if goos == "windows" {
		strip = "-w"
	}
	ldflags := strip + " -X " + pkg + "/internal/app.Version=" + ver
	tags, exe, cgo := "novulkan", filepath.Join(out, "gigaputty"), "1"
	switch goos {
	case "windows":
		exe, cgo = filepath.Join(out, "GigaPuTTY.exe"), "0"
		ldflags += " -H windowsgui"
		syso := filepath.Join("cmd", "gigaputty", "rsrc_windows_"+arch+".syso")
		defer os.Remove(syso)
		if err := resources(syso, arch, ver); err != nil {
			return err
		}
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
		if err := macIcon(filepath.Join(app, "Resources", "icon.icns")); err != nil {
			return err
		}
	}
	env := []string{"GOOS=" + goos, "GOARCH=" + arch, "CGO_ENABLED=" + cgo}
	if err := run(env, "", "go", "build", "-trimpath", "-tags", tags, "-ldflags", ldflags, "-o", exe, "./cmd/gigaputty"); err != nil {
		return err
	}
	if goos == "darwin" {
		// Without a signature macOS on ARM refuses to start the program.
		if err := run(nil, "", "codesign", "--force", "--deep", "--sign", "-", filepath.Join(out, "GigaPuTTY.app")); err != nil {
			return err
		}
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(out, "README.md"), offline(readme), 0o644); err != nil {
		return err
	}
	if err := copyFile("LICENSE", filepath.Join(out, "LICENSE")); err != nil {
		return err
	}
	extra := map[string]string{}
	if goos == "linux" {
		extra["build/icon.png"], extra["build/gigaputty.desktop"] = "gigaputty.png", "gigaputty.desktop"
	}
	for src, dst := range extra {
		if err := copyFile(src, filepath.Join(out, dst)); err != nil {
			return err
		}
	}
	list, err := parts(exe)
	if err != nil {
		return err
	}
	if goos == "linux" {
		extra, err := linuxRuntime(out)
		if err != nil {
			return err
		}
		list = append(list, extra...)
	}
	if err := licenses(filepath.Join(out, "LICENSES.txt"), list); err != nil {
		return err
	}
	if err := bill(filepath.Join(out, "sbom.cdx.json"), exe, ver, list); err != nil {
		return err
	}
	name, err := archive(out, goos != "linux")
	if err != nil {
		return err
	}
	sum, err := sha(name)
	if err != nil {
		return err
	}
	if err := os.WriteFile(name+".sha256", fmt.Appendf(nil, "%s  %s\n", sum, filepath.Base(name)), 0o644); err != nil {
		return err
	}
	log.Print("built ", name)
	return nil
}

// macIcon writes the icon in the sizes that macOS wants, as PNG images in one
// file.
func macIcon(path string) error {
	f, err := os.Open("build/icon.png")
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	if s := img.Bounds().Size(); s.X != 1024 || s.Y != 1024 {
		return fmt.Errorf("build/icon.png is %v, not 1024 by 1024", s)
	}
	var body bytes.Buffer
	for _, kind := range []string{"ic10", "ic09", "ic08", "ic07", "ic12", "ic11"} { // 1024, 512, 256, 128, 64, 32
		var b bytes.Buffer
		if err := png.Encode(&b, img); err != nil {
			return err
		}
		body.WriteString(kind)
		binary.Write(&body, binary.BigEndian, uint32(8+b.Len()))
		body.Write(b.Bytes())
		img = half(img)
	}
	head := binary.BigEndian.AppendUint32([]byte("icns"), uint32(8+body.Len()))
	return os.WriteFile(path, append(head, body.Bytes()...), 0o644)
}

// half shrinks an image to half its size.
func half(img image.Image) image.Image {
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx()/2, b.Dy()/2))
	for y := range b.Dy() / 2 {
		for x := range b.Dx() / 2 {
			var sum [4]uint32
			for i := range 4 {
				r, g, bl, a := img.At(b.Min.X+2*x+i%2, b.Min.Y+2*y+i/2).RGBA()
				for k, v := range [4]uint32{r, g, bl, a} {
					sum[k] += v
				}
			}
			out.SetRGBA(x, y, color.RGBA{uint8(sum[0] >> 10), uint8(sum[1] >> 10), uint8(sum[2] >> 10), uint8(sum[3] >> 10)})
		}
	}
	return out
}

// Gio loads IDI_APPLICATION from the executable for its Win32 window
// class. Explorer also uses this group because it is the only one.
func windowsIcon(rs *winres.ResourceSet) error {
	const idiApplication winres.ID = 32512
	f, err := os.Open("build/icon.png")
	if err != nil {
		return err
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		return err
	}
	// Include the small caption sizes for 100%, 125%, 150%, 175% and 200% DPI.
	icon, err := winres.NewIconFromResizedImage(img, []int{256, 64, 48, 40, 32, 28, 24, 20, 16})
	if err != nil {
		return err
	}
	return rs.SetIcon(idiApplication, icon)
}

// resources writes the icon, the version and the manifest for Windows.
func resources(path, arch, ver string) error {
	rs := &winres.ResourceSet{}
	if err := windowsIcon(rs); err != nil {
		return err
	}
	rs.SetManifest(winres.AppManifest{
		Description: "GigaPuTTY", ExecutionLevel: winres.AsInvoker, DPIAwareness: winres.DPIPerMonitorV2,
		UseCommonControlsV6: true, LongPathAware: true, Compatibility: winres.Win10AndAbove,
	})
	vi := version.Info{}
	vi.SetFileVersion(ver)
	vi.SetProductVersion(ver)
	for k, v := range map[string]string{"CompanyName": "argentumseven", "LegalCopyright": "Copyright 2026 argentumseven. Apache License 2.0.", "ProductName": "GigaPuTTY", "FileDescription": "GigaPuTTY terminal", "FileVersion": ver, "ProductVersion": ver, "OriginalFilename": "GigaPuTTY.exe"} {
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

// offline leaves out what only works on the project page: the downloads and the
// pictures. The copy in the package is read without a connection.
func offline(readme []byte) []byte {
	from, to := []byte("<!-- web -->\n"), []byte("<!-- /web -->\n\n")
	for {
		i := bytes.Index(readme, from)
		if i < 0 {
			return readme
		}
		n := bytes.Index(readme[i:], to)
		if n < 0 {
			return readme
		}
		readme = slices.Concat(readme[:i], readme[i+n+len(to):])
	}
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
	f, err := os.CreateTemp(filepath.Dir(name), ".archive-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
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
		if err != nil {
			return err
		}
		if strings.EqualFold(i.Name(), "gigaputty-data") || (!i.IsDir() && !i.Mode().IsRegular()) {
			return fmt.Errorf("refusing to package %s", p)
		}
		if i.IsDir() {
			return nil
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
	if err != nil {
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(f.Name(), name); err != nil {
		return "", err
	}
	return name, nil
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
