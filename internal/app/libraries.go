package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/store"
)

// Libraries of Python scripts. The program brings neither Python nor any
// library: scripts use the Python of this computer, and what they need goes
// into an environment of their own in the configuration folder. Nothing is
// looked up, installed or changed unless the user presses a button for it.

const (
	publicIndex = "https://pypi.org/simple"
	publicData  = "https://pypi.org/pypi"
)

// PythonInfo is what scripts run with.
type PythonInfo struct {
	Path     string    `json:"path"`
	Version  string    `json:"version"`
	Problem  string    `json:"problem,omitempty"`
	Ended    string    `json:"ended,omitempty"` // the month since when this version gets no security fixes
	Dir      string    `json:"dir"`             // where the libraries are
	Index    string    `json:"index"`           // where libraries come from
	Data     string    `json:"data"`            // where known flaws are looked up, "" = nowhere
	Packages []Library `json:"packages"`
}

// Library is an installed library, or one that is about to be.
type Library struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Was      string   `json:"was,omitempty"`    // the version that it replaces
	Latest   string   `json:"latest,omitempty"` // when it was looked up and is another one
	Wanted   bool     `json:"wanted"`           // chosen by the user, else needed by others
	NeededBy []string `json:"neededBy,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Author   string   `json:"author,omitempty"`
	Page     string   `json:"page,omitempty"`
	Hash     string   `json:"hash,omitempty"` // SHA-256 of the file
	Checked  string   `json:"checked,omitempty"`
	Flaws    []Flaw   `json:"flaws,omitempty"`
}

// Flaw is a known vulnerability of a version.
type Flaw struct {
	ID      string   `json:"id"` // the CVE number if there is one
	Summary string   `json:"summary,omitempty"`
	FixedIn []string `json:"fixedIn,omitempty"`
	Link    string   `json:"link,omitempty"`
}

// LibraryPlan is what an installation would do. It is shown before, and then
// exactly these files are installed.
type LibraryPlan struct {
	ID     string    `json:"id"`
	Items  []Library `json:"items"`
	Note   string    `json:"note,omitempty"`
	folder string
}

// Months in which versions of Python stopped to get security fixes, as python.org plans them.
var pythonEnds = map[string]string{"3.6": "2021-12", "3.7": "2023-06", "3.8": "2024-10", "3.9": "2025-10", "3.10": "2026-10", "3.11": "2027-10", "3.12": "2028-10", "3.13": "2029-10", "3.14": "2030-10"}

type libraries struct {
	mu        sync.Mutex // one change at a time
	plan      *LibraryPlan
	seen      map[string]Library // what was looked up, by name and version
	transport http.RoundTripper  // nil = the usual one
}

func (a *App) pythonDir() string { return filepath.Join(a.store.Dir, "python") }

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
	if err != nil {
		return out.Bytes(), pipProblem(problems.String(), out.String(), err)
	}
	return out.Bytes(), nil
}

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
		return fmt.Errorf("%s\nThere is no library of this name, or no ready file of it for this Python and this system. Libraries that must be built first are not installed, because building runs their code", text)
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
	set := a.librarySettings()
	i := PythonInfo{Dir: a.pythonDir(), Index: cmp.Or(set.PythonIndex, publicIndex), Data: a.flawData(set), Packages: []Library{}}
	var err error
	if i.Path, err = a.scriptPython(); err != nil {
		i.Problem = err.Error()
		return i
	}
	ctx, cancel := context.WithTimeout(a.ctx, 30*time.Second)
	defer cancel()
	out, err := a.runPython(ctx, i.Path, "-c", "import sys; print('%d.%d.%d' % sys.version_info[:3]); print(sys.executable); print(getattr(sys, '_base_executable', ''))")
	l := strings.Split(strings.ReplaceAll(string(out), "\r", ""), "\n")
	if err != nil || len(l) < 3 {
		i.Problem = "Python does not start"
		if err != nil {
			i.Problem += ": " + err.Error()
		}
		if runtime.GOOS == "windows" && strings.Contains(i.Path, "WindowsApps") {
			i.Problem = "Python is not installed. Windows only has a link to its store under this name"
		}
		return i
	}
	i.Version, i.Path = l[0], cmp.Or(l[2], l[1])
	if p := strings.Split(i.Version, "."); len(p) > 1 {
		if end := pythonEnds[p[0]+"."+p[1]]; end != "" && end < time.Now().Format("2006-01") {
			i.Ended = end
		}
	}
	if isFile(venvPython(a.pythonDir())) {
		i.Packages, err = a.installed(ctx)
		if err != nil {
			i.Problem = err.Error()
		}
	}
	return i
}

// librarySettings are the settings with what the administrator decided.
func (a *App) librarySettings() model.Settings {
	set := a.settings()
	if a.admin.PythonIndex != "" {
		set.PythonIndex, set.PythonData = a.admin.PythonIndex, ""
	}
	if a.admin.PythonData != "" {
		set.PythonData = a.admin.PythonData
	}
	return set
}

func (a *App) flawData(set model.Settings) string {
	switch {
	case set.PythonData == "off":
		return ""
	case set.PythonData != "":
		return strings.TrimRight(set.PythonData, "/")
	case set.PythonIndex == "" || set.PythonIndex == publicIndex:
		return publicData
	}
	return "" // names of libraries do not leave a network with an index of its own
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
			if slices.ContainsFunc(y.Meta.Needs, func(n string) bool {
				name := regexp.MustCompile(`^[\w.-]+`).FindString(n)
				return normal(name) == normal(l.Name) && !strings.Contains(n, "extra ==")
			}) {
				l.NeededBy = append(l.NeededBy, y.Meta.Name)
			}
		}
		a.libs.mu.Lock()
		if s, ok := a.libs.seen[normal(l.Name)+" "+l.Version]; ok {
			l.Latest, l.Flaws, l.Checked = s.Latest, s.Flaws, s.Checked
		}
		a.libs.mu.Unlock()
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

// The names that the user chose, with the hashes of what was installed.
type libraryNotes struct {
	Wanted []string          `json:"wanted"`
	Hashes map[string]string `json:"hashes"` // "name==version" -> SHA-256
}

func (a *App) libraryNotes() (n libraryNotes) {
	b, _ := os.ReadFile(filepath.Join(a.pythonDir(), "gigaputty.json"))
	json.Unmarshal(b, &n)
	if n.Hashes == nil {
		n.Hashes = map[string]string{}
	}
	return n
}
func (a *App) wantedLibraries() []string { return a.libraryNotes().Wanted }
func (a *App) keepNotes(n libraryNotes) error {
	b, _ := json.MarshalIndent(n, "", "  ")
	return os.WriteFile(filepath.Join(a.pythonDir(), "gigaputty.json"), b, 0o600)
}

// A name with an optional version, and nothing that pip would take for an
// option, an address or a path.
var requirement = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?(?:\[[A-Za-z0-9._, -]+\])?(?:\s*(?:==|>=|<=|~=|!=|<|>)\s*[A-Za-z0-9.*+!_-]+(?:\s*,\s*(?:==|>=|<=|~=|!=|<|>)\s*[A-Za-z0-9.*+!_-]+)*)?$`)

