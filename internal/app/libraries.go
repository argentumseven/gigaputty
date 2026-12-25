package app

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/store"
)

// Libraries of Python scripts. The program brings neither Python nor any
// library: scripts use the Python of this computer, and what they need goes
// into an environment of their own in the configuration folder. Libraries come
// from a folder of files and never from a network, so this works the same on a
// computer without one.

// PythonInfo is what scripts run with.
type PythonInfo struct {
	Path     string    `json:"path"`
	Version  string    `json:"version"`
	Problem  string    `json:"problem,omitempty"`
	Dir      string    `json:"dir"`             // where the libraries are
	Fetch    string    `json:"fetch,omitempty"` // gets files for this Python, on a computer with a connection
	Packages []Library `json:"packages"`
}

// Library is an installed library, or one that is about to be.
type Library struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Was      string   `json:"was,omitempty"` // the version that it replaces
	Wanted   bool     `json:"wanted"`        // chosen by the user, else needed by others
	NeededBy []string `json:"neededBy,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Author   string   `json:"author,omitempty"`
	Page     string   `json:"page,omitempty"`
	Hash     string   `json:"hash,omitempty"` // SHA-256 of the file
}

// LibraryPlan is what an installation would do. It is shown before, and then
// exactly these files are installed.
type LibraryPlan struct {
	ID     string    `json:"id"`
	Items  []Library `json:"items"`
	folder string
}

type libraries struct {
	mu   sync.Mutex // one change at a time
	plan *LibraryPlan
}

// pythonDir is where the libraries are. Windows moves what the Python of its
// store writes below AppData into a folder of that Python, and only the Python
// itself still sees it in the old place.
func (a *App) pythonDir() string {
	dir := filepath.Join(a.store.Dir, "python")
	if b, err := os.ReadFile(dir + ".moved"); err == nil && filepath.IsAbs(string(b)) {
		return string(b)
	}
	return dir
}

func venvPython(dir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, "Scripts", "python.exe")
	}
	return filepath.Join(dir, "bin", "python")
}

// scriptPython is the interpreter for scripts: the one with the libraries if
// there is one.
func (a *App) scriptPython() (string, error) {
	if p := venvPython(a.pythonDir()); isFile(p) {
		return p, nil
	}
	return a.pythonPath()
}

// runPython runs the interpreter without anything that could change it from
// outside: no PYTHON* variables, no folders of the user, not the current one.
func (a *App) runPython(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, append([]string{"-I", "-X", "utf8"}, args...)...)
	cmd.Dir = a.store.Dir
	hideWindow(cmd)
	var out, problems bytes.Buffer
	cmd.Stdout, cmd.Stderr = &limited{w: &out, n: 32 << 20}, &limited{w: &problems, n: 256 << 10}
	err := cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var e *exec.ExitError
	if errors.As(err, &e) && e.ExitCode() == 9009 { // the link that Windows has when there is no Python
		return nil, errors.New("Python is not installed. Windows only has a link to its store under this name")
	}
	if err != nil {
		return out.Bytes(), pipProblem(problems.String(), out.String(), err)
	}
	return out.Bytes(), nil
}

// aboutPython prints what a Python is. The C library is only of interest on
// Linux. Elsewhere Python looks for it in its own program file, and the one from
// the store of Windows cannot be opened.
const aboutPython = `import sys, sysconfig, platform
print('%d.%d.%d' % sys.version_info[:3])
print(sys.executable)
print(getattr(sys, '_base_executable', ''))
print(sysconfig.get_platform())
print(platform.libc_ver()[1] if sys.platform == 'linux' else '')
print(platform.mac_ver()[0] if sys.platform == 'darwin' else '')`

// pipProblem finds the line that says what went wrong.
func pipProblem(stderr, stdout string, err error) error {
	all := strings.Split(strings.ReplaceAll(stderr, "\r", ""), "\n")
	var say []string
	for _, l := range all {
		if l, ok := strings.CutPrefix(strings.TrimSpace(l), "ERROR: "); ok && !strings.HasPrefix(l, "Exception:") {
			say = append(say, l)
		}
	}
	text := strings.Join(say, "\n")
	switch {
	case strings.Contains(stderr+stdout, "ensurepip is not available"):
		return errors.New("this Python cannot make an environment of its own. On Debian and Ubuntu that is a package named python3-venv")
	case strings.Contains(text, "No matching distribution found") && strings.Contains(text, "from versions: none"):
		name := "A library"
		if m := regexp.MustCompile(`No matching distribution found for (\S+)`).FindStringSubmatch(text); m != nil {
			name = m[1]
		}
		return fmt.Errorf("%s is needed, but the folder has no file of it that fits this Python and this system", name)
	case text != "":
		return errors.New(text)
	}
	for i := len(all) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(all[i]); l != "" {
			return errors.New(l)
		}
	}
	return err
}

// Python tells which Python scripts use and what is installed for them. It
// stays on this computer.
func (a *App) Python() PythonInfo {
	i := PythonInfo{Dir: a.pythonDir(), Packages: []Library{}}
	var err error
	if i.Path, err = a.scriptPython(); err != nil {
		i.Problem = err.Error()
		return i
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	out, err := a.runPython(ctx, i.Path, "-c", aboutPython)
	l := strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n")
	if err != nil || len(l) < 6 {
		i.Problem = "Python does not start"
		if err != nil {
			i.Problem += ": " + err.Error()
		}
		return i
	}
	i.Version, i.Path = l[0], cmp.Or(l[2], l[1])
	i.Fetch = fetchCommand(i.Version, l[3], l[4], l[5])
	if isFile(venvPython(a.pythonDir())) {
		i.Packages, err = a.installed(ctx)
		if err != nil {
			i.Problem = err.Error()
		}
	}
	return i
}

// fetchCommand is what a computer with a connection runs to get files that fit
// this one.
func fetchCommand(version, system, libc, mac string) string {
	v := strings.Split(version, ".")
	if len(v) < 2 {
		return ""
	}
	at := strings.LastIndexAny(system, "-") + 1
	cpu := strings.ReplaceAll(system[at:], ".", "_")
	var fits []string
	switch {
	case strings.HasPrefix(system, "win"):
		fits = []string{strings.ReplaceAll(system, "-", "_")}
	case strings.HasPrefix(system, "macosx"):
		m := strings.Split(mac+".0", ".")
		if cpu == "universal2" {
			cpu = runtime.GOARCH
		}
		if major, _ := strconv.Atoi(m[0]); major > 10 {
			m[1] = "0"
		}
		fits = []string{"macosx_" + m[0] + "_" + m[1] + "_" + strings.Replace(cpu, "amd64", "x86_64", 1)}
	case libc != "":
		_, minor, _ := strings.Cut(libc, ".")
		n, _ := strconv.Atoi(minor)
		for _, have := range []int{34, 28} { // what libraries are built for
			if n >= have {
				fits = append(fits, fmt.Sprintf("manylinux_2_%d_%s", have, cpu))
			}
		}
		fits = append(fits, "manylinux2014_"+cpu)
	default:
		return ""
	}
	out := "python -m pip download NAME --dest libraries --only-binary=:all: --python-version " + v[0] + "." + v[1]
	for _, f := range fits {
		out += " --platform " + f
	}
	return out
}

func normal(name string) string {
	return strings.ToLower(regexp.MustCompile(`[-_.]+`).ReplaceAllString(name, "-"))
}

type pipMeta struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Summary  string   `json:"summary"`
	Author   string   `json:"author"`
	Email    string   `json:"author_email"`
	HomePage string   `json:"home_page"`
	URLs     []string `json:"project_url"`
	Needs    []string `json:"requires_dist"`
}

func (m pipMeta) library() Library {
	l := Library{Name: m.Name, Version: m.Version, Summary: m.Summary, Author: cmp.Or(m.Author, m.Email), Page: m.HomePage}
	for _, u := range m.URLs {
		if _, u, ok := strings.Cut(u, ", "); ok && l.Page == "" {
			l.Page = u
		}
	}
	if !strings.HasPrefix(l.Page, "https://") {
		l.Page = ""
	}
	return l
}

func needs(m pipMeta, name string) bool {
	return slices.ContainsFunc(m.Needs, func(n string) bool {
		return normal(regexp.MustCompile(`^[\w.-]+`).FindString(n)) == normal(name) && !strings.Contains(n, "extra ==")
	})
}

// installed lists the libraries of the environment.
func (a *App) installed(ctx context.Context) ([]Library, error) {
	out, err := a.runPython(ctx, venvPython(a.pythonDir()), "-m", "pip", "--isolated", "--disable-pip-version-check", "inspect", "--local")
	if err != nil {
		return []Library{}, err
	}
	var r struct {
		Installed []struct {
			Meta      pipMeta `json:"metadata"`
			Requested bool    `json:"requested"`
		} `json:"installed"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return []Library{}, err
	}
	wanted := a.wantedLibraries()
	list := []Library{}
	for _, x := range r.Installed {
		l := x.Meta.library()
		l.Wanted = slices.Contains(wanted, normal(l.Name))
		for _, y := range r.Installed {
			if needs(y.Meta, l.Name) {
				l.NeededBy = append(l.NeededBy, y.Meta.Name)
			}
		}
		list = append(list, l)
	}
	slices.SortFunc(list, func(x, y Library) int {
		if x.Wanted != y.Wanted {
			if x.Wanted {
				return -1
			}
			return 1
		}
		return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return list, nil
}

// wantedLibraries are the names that the user chose, not what those need.
func (a *App) wantedLibraries() (list []string) {
	b, _ := os.ReadFile(filepath.Join(a.pythonDir(), "gigaputty.json"))
	json.Unmarshal(b, &list)
	return list
}
func (a *App) keepWanted(list []string) error {
	b, _ := json.Marshal(list)
	return os.WriteFile(filepath.Join(a.pythonDir(), "gigaputty.json"), b, 0o600)
}

// pip returns the arguments that installing and planning have in common.
func (a *App) pip(ctx context.Context, bin, folder string) ([]string, error) {
	out, err := a.runPython(ctx, bin, "-c", "import pip; print(pip.__version__)")
	if err != nil {
		return nil, errors.Join(errors.New("the environment for libraries is damaged. Remove it and add the libraries again"), err)
	}
	v := strings.SplitN(strings.TrimSpace(string(out))+".0", ".", 3)
	major, _ := strconv.Atoi(v[0])
	minor, _ := strconv.Atoi(v[1])
	if major*100+minor < 2202 {
		return nil, errors.New("this Python is too old for managing libraries. It takes Python 3.10 or later")
	}
	// --isolated ignores the settings of pip itself. Nothing is built, because
	// that runs code of the library. The proxy that is nowhere makes sure of what
	// --no-index says: no connections.
	return []string{"-m", "pip", "--isolated", "--disable-pip-version-check", "--no-input", "--no-color", "--proxy", "http://127.0.0.1:9", "--retries", "0",
		"install", "--only-binary", ":all:", "--no-index", "--find-links", folder}, nil
}

// wheels reads the names of the libraries in a folder.
func wheels(folder string) ([]string, error) {
	if !filepath.IsAbs(folder) {
		return nil, errors.New("choose a folder")
	}
	files, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var names []string
	others := 0
	for _, f := range files {
		if low := strings.ToLower(f.Name()); !strings.HasSuffix(low, ".whl") {
			if strings.HasSuffix(low, ".tar.gz") || strings.HasSuffix(low, ".zip") {
				others++
			}
			continue
		}
		name, needs, err := readWheel(filepath.Join(folder, f.Name()))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name(), err)
		}
		for _, n := range needs {
			// It would be fetched from there, whatever the folder has.
			if spec, _, _ := strings.Cut(n, ";"); strings.Contains(spec, "@") {
				return nil, fmt.Errorf("%s wants something from an address of its own, which is not allowed: %s", f.Name(), n)
			}
		}
		if !slices.Contains(names, normal(name)) {
			names = append(names, normal(name))
		}
	}
	if len(names) == 0 && others > 0 {
		return nil, errors.New("the folder only has libraries that must be built first. That runs their code, so only files that end with .whl are taken")
	}
	if len(names) == 0 {
		return nil, errors.New("the folder has no libraries, which are files that end with .whl")
	}
	return names, nil
}

