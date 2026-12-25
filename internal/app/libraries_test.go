package app

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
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
	for _, bad := range []string{"--index-url=https://a.example", "git+https://a.example/x", "../x", "/tmp/x", "x y", "-r list", "x @ https://a.example/x.whl", "https://a.example/x.whl", "x; y"} {
		if _, err := a.PlanLibraries([]string{bad}, "", "", false); err == nil || !strings.Contains(err.Error(), "not the name") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	dir := t.TempDir()
	wheel(t, dir, "gpdemo", "1.0", "gpneeded")
	wheel(t, dir, "gpneeded", "2.0", "")
	p, err := a.PlanLibraries([]string{"gpdemo"}, "", dir, false)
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
	if p, err = a.PlanLibraries([]string{"gpdemo"}, "", dir, false); err != nil {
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

	// A list keeps the hashes, and another file under the same name is refused.
	list := filepath.Join(t.TempDir(), "list.txt")
	if err := a.SaveLibraryList(list); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(list)
	if strings.Count(string(b), "--hash=sha256:") != 2 {
		t.Errorf("%s", b)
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
	if p, err := a.PlanLibraries(nil, list, dir, false); err != nil || len(p.Items) != 2 {
		t.Errorf("%+v, %v", p, err)
	} else if p.Items[0].Hash != fmt.Sprintf("%x", sha256.Sum256(must(os.ReadFile(filepath.Join(dir, "gpdemo-1.0-py3-none-any.whl"))))) {
		t.Error("another hash")
	}
	f, _ := os.OpenFile(wheel(t, dir, "gpdemo", "1.0", "gpneeded"), os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString("x")
	f.Close()
	if _, err := a.PlanLibraries(nil, list, dir, false); err == nil || !strings.Contains(strings.ToLower(err.Error()), "hash") {
		t.Errorf("a changed file is taken: %v", err)
	}
	os.WriteFile(list, []byte("--index-url https://a.example/simple\ngpdemo\n"), 0o600)
	if _, err := a.PlanLibraries(nil, list, dir, false); err == nil || !strings.Contains(err.Error(), "no library") {
		t.Errorf("a list can change where things come from: %v", err)
	}
	if err := a.ResetLibraries(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(a.pythonDir()); err == nil {
		t.Error("the environment is still there")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestKnownFlaws(t *testing.T) {
	t.Parallel()
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/pypi/old-lib/json":
			io.WriteString(w, `{"info": {"version": "2.0"}, "vulnerabilities": []}`)
		case "/pypi/old-lib/1.0/json":
			asked = append(asked, r.Header.Get("User-Agent"))
			io.WriteString(w, `{"info": {"version": "1.0"}, "vulnerabilities": [
				{"id": "GHSA-1", "aliases": ["CVE-2024-1", "PYSEC-1"], "details": "Bad", "fixed_in": ["1.1"], "link": "https://osv.dev/1", "withdrawn": null},
				{"id": "PYSEC-1", "aliases": ["CVE-2024-1"], "details": "The same", "fixed_in": ["1.1"], "link": "javascript:x"},
				{"id": "PYSEC-2", "aliases": [], "details": "Taken back", "withdrawn": "2024-01-01T00:00:00Z"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	list := []Library{{Name: "Old_Lib", Version: "1.0"}}
	if err := lookUp(t.Context(), srv.Client(), srv.URL+"/pypi", list); err != nil {
		t.Fatal(err)
	}
	if l := list[0]; l.Latest != "2.0" || len(l.Flaws) != 1 || l.Flaws[0].ID != "CVE-2024-1" || l.Checked == "" {
		t.Errorf("%+v", l)
	}
	if len(asked) != 1 || asked[0] != "GigaPuTTY" {
		t.Errorf("%q", asked)
	}
	// What cannot be looked up must not look clean.
	none := []Library{{Name: "missing", Version: "1"}}
	if err := lookUp(t.Context(), srv.Client(), srv.URL+"/pypi", none); err == nil || none[0].Checked != "" {
		t.Errorf("%v %+v", err, none)
	}
	a, _ := open(t)
	for _, x := range []struct{ index, data, want string }{
		{"", "", publicData}, {"https://in.example/simple", "", ""}, {"", "off", ""}, {"https://in.example/simple", "https://in.example/pypi/", "https://in.example/pypi"},
	} {
		if got := a.flawData(model.Settings{PythonIndex: x.index, PythonData: x.data}); got != x.want {
			t.Errorf("%+v gives %q", x, got)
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
	if err := a.vault.Set("x", "y"); err == nil {
		t.Error("a password is stored")
	}
	if _, err := a.PlanLibraries([]string{"x"}, "", "", false); err == nil {
		t.Error("libraries can be added")
	}
	if s := a.State(); s.Policy.Source != "test" || len(s.Policy.Off) != 5 {
		t.Errorf("%+v", s.Policy)
	}
}
