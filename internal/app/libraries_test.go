package app

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
)

// wheel writes a library with one module.
func wheel(t *testing.T, dir, name, version, needs string) string {
	t.Helper()
	p := filepath.Join(dir, fmt.Sprintf("%s-%s-py3-none-any.whl", name, version))
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	info := fmt.Sprintf("%s-%s.dist-info/", name, version)
	meta := fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\nSummary: For a test\n", name, version)
	if needs != "" {
		meta += "Requires-Dist: " + needs + "\n"
	}
	files := [][2]string{{name + ".py", fmt.Sprintf("version = %q\n", version)}, {info + "METADATA", meta}, {info + "WHEEL", "Wheel-Version: 1.0\nGenerator: test\nRoot-Is-Purelib: true\nTag: py3-none-any\n"}}
	record := ""
	for _, x := range append(files, [2]string{info + "RECORD", ""}) {
		if x[0] == info+"RECORD" {
			x[1] = record + info + "RECORD,,\n"
		}
		record += x[0] + ",,\n"
		w, _ := z.Create(x[0])
		io.WriteString(w, x[1])
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLibraries(t *testing.T) {
	t.Parallel()
	py := "python3"
	if exec.Command(py, "-c", "import venv, ensurepip, sys; assert sys.version_info >= (3, 11)").Run() != nil {
		t.Skip("no Python that can make environments")
	}
	a, w := open(t)
	set, _ := a.store.Settings()
	set.PythonPath = py
	if err := a.SaveSettings(set); err != nil {
		t.Fatal(err)
	}
	if i := a.Python(); i.Problem != "" || i.Version == "" || len(i.Packages) != 0 {
		t.Fatalf("%+v", i)
	}
	if _, err := os.Stat(a.pythonDir()); err == nil {
		t.Error("looking makes an environment")
	}
	if i := a.Python(); !strings.Contains(i.Fetch, "pip download NAME") || !strings.Contains(i.Fetch, "--platform ") {
		t.Errorf("no way to get files: %q", i.Fetch)
	}
	dir := t.TempDir()
	if _, err := a.PlanLibraries(dir); err == nil {
		t.Error("an empty folder has libraries")
	}
	wheel(t, dir, "gpdemo", "1.0", "gpneeded")
	if _, err := a.PlanLibraries(dir); err == nil || !strings.Contains(err.Error(), "gpneeded is needed") {
		t.Errorf("a missing library is not named: %v", err)
	}
	wheel(t, dir, "gpneeded", "2.0", "")
	p, err := a.PlanLibraries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 2 || p.Items[0].Hash == "" || p.Items[0].Wanted == p.Items[1].Wanted {
		t.Fatalf("%+v", p)
	}
	if l := a.Python().Packages; len(l) != 1 || l[0].Name != "pip" {
		t.Errorf("the plan installs something: %+v", l)
	}
	if a.InstallLibraries("other") == nil {
		t.Error("something else than the plan is installed")
	}
	if p, err = a.PlanLibraries(dir); err != nil {
		t.Fatal(err)
	}
	// Another file under the same name than the one that was shown is refused.
	f, _ := os.OpenFile(filepath.Join(dir, "gpdemo-1.0-py3-none-any.whl"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("x")
	f.Close()
	if err := a.InstallLibraries(p.ID); err == nil || len(a.Python().Packages) != 1 {
		t.Errorf("a changed file is installed: %v", err)
	}
	wheel(t, dir, "gpdemo", "1.0", "gpneeded")
	if p, err = a.PlanLibraries(dir); err != nil {
		t.Fatal(err)
	}
	if err := a.InstallLibraries(p.ID); err != nil {
		t.Fatal(err)
	}
	names := func() (s string) {
		for _, l := range a.Python().Packages {
			if s += " " + l.Name + "==" + l.Version; l.Wanted {
				s += "!"
			}
		}
		return s
	}
	if s := names(); !strings.HasPrefix(s, " gpdemo==1.0! gpneeded==2.0 pip==") {
		t.Error(s)
	}

	// Scripts use them. A file next to the script does not replace a module of Python.
	id := connect(t, a, w, shell(t))
	scripts := t.TempDir()
	os.WriteFile(filepath.Join(scripts, "json.py"), []byte("raise SystemExit('planted')\n"), 0o600)
	os.WriteFile(filepath.Join(scripts, "beside.py"), []byte("word = 'helper'\n"), 0o600)
	s := filepath.Join(scripts, "s.py")
	os.WriteFile(s, []byte("import gpdemo, json, beside\nprint('uses', gpdemo.version, json.dumps([1]), beside.word)\n"), 0o600)
	if err := a.RunScript(id, s, nil); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("s.py"); j.State != "done" {
		t.Errorf("%s: %s", j.State, j.Error)
	}
	w.wait("the output", func() bool { return strings.Contains(strings.Join(w.prints, "\n"), "uses 1.0 [1] helper") })

	// A newer file replaces what is installed, and nothing else changes.
	wheel(t, dir, "gpdemo", "1.1", "gpneeded")
	if p, err = a.PlanLibraries(dir); err != nil || len(p.Items) != 1 || p.Items[0].Was != "1.0" || p.Items[0].Version != "1.1" || !p.Items[0].Wanted {
		t.Fatalf("%+v, %v", p, err)
	}
	wheel(t, dir, "gpneeded", "2.1", "")
	if p, err = a.PlanLibraries(dir); err != nil || len(p.Items) != 2 || p.Items[0].Wanted == p.Items[1].Wanted {
		t.Fatalf("an update makes a library chosen: %+v, %v", p, err)
	}
	// One that names an address would be fetched from there.
	wheel(t, dir, "gpaway", "1.0", "gpother @ https://a.example/gpother-1.0-py3-none-any.whl")
	if _, err := a.PlanLibraries(dir); err == nil || !strings.Contains(err.Error(), "address of its own") {
		t.Errorf("a library can point elsewhere: %v", err)
	}
	if err := a.RemoveLibraries([]string{"gpneeded"}); err == nil {
		t.Error("a library that another one needs is removed")
	}
	if err := a.RemoveLibraries([]string{"gpdemo"}); err != nil {
		t.Fatal(err)
	}
	if s := names(); !strings.HasPrefix(s, " pip==") {
		t.Errorf("left over: %s", s)
	}
	if err := a.ResetLibraries(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.pythonDir()); err == nil {
		t.Error("the environment is still there")
	}
}

func TestFetchCommand(t *testing.T) {
	t.Parallel()
	for _, x := range [][5]string{
		{"3.13.1", "win-amd64", "", "", "--python-version 3.13 --platform win_amd64"},
		{"3.12.0", "win-arm64", "", "", "--platform win_arm64"},
		{"3.13.1", "linux-x86_64", "2.39", "", "--platform manylinux_2_34_x86_64 --platform manylinux_2_28_x86_64 --platform manylinux2014_x86_64"},
		{"3.9.1", "linux-aarch64", "2.17", "", "3.9 --platform manylinux2014_aarch64"},
		{"3.13.1", "macosx-11.0-arm64", "", "15.3", "--platform macosx_15_0_arm64"},
	} {
		if got := fetchCommand(x[0], x[1], x[2], x[3]); !strings.HasSuffix(got, x[4]) {
			t.Errorf("%v gives %q", x, got)
		}
	}
}

func TestAdministrator(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	a.admin = policy.Policy{Source: "test", Off: []string{"insecureProtocols", "savedPasswords", "python", "servers", "localAPI"}}
	a.vault.Forbid(a.allowed("savedPasswords"))
	info, err := a.NewTab("", &model.Session{Name: "old", Protocol: model.ProtoTelnet, Host: "127.0.0.1", Port: 1})
	if err != nil {
		t.Fatal(err)
	}
	a.Start(info.ID, 80, 24)
	w.wait("the refusal", func() bool { return strings.Contains(w.tabs[info.ID].Error, "turned off by the administrator") })
	if err := a.TFTPGet("localhost", "config", "config"); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Error(err)
	}
	if err := a.TFTPPut("localhost", "config", "config"); err == nil || !strings.Contains(err.Error(), "administrator") {
		t.Error(err)
	}
	if err := a.vault.Set("x", "y"); err == nil {
		t.Error("a password is stored")
	}
	if _, err := a.PlanLibraries(t.TempDir()); err == nil {
		t.Error("libraries can be added")
	}
	if s := a.State(); s.Policy.Source != "test" || len(s.Policy.Off) != 5 {
		t.Errorf("%+v", s.Policy)
	}
}

// The Python of the store of Windows cannot open its own program file, and it
// has no way to ask for the C library.
func TestAboutPython(t *testing.T) {
	t.Parallel()
	for system, want := range map[string]string{"win32": "", "linux": "2."} {
		out, err := exec.Command("python3", "-I", "-c", "import os, sys\nsys.platform = '"+system+"'\nif sys.platform == 'win32':\n    del os.confstr\n    sys.executable = '/nowhere/python.exe'\n"+aboutPython).CombinedOutput()
		if errors.Is(err, exec.ErrNotFound) || runtime.GOOS != "linux" {
			t.Skip("no Python on Linux")
		}
		l := strings.Split(string(out), "\n")
		if err != nil || len(l) < 6 || !strings.HasPrefix(l[4], want) || want == "" && l[4] != "" {
			t.Errorf("%s: %v\n%s", system, err, out)
		}
	}
}

// Windows moves what the Python of its store writes below AppData.
func TestMovedLibraries(t *testing.T) {
	t.Parallel()
	py, err := exec.LookPath("python3")
	if err != nil || runtime.GOOS == "windows" || exec.Command(py, "-c", "import venv, ensurepip").Run() != nil {
		t.Skip("no Python that can make environments")
	}
	a, _ := open(t)
	away := t.TempDir()
	fake := filepath.Join(t.TempDir(), "python")
	// It writes to another place, and only says so when it is asked.
	script := "#!/bin/sh\ncase \"$*\" in\n*'-m venv'*) exec " + py + " -I -m venv '" + away + "/env' ;;\n*realpath*) echo '" + away + "/env' ;;\n*) exec " + py + " \"$@\" ;;\nesac\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	set, _ := a.store.Settings()
	set.PythonPath = fake
	a.SaveSettings(set)
	dir := t.TempDir()
	wheel(t, dir, "gpdemo", "1.0", "")
	p, err := a.PlanLibraries(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.InstallLibraries(p.ID); err != nil {
		t.Fatal(err)
	}
	if i := a.Python(); i.Problem != "" || len(i.Packages) != 2 || !strings.HasPrefix(i.Dir, away) {
		t.Errorf("%+v", i)
	}
	if err := a.ResetLibraries(); err != nil {
		t.Fatal(err)
	}
	if isFile(filepath.Join(away, "env", "pyvenv.cfg")) || a.pythonDir() != filepath.Join(a.store.Dir, "python") {
		t.Error("the environment is still there")
	}
}
