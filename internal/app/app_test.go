package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/importer"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/policy"
	"github.com/argentumseven/gigaputty/internal/sshdtest"
	"github.com/argentumseven/gigaputty/internal/transport"
	"github.com/argentumseven/gigaputty/internal/vault"
)

func init() { transport.HearSignals() } // as main does

// window is a user interface that answers questions by itself.
type window struct {
	patience int // times ten seconds
	t        *testing.T
	app      *App
	mu       sync.Mutex
	out      map[string]*strings.Builder
	tabs     map[string]TabInfo
	jobs     []job
	prints   []string
	runs     map[string]Run // with all of their output
	asked    []string
	reply    map[string]any // kind -> answer
	confirm  chan string    // when set, the test answers confirmations itself
	told     []string
}

func (w *window) Emit(event string, data any) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch event {
	case "out":
		m := data.(map[string]any)
		b, _ := base64.StdEncoding.DecodeString(m["data"].(string))
		id := m["tab"].(string)
		if w.out[id] == nil {
			w.out[id] = &strings.Builder{}
		}
		w.out[id].Write(b)
		go w.app.Ack(id, m["n"].(int))
	case "tab":
		i := data.(TabInfo)
		w.tabs[i.ID] = i
	case "job":
		w.jobs = append(w.jobs, data.(job))
	case "run":
		r := data.(Run)
		r.Add = w.runs[r.ID].Add + r.Add
		w.runs[r.ID] = r
	case "notice":
		switch m := data.(type) {
		case map[string]any:
			w.told = append(w.told, m["text"].(string))
		case map[string]string:
			w.told = append(w.told, m["text"])
		}
	case "print":
		w.prints = append(w.prints, data.(map[string]any)["text"].(string))
	case "ask":
		m := data.(map[string]any)
		q, _ := json.Marshal(m["question"])
		w.asked = append(w.asked, m["kind"].(string)+" "+string(q))
		if w.confirm != nil && m["kind"] == "confirm" {
			w.confirm <- m["id"].(string)
			return
		}
		raw := json.RawMessage("null")
		if f, ok := w.reply[m["kind"].(string)].(func() any); ok { // does something before it answers
			go func() {
				raw, _ := json.Marshal(f())
				w.app.Answer(m["id"].(string), raw)
			}()
			return
		}
		if v, ok := w.reply[m["kind"].(string)]; ok {
			raw, _ = json.Marshal(v)
		}
		go w.app.Answer(m["id"].(string), raw)
	}
}
func (w *window) OpenFiles(string, bool) ([]string, error) { return nil, nil }
func (w *window) OpenDir(string) (string, error)           { return "", nil }
func (w *window) SaveFile(string, string) (string, error)  { return "", nil }
func (w *window) OpenURL(string)                           {}
func (w *window) Clipboard() (string, error)               { return "from clipboard", nil }