func webAddress(what, s string) error {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || u.Scheme != "https" {
		return fmt.Errorf("%s must start with https://", what)
	}
	if u.User != nil {
		return fmt.Errorf("%s must not contain a user name or a password, because it is stored as plain text", what)
	}
	return nil
}

// pip returns the arguments that all calls have in common.
func (a *App) pip(ctx context.Context, bin, folder string) ([]string, error) {
	set := a.librarySettings()
	// --isolated also ignores the settings of pip itself.
	args := []string{"-m", "pip", "--isolated", "--disable-pip-version-check", "--no-input", "--no-color"}
	out, err := a.runPython(ctx, bin, "-c", "import sys, pip; print(pip.__version__); print(sys.version_info[1])")
	l := strings.Fields(string(out))
	if err != nil || len(l) < 2 {
		return nil, errors.Join(errors.New("the environment for libraries is damaged. Remove it and add the libraries again"), err)
	}
	v := strings.SplitN(l[0]+".0", ".", 3)
	major, _ := strconv.Atoi(v[0])
	minor, _ := strconv.Atoi(v[1])
	python, _ := strconv.Atoi(l[1])
	if major*100+minor < 2202 {
		return nil, errors.New("this Python is too old for managing libraries. It takes Python 3.10 or later")
	}
	if major*100+minor < 2402 && python >= 10 {
		args = append(args, "--use-feature=truststore") // the certificates that this computer trusts, as later versions do
	}
	args = append(args, "install", "--only-binary", ":all:")
	if folder != "" {
		return append(args, "--no-index", "--find-links", folder), nil
	}
	index := cmp.Or(set.PythonIndex, publicIndex)
	if err := webAddress("the address of the package index", index); err != nil {
		return nil, err
	}
	return append(args, "--index-url", index), nil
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
	return bin, os.Chmod(dir, 0o700)
}