func readWheel(path string) (name string, needs []string, err error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", nil, err
	}
	defer z.Close()
	for _, f := range z.File {
		if strings.Count(f.Name, "/") != 1 || !strings.HasSuffix(f.Name, ".dist-info/METADATA") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return "", nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, 8<<20))
		r.Close()
		if err != nil {
			return "", nil, err
		}
		for l := range strings.Lines(string(b)) {
			l = strings.TrimRight(l, "\r\n")
			if l == "" {
				break // the description follows
			}
			key, v, _ := strings.Cut(l, ":")
			switch strings.ToLower(key) {
			case "name":
				name = strings.TrimSpace(v)
			case "requires-dist":
				needs = append(needs, strings.TrimSpace(v))
			}
		}
	}
	if !regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`).MatchString(name) {
		return "", nil, errors.New("this is no library")
	}
	return name, needs, nil
}

// environment makes the environment for libraries if there is none.
func (a *App) environment(ctx context.Context) (string, error) {
	dir := a.pythonDir()
	bin := venvPython(dir)
	if isFile(bin) {
		return bin, nil
	}
	base, err := a.pythonPath()
	if err != nil {
		return "", err
	}
	if _, err := a.runPython(ctx, base, "-m", "venv", dir); err != nil {
		os.RemoveAll(dir) // it was not there before
		return "", err
	}
	if !isFile(bin) {
		out, err := a.runPython(ctx, base, "-c", "import os, sys; print(os.path.realpath(sys.argv[1]))", dir)
		moved := strings.TrimSpace(string(out))
		if err != nil || !filepath.IsAbs(moved) || !isFile(venvPython(moved)) {
			return "", errors.Join(errors.New("Python has made its environment somewhere else, and does not say where"), err)
		}
		if err := os.WriteFile(filepath.Join(a.store.Dir, "python")+".moved", []byte(moved), 0o600); err != nil {
			return "", err
		}
		dir, bin = moved, venvPython(moved)
	}
	return bin, os.Chmod(dir, 0o700)
}

// PlanLibraries finds out what adding the libraries of a folder would install.
// Of several versions it takes the newest that fits, and newer ones replace
// those that are installed.
func (a *App) PlanLibraries(folder string) (*LibraryPlan, error) {
	if err := cmp.Or(a.allowed("python"), a.allowed("libraries")); err != nil {
		return nil, err
	}
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	names, err := wheels(folder)
	if err != nil {
		return nil, err
	}
	bin, err := a.environment(ctx)
	if err != nil {
		return nil, err
	}
	args, err := a.pip(ctx, bin, folder)
	if err != nil {
		return nil, err
	}
	report := filepath.Join(a.pythonDir(), "plan.json")
	defer os.Remove(report)
	args = append(args, "--upgrade", "--dry-run", "--quiet", "--report", report)
	if _, err := a.runPython(ctx, bin, append(args, names...)...); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	var r struct {
		Install []struct {
			Meta     pipMeta `json:"metadata"`
			Download struct {
				Archive struct {
					Hashes map[string]string `json:"hashes"`
				} `json:"archive_info"`
			} `json:"download_info"`
		} `json:"install"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	have, err := a.installed(ctx)
	if err != nil {
		return nil, err
	}
	p := &LibraryPlan{ID: store.NewID(), Items: []Library{}, folder: folder}
	for _, x := range r.Install {
		l := x.Meta.library()
		l.Hash = x.Download.Archive.Hashes["sha256"]
		for _, y := range r.Install {
			if needs(y.Meta, l.Name) {
				l.NeededBy = append(l.NeededBy, y.Meta.Name)
			}
		}
		l.Wanted = len(l.NeededBy) == 0
		if l.Hash == "" {
			return nil, fmt.Errorf("%s comes without a SHA-256 hash, so it cannot be checked", l.Name)
		}
		if i := slices.IndexFunc(have, func(h Library) bool { return normal(h.Name) == normal(l.Name) }); i >= 0 {
			l.Was = have[i].Version
			l.Wanted = have[i].Wanted // an update does not change who chose it
		}
		p.Items = append(p.Items, l)
	}
	a.libs.plan = p
	return p, nil
}