func (w *window) wait(what string, ok func() bool) {
	w.t.Helper()
	for range 1000 * max(1, w.patience) {
		w.mu.Lock()
		done := ok()
		w.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out string
	for _, b := range w.out {
		out += b.String()
	}
	w.t.Fatalf("timed out: %s\noutput: %q\njobs: %+v\nasked: %v\nprinted: %q", what, out, w.jobs, w.asked, w.prints)
}

func (w *window) finished(name string) job {
	w.t.Helper()
	var found job
	w.wait(name+" to finish", func() bool {
		for _, j := range w.jobs {
			if strings.HasPrefix(j.Name, name) && j.State != "running" {
				found = j
				return true
			}
		}
		return false
	})
	return found
}

type noKeyring struct{}

func (noKeyring) Get(string, string) (string, error) { return "", os.ErrNotExist }
func (noKeyring) Set(string, string, string) error   { return os.ErrPermission }
func (noKeyring) Delete(string, string) error        { return os.ErrNotExist }

func open(t *testing.T) (*App, *window) {
	t.Helper()
	w := &window{t: t, out: map[string]*strings.Builder{}, tabs: map[string]TabInfo{}, runs: map[string]Run{}, reply: map[string]any{"hostkey": "always"}}
	a, err := New(w, Options{Dir: t.TempDir(), Keyring: noKeyring{}, Policy: &policy.Policy{}})
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	a.hosts.System = "" // not the developer's own known hosts
	t.Cleanup(a.Shutdown)
	return a, w
}

// connect opens a shell with a plain prompt.
func connect(t *testing.T, a *App, w *window, s model.Session) string {
	t.Helper()
	info, err := a.NewTab("", &s)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Start(info.ID, 100, 30); err != nil {
		t.Fatal(err)
	}
	w.wait("the connection", func() bool {
		i := w.tabs[info.ID]
		if i.State == "closed" {
			t.Fatalf("not connected: %s (asked %v)", i.Error, w.asked)
		}
		return i.State == "open"
	})
	return info.ID
}

func (w *window) text(id string) string {
	if b := w.out[id]; b != nil {
		return b.String()
	}
	return ""
}

func shell(t *testing.T) model.Session {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs the shell of a Unix system")
	}
	rc := filepath.Join(t.TempDir(), "rc")
	os.WriteFile(rc, []byte("PS1='sw-01# '\nbind 'set enable-bracketed-paste off'\ncd "+filepath.Dir(rc)+"\n"), 0o600)
	return model.Session{Name: "local", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "bash", Args: []string{"--noprofile", "--rcfile", rc, "-i"}}}
}

func sshd(t *testing.T, options ...string) model.Session {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs the OpenSSH server of a Unix system")
	}
	bin, err := exec.LookPath("sshd")
	if err != nil {
		t.Skip("sshd is not installed")
	}
	dir := t.TempDir()
	id, host := filepath.Join(dir, "id"), filepath.Join(dir, "host")
	for _, p := range []string{id, host} {
		if _, err := transport.GenerateKey(p, "ed25519", "test", ""); err != nil {
			t.Fatal(err)
		}
	}
	port := sshdtest.Start(t, bin, fmt.Sprintf("HostKey %s\nAuthorizedKeysFile %s.pub\nStrictModes no\nUsePAM no\nPidFile none\nListenAddress 127.0.0.1\nSubsystem sftp internal-sftp\n%s\n", host, id, strings.Join(options, "\n")))
	user := os.Getenv("USER")
	if user == "" {
		user = "root"
	}
	return model.Session{Name: "server", Protocol: model.ProtoSSH, Host: "127.0.0.1", Port: port, Username: user, SSH: model.SSHOptions{IdentityFiles: []string{id}, NoAgent: true}}
}

func TestSaveInsertButton(t *testing.T) {
	a, _ := open(t)
	save := func(text string) (model.ButtonBar, error) {
		return a.SaveBar(model.ButtonBar{ID: "mine", Name: "Mine", Buttons: []model.Button{{Label: "Type", Action: "insert", Value: text}}})
	}
	const literal = `/read {{filename}} \r `
	bar, err := save(literal)
	if err != nil || bar.Buttons[0].Value != literal {
		t.Fatalf("did not preserve literal text: %v, %+v", err, bar)
	}
	for _, text := range []string{"", "   ", "a\r", "\x03", "a\nb", "\x1b[A", "a\tb", "a\u0085b", "a\u2028b", "a\u202eb"} {
		if _, err := save(text); err == nil {
			t.Errorf("accepted %q", text)
		}
	}
}