// PlanLibraries finds out what adding or updating libraries would install. The
// names come from the user, from a list in a file, or are to be updated. With a
// folder nothing is downloaded, and the files in it are used.
func (a *App) PlanLibraries(names []string, list, folder string, update bool) (*LibraryPlan, error) {
	if err := cmp.Or(a.allowed("python"), a.allowed("libraries")); err != nil {
		return nil, err
	}
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, 5*time.Minute)
	defer cancel()
	want := []string{}
	for _, n := range names {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		if !requirement.MatchString(n) {
			return nil, fmt.Errorf("%q is not the name of a library. Names look like netmiko or netmiko==4.5.0", n)
		}
		want = append(want, n)
	}
	if len(want) == 0 && list == "" {
		return nil, errors.New("no library is named")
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
	args = append(args, "--dry-run", "--quiet", "--report", report)
	if update {
		args = append(args, "--upgrade")
	}
	if list != "" {
		// Options in such a file could change where things come from.
		b, err := os.ReadFile(list)
		if err != nil {
			return nil, err
		}
		for _, l := range strings.Split(string(b), "\n") {
			l, _, _ = strings.Cut(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(l), "\\")), " #")
			if l = strings.TrimSpace(l); l == "" || l[0] == '#' || strings.HasPrefix(l, "--hash=sha256:") {
				continue
			}
			l, _, _ = strings.Cut(l, " --hash=")
			l, _, _ = strings.Cut(l, ";")
			if l = strings.TrimSpace(l); !requirement.MatchString(l) {
				return nil, fmt.Errorf("the list has a line that is no library: %.80s", l)
			}
			want = append(want, l)
		}
		args = append(args, "-r", list)
	}
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			args = append(args, n)
		}
	}
	if _, err := a.runPython(ctx, bin, args...); err != nil {
		return nil, err
	}
	b, err := os.ReadFile(report)
	if err != nil {
		return nil, err
	}
	var r struct {
		Install []struct {
			Meta      pipMeta `json:"metadata"`
			Requested bool    `json:"requested"`
			Yanked    bool    `json:"is_yanked"`
			Download  struct {
				Archive struct {
					Hashes map[string]string `json:"hashes"`
				} `json:"archive_info"`
			} `json:"download_info"`
		} `json:"install"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	a.libs.mu.Unlock()
	have, err := a.installed(ctx)
	a.libs.mu.Lock()
	if err != nil {
		return nil, err
	}
	p := &LibraryPlan{ID: store.NewID(), Items: []Library{}, folder: folder}
	for _, x := range r.Install {
		l := x.Meta.library()
		l.Wanted, l.Hash = x.Requested, x.Download.Archive.Hashes["sha256"]
		if l.Hash == "" {
			return nil, fmt.Errorf("%s comes without a SHA-256 hash, so it cannot be checked", l.Name)
		}
		if i := slices.IndexFunc(have, func(h Library) bool { return normal(h.Name) == normal(l.Name) }); i >= 0 {
			l.Was = have[i].Version
			l.Wanted = l.Wanted || have[i].Wanted
		}
		p.Items = append(p.Items, l)
	}
	if data := a.flawData(a.librarySettings()); data != "" && folder == "" {
		if err := lookUp(ctx, a.lookClient(), data, p.Items); err != nil {
			p.Note = "Known vulnerabilities could not be looked up: " + err.Error()
		}
	} else {
		p.Note = "Known vulnerabilities were not looked up, because no address is set for that."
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
	notes := a.libraryNotes()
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
		n := normal(l.Name)
		if l.Wanted && !slices.Contains(notes.Wanted, n) {
			notes.Wanted = append(notes.Wanted, n)
		}
		notes.Hashes[n+"=="+l.Version] = l.Hash
		a.seen(l)
	}
	return a.keepNotes(notes)
}

func (a *App) seen(l Library) {
	if l.Checked == "" {
		return
	}
	if a.libs.seen == nil {
		a.libs.seen = map[string]Library{}
	}
	a.libs.seen[normal(l.Name)+" "+l.Version] = l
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
	notes := a.libraryNotes()
	notes.Wanted = slices.DeleteFunc(notes.Wanted, func(n string) bool { return gone[n] })
	return a.keepNotes(notes)
}

// ResetLibraries removes the environment with all libraries. Python itself is
// not touched.
func (a *App) ResetLibraries() error {
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	dir := a.pythonDir()
	if !isFile(filepath.Join(dir, "pyvenv.cfg")) {
		return nil
	}
	return os.RemoveAll(dir)
}

// SaveLibraryList writes the installed libraries with their hashes, for
// another computer or for whoever has to approve them.
func (a *App) SaveLibraryList(path string) error {
	ctx, cancel := context.WithTimeout(a.ctx, time.Minute)
	defer cancel()
	have, err := a.installed(ctx)
	if err != nil {
		return err
	}
	notes := a.libraryNotes()
	var b strings.Builder
	for _, l := range have {
		if n := normal(l.Name); notes.Hashes[n+"=="+l.Version] != "" {
			fmt.Fprintf(&b, "%s==%s --hash=sha256:%s\n", l.Name, l.Version, notes.Hashes[n+"=="+l.Version])
		}
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// CheckLibraries looks for newer versions and known vulnerabilities. It sends
// the names and versions of the installed libraries to the address for it.
func (a *App) CheckLibraries() ([]Library, error) {
	data := a.flawData(a.librarySettings())
	if data == "" {
		return nil, errors.New("no address is set where known vulnerabilities are looked up")
	}
	ctx, cancel := context.WithTimeout(a.ctx, 2*time.Minute)
	defer cancel()
	list, err := a.installed(ctx)
	if err != nil {
		return nil, err
	}
	if err := lookUp(ctx, a.lookClient(), data, list); err != nil {
		return nil, err
	}
	a.libs.mu.Lock()
	defer a.libs.mu.Unlock()
	for _, l := range list {
		a.seen(l)
	}
	return list, nil
}

func (a *App) lookClient() *http.Client {
	return &http.Client{Timeout: 30 * time.Second, Transport: a.libs.transport, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 4 {
			return errors.New("the address leads elsewhere")
		}
		return nil
	}}
}

// lookUp asks an index with the interface of PyPI about each library.
func lookUp(ctx context.Context, client *http.Client, base string, list []Library) error {
	if err := webAddress("the address for known vulnerabilities", base); err != nil {
		return err
	}
	get := func(path string, v any) error {
		r, err := http.NewRequestWithContext(ctx, "GET", base+path, nil)
		if err != nil {
			return err
		}
		r.Header.Set("User-Agent", "GigaPuTTY")
		res, err := client.Do(r)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return fmt.Errorf("%s answers %s", base+path, res.Status)
		}
		return json.NewDecoder(io.LimitReader(res.Body, 64<<20)).Decode(v)
	}
	var wg sync.WaitGroup
	errs := make([]error, len(list))
	gate := make(chan struct{}, 6)
	for i := range list {
		wg.Go(func() {
			gate <- struct{}{}
			defer func() { <-gate }()
			l := &list[i]
			var now struct {
				Info struct {
					Version string `json:"version"`
				} `json:"info"`
			}
			var this struct {
				Flaws *[]struct {
					ID        string   `json:"id"`
					Aliases   []string `json:"aliases"`
					Summary   string   `json:"summary"`
					Details   string   `json:"details"`
					FixedIn   []string `json:"fixed_in"`
					Link      string   `json:"link"`
					Withdrawn string   `json:"withdrawn"`
				} `json:"vulnerabilities"`
			}
			name := url.PathEscape(normal(l.Name))
			if errs[i] = cmp.Or(get("/"+name+"/json", &now), get("/"+name+"/"+url.PathEscape(l.Version)+"/json", &this)); errs[i] != nil {
				return
			}
			if this.Flaws == nil {
				errs[i] = errors.New(base + " does not know about vulnerabilities")
				return
			}
			l.Latest, l.Flaws, l.Checked = "", nil, time.Now().UTC().Format(time.RFC3339)
			if now.Info.Version != l.Version {
				l.Latest = now.Info.Version
			}
			known := map[string]bool{}
			for _, f := range *this.Flaws {
				id := f.ID
				for _, x := range f.Aliases {
					if strings.HasPrefix(x, "CVE-") {
						id = x
					}
				}
				if f.Withdrawn != "" || known[id] {
					continue
				}
				known[id] = true
				text := cmp.Or(f.Summary, f.Details)
				if r := []rune(text); len(r) > 300 {
					text = string(r[:300]) + "…"
				}
				if !strings.HasPrefix(f.Link, "https://") {
					f.Link = ""
				}
				l.Flaws = append(l.Flaws, Flaw{id, text, f.FixedIn, f.Link})
			}
		})
	}
	wg.Wait()
	return errors.Join(slices.CompactFunc(errs, func(a, b error) bool { return a == nil && b == nil || a != nil && b != nil && a.Error() == b.Error() })...)
}