// InstallLibraries installs the plan that was shown, file by file with its hash.
func (a *App) InstallLibraries(id string) error {
	if err := cmp.Or(a.allowed("python"), a.allowed("libraries")); err != nil {
		return err
	}
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	p := a.libs.plan
	if p == nil || p.ID != id {
		return errors.New("look at what is installed first")
	}
	a.libs.plan = nil
	ctx, cancel := context.WithTimeout(a.ctx, 15*time.Minute)
	defer cancel()
	bin := venvPython(a.pythonDir())
	args, err := a.pip(ctx, bin, p.folder)
	if err != nil {
		return err
	}
	var list strings.Builder
	wanted := a.wantedLibraries()
	for _, l := range p.Items {
		fmt.Fprintf(&list, "%s==%s --hash=sha256:%s\n", l.Name, l.Version, l.Hash)
	}
	file := filepath.Join(a.pythonDir(), "install.txt")
	defer os.Remove(file)
	if err := os.WriteFile(file, []byte(list.String()), 0o600); err != nil {
		return err
	}
	if _, err := a.runPython(ctx, bin, append(args, "--quiet", "--no-deps", "--require-hashes", "-r", file)...); err != nil {
		return err
	}
	for _, l := range p.Items {
		if n := normal(l.Name); l.Wanted && !slices.Contains(wanted, n) {
			wanted = append(wanted, n)
		}
	}
	return a.keepWanted(wanted)
}