func TestMacrosInAShell(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.reply["macro"] = map[string]string{"MAC": "7c2e"}
	id := connect(t, a, w, shell(t))
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw-01# ") })
	// The pattern also matches the echo of the command, which must not count.
	if err := a.RunMacro([]string{id}, "find", `echo {{?MAC}} is on G"i1/0/14" of Gi9/9/9\r{{wait 5:(?<port>Gi1/\S+)}}echo port={{$port}}\r{{wait 5:#}}{{if:port=Gi1/0/14}}echo yes\r{{else}}echo no\r{{end}}`, ""); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("find"); j.State != "done" {
		t.Fatal(j.Error)
	}
	w.wait("the last command", func() bool { return strings.Contains(w.text(id), "\r\nyes\r\n") })

	a.RunMacro([]string{id}, "loop", `{{for p:1-3}}echo "<{{$p}}>"\r{{end}}`, "")
	w.wait("the loop", func() bool { return strings.Contains(w.text(id), "\r\n<3>\r\n") })

	a.RunMacro([]string{id}, "stuck", `{{wait 60:never there}}`, "")
	w.wait("the macro to run", func() bool { return len(w.jobs) > 0 && w.jobs[len(w.jobs)-1].Name == "stuck" })
	a.StopJob(w.jobs[len(w.jobs)-1].ID)
	if j := w.finished("stuck"); j.State != "stopped" {
		t.Errorf("stuck: %+v", j)
	}
}

// The prompt of a command can come after the next command was sent. It must not
// end the wait for that one. This device is slow with its prompts and echoes
// what was typed ahead after that.
func TestMacroWithLatePrompts(t *testing.T) {
	// Keep this timing check out of the parallel group. Other terminal tests
	// can delay the shell enough to look like a wait for a missing echo.
	a, w := open(t)
	device := `stty raw -echo
cat | while sleep .1; do
	printf 'sw-01# '
	sleep .2
	IFS= read -r -d $'\r' l
	printf '%s\r\n' "$l"
	case $l in
	login) printf 'Password: '; IFS= read -r -d $'\r' x; printf '\r\ngot=%s\r\n' "$x" ;;
	*) printf 'did %s.\r\n' "$l" ;;
	esac
done`
	id := connect(t, a, w, model.Session{Name: "device", Protocol: model.ProtoLocal, Local: model.LocalOptions{Command: "bash", Args: []string{"-c", device}}})
	w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw-01# ") })
	w.says("macro", map[string]string{"Key": "s3cret"})
	start := time.Now()
	a.RunMacro([]string{id}, "late", `one\r{{wait 5:^did one}}two\r{{wait 5:#}}{{if:^did two\.$}}login\r{{wait 5:Password:}}{{?!Key}}\r{{wait 5:#}}{{if:^got=s3cret$}}end\r{{end}}{{end}}`, "")
	if j := w.finished("late"); j.State != "done" {
		t.Fatalf("%s, output %q", j.Error, w.text(id))
	}
	if d := time.Since(start); d > 2500*time.Millisecond {
		t.Errorf("it took %v, so it waited for an echo that never comes", d)
	}
	w.wait("the last command", func() bool { return strings.Contains(w.text(id), "\r\ndid end.\r\n") })
}

func TestLoginStepsTriggersAndLog(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("confirm", true)
	s := shell(t)
	s.LoginSteps = []model.LoginStep{{Expect: "not here", Send: `x\r`, Optional: true, TimeoutSec: 1}, {Expect: "#", Send: `echo logged-in\r`}}
	log := filepath.Join(t.TempDir(), "session.log")
	s.Logging = model.LogOptions{Auto: "on", Path: log}
	if _, err := a.SaveTrigger(model.Trigger{Name: "answer", Pattern: `^logged-in$`, Action: "send", Value: `echo triggered\r`}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, s)
	w.wait("the trigger", func() bool { return strings.Contains(w.text(id), "\r\ntriggered\r\n") })
	if q := w.questions(); len(q) != 2 || !strings.Contains(q[0], "local sign-in step 2") || !strings.Contains(q[1], "Allow output trigger") {
		t.Fatalf("expected approval for the matched step and its reply, got %v", q)
	}
	a.CloseTab(id)
	b, _ := os.ReadFile(log)
	if !strings.Contains(string(b), "\nlogged-in\n") || strings.Contains(string(b), "\x1b") {
		t.Errorf("log: %q", b)
	}
}

func TestOutputWaitsForTheWindow(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	id := connect(t, a, w, shell(t))
	a.Input(id, "head -c 12000000 /dev/zero | tr '\\0' x; echo; echo the-end\r")
	w.wait("all output", func() bool { return strings.Contains(w.text(id), "\r\nthe-end\r\n") })
	if n := strings.Count(w.text(id), "x"); n < 12000000 {
		t.Errorf("only %d of 12000000 bytes arrived", n)
	}
}

func TestScripts(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	js := filepath.Join(dir, "a.js")
	os.WriteFile(js, []byte(`// Counts files
const out = term.run('echo one; echo two');
print('js', out.split('\n').length, out.includes('two'), session.info().name, args[0]);
const m = (term.sendLine('echo val=42'), term.waitFor(/^val=(\d+)/, 5));
print('group', m.groups[1]);
print('none', term.waitFor('never', 0.2));
fs.write('made.txt', 'x'); print(fs.exists('made.txt'));
throw new Error('on purpose');`), 0o600)
	py := filepath.Join(dir, "b.py")
	os.WriteFile(py, []byte(`import re, sys
out = term.run("echo one; echo two")
print("py", len(out.split("\n")), "two" in out, session.info()["name"], sys.argv[1])
term.send_line("echo val=42")
print("group", term.wait_for(re.compile(r"^val=(?P<n>\d+)"), 5)["groups"][1])
print("none", term.wait_for("never", 0.2))
raise ValueError("on purpose")
`), 0o600)
	for lang, file := range map[string]string{"js": js, "py": py} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			if lang == "py" {
				if _, err := exec.LookPath("python3"); err != nil {
					t.Skip("python3 is not installed")
				}
			}
			a, w := open(t)
			id := connect(t, a, w, shell(t))
			w.wait("a prompt", func() bool { return strings.Contains(w.text(id), "sw-01# ") })
			if err := a.RunScript(id, file, []string{"arg"}); err != nil {
				t.Fatal(err)
			}
			j := w.finished(filepath.Base(file))
			got := strings.ToLower(strings.Join(w.prints, "\n"))
			none := map[string]string{"js": "null", "py": "none"}[lang]
			for _, want := range []string{lang + " 2 true local arg", "group 42", "none " + none} {
				if !strings.Contains(got, want) {
					t.Errorf("%q is missing in %q", want, got)
				}
			}
			if j.State != "failed" || !strings.Contains(j.Error, "on purpose") {
				t.Errorf("ended with %+v", j)
			}
		})
	}
}

func TestScriptFaults(t *testing.T) {
	for src, want := range map[string]string{
		"const a = 1;\nthrow new Error('stop here');": "line 2: Error: stop here",
		"function f() {\n  return x.y;\n}\n\nf();":    "line 2: ReferenceError: x is not defined",
		"print('a');\nconst b = ;\n":                  "line 2: Unexpected token ;",
		"let a = 1;\nlet a = 2;":                      "line 2: Identifier 'a' has already been declared",
		"if (true) {\n":                               "a bracket or a quote is not closed",
		"throw 'text';":                               "line 1: text",
	} {
		a, w := open(t)
		dir := t.TempDir()
		s := &scriptAPI{a: a, t: &Tab{}, file: filepath.Join(dir, "a.js")}
		err := s.javascript(t.Context(), src)
		if err == nil || err.Error() != want || !strings.HasSuffix(strings.Join(w.prints, ""), "a.js, "+want) {
			t.Errorf("%q: %v, printed %q", src, err, w.prints)
		}
	}
}

func TestPythonFaults(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	for src, want := range map[string]string{
		"a = 1\nprint(1/0)":                          "line 2: ZeroDivisionError: division by zero",
		"def f():\n  return x\n\nf()":                "line 2: NameError: name 'x' is not defined",
		"a = 1\nb = = 2":                             "line 2: SyntaxError: invalid syntax",
		"try:\n  1/0\nexcept Exception:\n  int('z')": "line 4: ValueError: invalid literal for int() with base 10: 'z'",
		"import nothing_like_it":                     "line 1: ModuleNotFoundError: No module named 'nothing_like_it'",
		"raise SystemExit('no such switch')":         "no such switch",
	} {
		a, w := open(t)
		s := &scriptAPI{a: a, t: &Tab{}, file: filepath.Join(t.TempDir(), "a.py")}
		os.WriteFile(s.file, []byte(src), 0o600)
		err := s.python(t.Context())
		if got := strings.Join(w.prints, "\n"); err == nil || err.Error() != want || strings.Contains(got, "<") && !strings.Contains(got, "<module>") || strings.Contains(got, "runpy") || strings.Contains(got, s.file) {
			t.Errorf("%q: %v, printed %s", src, err, got)
		}
	}
}