// RemoveLibraries removes libraries, and those that only they needed.
func (a *App) RemoveLibraries(names []string) error {
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	have, err := a.installed(ctx)
	if err != nil {
		return err
	}
	gone := map[string]bool{}
	for _, n := range names {
		if normal(n) == "pip" {
			return errors.New("pip installs the others and cannot be removed")
		}
		gone[normal(n)] = true
	}
	for again := true; again; {
		again = false
		for _, l := range have {
			n := normal(l.Name)
			if gone[n] || l.Wanted || n == "pip" || len(l.NeededBy) == 0 {
				continue
			}
			if !slices.ContainsFunc(l.NeededBy, func(b string) bool { return !gone[normal(b)] }) {
				gone[n], again = true, true
			}
		}
	}
	for _, l := range have {
		if !gone[normal(l.Name)] {
			continue
		}
		if i := slices.IndexFunc(l.NeededBy, func(b string) bool { return !gone[normal(b)] }); i >= 0 {
			return fmt.Errorf("%s needs %s", l.NeededBy[i], l.Name)
		}
	}
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	args := []string{"-m", "pip", "--isolated", "--disable-pip-version-check", "--no-input", "uninstall", "--yes", "--quiet"}
	for _, l := range have {
		if gone[normal(l.Name)] {
			args = append(args, l.Name)
		}
	}
	if _, err := a.runPython(ctx, venvPython(a.pythonDir()), args...); err != nil {
		return err
	}
	return a.keepWanted(slices.DeleteFunc(a.wantedLibraries(), func(n string) bool { return gone[n] }))
}

// ResetLibraries removes the environment with all libraries. Python itself is
// not touched.
func (a *App) ResetLibraries() error {
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	dir := a.pythonDir()
	if isFile(filepath.Join(dir, "pyvenv.cfg")) {
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(a.store.Dir, "python") + ".moved"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