func TestServer(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	id := connect(t, a, w, sshd(t))
	if i := w.tabs[id]; !i.Files || i.Info.CipherOut == "" {
		t.Errorf("info: %+v", i)
	}
	if len(w.asked) != 1 || !strings.HasPrefix(w.asked[0], "hostkey") {
		t.Errorf("asked %v", w.asked)
	}
	exercise(t, a, w, id, true)

	// The older protocol, for devices without SFTP.
	dir := t.TempDir()
	src := filepath.Join(dir, "a file")
	os.WriteFile(src, []byte("content"), 0o600)
	a.ScpUpload(id, src, filepath.Join(dir, "it's up"))
	if j := w.finished("SCP upload"); j.State != "done" || j.Result != "Sent a file as "+filepath.Join(dir, "it's up") {
		t.Fatal(j.Error, j.Result)
	}
	os.WriteFile(filepath.Join(dir, "down"), []byte("mine"), 0o600)
	a.ScpDownload(id, filepath.Join(dir, "it's up"), filepath.Join(dir, "down"))
	if j := w.finished("SCP download"); j.State != "done" || j.Result != "Received "+filepath.Join(dir, "down (2)") {
		t.Fatal(j.Error, j.Result)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "down (2)")); string(b) != "content" {
		t.Errorf("got %q", b)
	}
	if err := a.StartTunnel(id, model.PortForward{Kind: "dynamic", BindPort: 0}, false); err != nil {
		t.Error(err)
	}
	if l, err := a.Tunnels(id); err != nil || len(l) != 1 {
		t.Errorf("tunnels: %v %v", l, err)
	}
}

func TestSFTPOnly(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	s := sshd(t)
	s.Protocol = model.ProtoSFTP
	exercise(t, a, w, connect(t, a, w, s), true)
}

func TestAddImport(t *testing.T) {
	a, _ := open(t)
	dir := t.TempDir()
	put := func(path, data string) {
		os.MkdirAll(filepath.Dir(dir+path), 0o700)
		if err := os.WriteFile(dir+path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	session := func(host, more string) string {
		return "S:\"Protocol Name\"=SSH2\nS:\"Hostname\"=" + host + "\nS:\"Username\"=me\nD:\"[SSH2] Port\"=00000016\n" + more
	}
	put("/Sessions/gate.ini", session("gate.example", ""))
	put("/Sessions/old.ini", session("old.example", ""))
	put("/Sessions/nobody.ini", session("n.example", "S:\"Username\"=\n"))
	put("/Sessions/DC/a.ini", session("10.0.0.1", "S:\"Firewall Name\"=Session:gate\nS:\"Keyword Set\"=mine\n"))
	put("/Sessions/DC/b.ini", session("10.0.0.2", "S:\"Firewall Name\"=Session:old\nS:\"Keyword Set\"=mine\n"))
	put("/Keywords/Mine.ini", "Z:\"Keyword List V2\"=00000001\n \"up\",0000ff00\n")
	put("/KnownHosts/a[10.0.0.1]22.pub", "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAILjiWrlgfLmO1AEpQAqe0jSoummoUKAJOHTeZo9+9s8v\n")
	put("/ButtonBarV5.ini", "Z:\"Mine\"=00000001\n SEND,\"show clock\\r\",\"Clock\"\n")

	r, err := a.ImportSessions("ini", dir)
	if err != nil || len(r.Sessions) != 5 || len(r.Warnings) != 0 {
		t.Fatalf("%v %+v", err, r)
	}
	old := ""
	for _, s := range r.Sessions {
		if s.Name == "old" {
			old = s.ID
		}
	}
	if s := a.State(); len(s.Sessions) != 0 {
		t.Error("reading saved something")
	}
	if err := a.AddImport(r, []string{old}, "Imported"); err != nil {
		t.Fatal(err)
	}
	st := a.State()
	by := map[string]model.Session{}
	for _, s := range st.Sessions {
		by[s.Name] = s
	}
	x := by["a"]
	if len(by) != 4 || x.Folder != "Imported/DC" || x.SSH.Jump[0] != by["gate"].ID || by["b"].SSH.Jump[0] != "me@old.example" {
		t.Errorf("%+v", by)
	}
	if sets := x.Highlight.Sets; len(sets) != 1 || strings.HasPrefix(sets[0].ID, "file:") || x.Highlight.Mode != "sets" {
		t.Errorf("%+v", x.Highlight)
	}
	bar := false
	for _, b := range st.Bars {
		bar = bar || b.Name == "Mine" && b.Buttons[0].Label == "Clock"
	}
	hosts, _ := a.KnownHosts()
	if !bar || len(hosts) != 2 {
		t.Errorf("bar %v, hosts %+v", bar, hosts)
	}

	// Again: the same key is fine, a different one is refused, and without
	// the rule file the sessions fall back to detection.
	r.Rules, r.Bars, r.Sessions = nil, nil, nil
	if err := a.AddImport(r, nil, ""); err != nil {
		t.Error(err)
	}
	// A second look knows what is there, and new sessions use it.
	named := by["nobody"]
	named.Username = "me"
	if _, err := a.SaveSession(named, Passwords{}); err != nil {
		t.Fatal(err)
	}
	r, _ = a.ImportSessions("ini", dir)
	ref := importer.RulePrefix + r.Rules[0].Path
	if len(r.Known) != 5 || r.Known[r.Sessions[0].ID] != x.ID || r.Known[ref] != x.Highlight.Sets[0].ID {
		t.Errorf("%v", r.Known)
	}
	var skip []string
	for _, s := range r.Sessions[1:] {
		skip = append(skip, s.ID)
	}
	more := r
	more.Rules, more.Bars, more.Hosts = nil, nil, nil
	more.Sessions = slices.Clone(r.Sessions)
	more.Sessions[0].Name, more.Sessions[0].SSH.Jump = "c", slices.Clone(r.Sessions[0].SSH.Jump)
	if err := a.AddImport(more, skip, "More"); err != nil {
		t.Error(err)
	}
	found := false
	for _, s := range a.State().Sessions {
		if s.Folder == "More/DC" && s.Name == "c" {
			found = s.SSH.Jump[0] == by["gate"].ID && s.Highlight.Sets[0].ID == x.Highlight.Sets[0].ID
		}
	}
	if !found {
		t.Errorf("not linked to what was there: %+v", a.State().Sessions)
	}
	r, _ = a.ImportSessions("ini", dir)
	r.Rules, r.Bars, r.Hosts, r.Known = nil, nil, r.Hosts[:1], nil
	r.Hosts[0].Line = "10.0.0.1 ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"
	if err := a.AddImport(r, nil, "Again"); err == nil || !strings.Contains(err.Error(), "another key") {
		t.Error(err)
	}
	if hosts, _ := a.KnownHosts(); len(hosts) != 2 {
		t.Errorf("%+v", hosts)
	}
	st = a.State()
	for _, s := range st.Sessions {
		if s.Folder == "Again/DC" && (s.Highlight.Mode != "" || len(s.Highlight.Sets) != 0) {
			t.Errorf("%+v", s.Highlight)
		}
	}
}

func TestRecorder(t *testing.T) {
	r := &recorder{}
	r.typed("en", "sw1>")
	r.typed("able\r", "sw1>en")
	r.shown("sw1>enable") // the echo can come later than Enter
	r.typed("s3cret\r", "Password: ")
	r.shown("Password: ")
	r.typed("sh ru\t\x7f\t\r", "sw1#")
	r.shown("sw1#show running-config")
	r.typed("pin\r", "Token: ")
	r.shown("Token: ***")
	r.typed("a\rb\r", "sw1#")
	r.shown("sw1#a")
	r.shown("output")
	r.typed("lost", "sw1#")
	want := `enable\r{{wait:Password:$}}{{?!Hidden input}}\r{{wait:sw1#$}}sh ru\t\r{{wait:Token:$}}{{?!Hidden input}}\r{{wait:sw1#$}}a\r{{?!Hidden input}}\r`
	if got := r.macro(); got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
}

var protection = vault.Protection{Passphrase: "Purple otter climbs 47 fjords!"}

// The vault asks what protects it before the first password is kept, and for
// the passphrase when a password is to be used.
func TestVaultAsks(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	pw := "pw"
	// Nobody answers with a passphrase, so nothing is saved.
	if _, err := a.SaveCredential(model.Credential{Name: "x", Username: "u"}, &pw); err == nil {
		t.Error("the password seems to be saved")
	}
	if l := a.State().Credentials; len(l) != 0 {
		t.Errorf("a login without its password was saved: %+v", l)
	}
	// Whoever says so gets everything but the password saved.
	w.says("vault-new", map[string]bool{"no": true})
	c, err := a.SaveCredential(model.Credential{Name: "y", Username: "u"}, &pw)
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := a.vault.Get("cred:" + c.ID + ":password"); v != "pw" || a.vault.Status().Mode != vault.ModeNone {
		t.Error("the password is not there until the end, or it is saved")
	}
	if err := a.DeleteCredential(c.ID); err != nil {
		t.Fatal(err)
	}
	w.mu.Lock()
	w.asked = w.asked[:1]
	w.reply["vault-new"], w.reply["vault"] = protection, protection.Passphrase
	w.mu.Unlock()
	c, err = a.SaveCredential(model.Credential{Name: "x", Username: "u"}, &pw)
	if err != nil {
		t.Fatal(err)
	}
	s, err := a.SaveSession(model.Session{Name: "s", Protocol: "ssh", Host: "h"}, Passwords{Login: &pw})
	if err != nil || s.ID == "" || len(w.asked) != 2 {
		t.Fatalf("%v, asked %v", err, w.asked)
	}
	get := func(key string) string {
		v, _ := secrets{a.vault, a, "", nil}.Get(key)
		return v
	}
	a.VaultLock()
	if got := get("cred:" + c.ID + ":password"); got != pw || len(w.asked) != 3 {
		t.Errorf("got %q, asked %v", got, w.asked)
	}
	a.VaultLock()
	w.mu.Lock()
	delete(w.reply, "vault")
	w.mu.Unlock()
	if get("session:"+s.ID+":password") != "" || get("session:"+s.ID+":password") != "" || len(w.asked) != 4 {
		t.Errorf("a refusal is not remembered: %v", w.asked)
	}
}

// After a while without use nothing is left that opens anything.
func TestVaultLocksItself(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.says("vault-new", protection)
	pw := "pw"
	if _, err := a.SaveCredential(model.Credential{Name: "x", Username: "u"}, &pw); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, shell(t))
	a.mu.Lock()
	tab := a.tabs[id]
	a.mu.Unlock()
	fill := func() {
		tab.got.Store("k", "v")
		a.links.got.Store("k", "v")
		a.links.mu.Lock()
		a.links.open["x"] = &link{secret: "token"}
		a.links.logins["x"] = fetchedLogin{password: "p"}
		a.links.mu.Unlock()
	}
	left := func() (n int) {
		count := func(any, any) bool { n++; return true }
		tab.got.Range(count)
		a.links.got.Range(count)
		a.links.mu.Lock()
		defer a.links.mu.Unlock()
		return n + len(a.links.open) + len(a.links.logins)
	}
	fill()
	now := wallClock()
	a.lockIfIdle(now + 14*60)
	if a.vault.Status().Locked || left() != 4 {
		t.Error("locked too early")
	}
	a.lockIfIdle(now + 16*60)
	if !a.vault.Status().Locked || left() != 0 {
		t.Errorf("still open after 16 minutes, %d left", left())
	}
	if w.tabs[id].State != "open" {
		t.Error("a connection was closed")
	}
	open := func() {
		t.Helper()
		if err := a.VaultUnlock(protection.Passphrase); err != nil {
			t.Fatal(err)
		}
	}
	// Moving the mouse after the computer has slept does not keep it open.
	open()
	a.active.Store(now - 3600)
	a.Active()
	if !a.vault.Status().Locked {
		t.Error("open after a night of sleep")
	}
	// Nor does a clock that is set back.
	open()
	a.lockIfIdle(now - 3600)
	if !a.vault.Status().Locked {
		t.Error("open although the clock went back")
	}
	open()
	s := a.settings()
	s.VaultLockMin = 0
	if err := a.SaveSettings(s); err != nil {
		t.Fatal(err)
	}
	a.lockIfIdle(now + 1e6)
	if a.vault.Status().Locked {
		t.Error("locked although that is switched off")
	}
	// Changing the protection needs the passphrase, also while it is open.
	if err := a.VaultProtect("", vault.Protection{Passphrase: a.SuggestPassphrase()}); !errors.Is(err, vault.ErrPassphrase) {
		t.Errorf("changed without the passphrase: %v", err)
	}
}

type heldOutput struct {
	*window
	sizes []int
}

func (w *heldOutput) Emit(event string, data any) {
	if event == "out" {
		m := data.(map[string]any)
		b, err := base64.StdEncoding.DecodeString(m["data"].(string))
		if err != nil || len(b) != m["n"].(int) {
			w.t.Fatal("invalid output")
		}
		w.sizes = append(w.sizes, len(b))
		return
	}
	w.window.Emit(event, data)
}

func TestOutputCredit(t *testing.T) {
	a, w := open(t)
	hold := &heldOutput{window: w}
	a.shell = hold
	info, err := a.NewTab("", &model.Session{Protocol: "local"})
	if err != nil {
		t.Fatal(err)
	}
	tab, _ := a.tab(info.ID)
	tab.show(make([]byte, maxUnacked-100))
	tab.show(make([]byte, flushSize+100))
	a.Ack(info.ID, -1)
	a.Ack(info.ID, 30)
	a.Ack(info.ID, maxUnacked)
	a.Ack(info.ID, flushSize-30)
	if !slices.Equal(hold.sizes, []int{maxUnacked - 100, 100, 30, flushSize - 30}) || tab.unacked != 0 || len(tab.out) != 0 {
		t.Fatal(hold.sizes, tab.unacked)
	}
}

func TestOutputTriggerNeedsApproval(t *testing.T) {
	a, w := open(t)
	if _, err := a.SaveTrigger(model.Trigger{Name: "sensitive", Pattern: "^send-now$", Action: "send", Value: `show {{name}}\r`}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, shell(t))
	tab, _ := a.tab(id)
	tab.onLine("send-now")
	w.wait("approval", func() bool {
		return slices.ContainsFunc(w.jobs, func(j job) bool { return j.Name == "sensitive" && j.State == "stopped" })
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	if !strings.Contains(strings.Join(w.asked, " "), "Allow output trigger") || strings.Contains(w.text(id), "show ") {
		t.Error("untrusted output ran a command")
	}
}

func TestScriptTriggerApproval(t *testing.T) {
	a, w := open(t)
	path, err := a.SaveScript("check.js", "print('ran')")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveTrigger(model.Trigger{Name: "review", Pattern: "^check-now$", Action: "script", Value: path}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, shell(t))
	tab, _ := a.tab(id)
	tab.onLine("check-now")
	w.wait("trigger declined", func() bool {
		return slices.ContainsFunc(w.jobs, func(j job) bool { return j.Name == "review" && j.State == "stopped" })
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	questions := strings.Join(w.asked, " ")
	if strings.Count(questions, "Allow output trigger") != 1 || !strings.Contains(questions, "check.js") || len(w.prints) != 0 {
		t.Fatal(questions, w.prints)
	}
}
