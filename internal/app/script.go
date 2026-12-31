package app

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"

	"github.com/argentumseven/gigaputty/internal/capture"
	"github.com/argentumseven/gigaputty/internal/disk"
	"github.com/argentumseven/gigaputty/internal/history"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/rx"
	"github.com/argentumseven/gigaputty/internal/textstream"
	"github.com/argentumseven/gigaputty/internal/transport"
)

// Scripts drive a terminal in JavaScript or Python. Both languages see the
// same objects; api implements them by name so that they cannot differ.

//go:embed gigaputty.py
var pythonModule string

//go:embed prelude.js
var jsPrelude string

// scriptAPI is what a script can do.
type scriptAPI struct {
	a       *App
	t       *Tab // the tab the script talks to; changes with session.open
	pos     textstream.Pos
	file    string
	source  []byte
	args    []string
	own     []string // tabs opened by the script
	prompt  string   // last implicit prompt seen after a successful command
	printed bool
}

func (s *scriptAPI) print(text string) {
	if strings.TrimSpace(text) != "" {
		s.printed = true
	}
	s.a.shell.Emit("print", map[string]any{"tab": s.t.ID, "script": filepath.Base(s.file), "text": text})
}

func msOr(v float64, d time.Duration) time.Duration {
	if v <= 0 {
		return d
	}
	return time.Duration(v * float64(time.Second))
}

type pattern struct {
	Text    string `json:"text"`
	Literal bool   `json:"literal"`
	Case    bool   `json:"case"`
}

func (s *scriptAPI) wait(ctx context.Context, pats []pattern, timeout float64) (*textstream.Match, error) {
	var res []*rx.Regexp
	for _, p := range pats {
		if p.Literal {
			p.Text = rx.Quote(p.Text)
		}
		re, err := rx.Compile(p.Text, p.Case)
		if err != nil {
			return nil, err
		}
		res = append(res, re)
	}
	if len(res) == 0 {
		return nil, errors.New("nothing to wait for")
	}
	wctx, cancel := context.WithTimeout(ctx, msOr(timeout, 30*time.Second))
	defer cancel()
	m, err := s.t.stream.Wait(wctx, s.pos, res...)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, nil // time ran out
	}
	s.pos = m.Next
	return m, nil
}

func (s *scriptAPI) send(ctx context.Context, text string) error {
	s.pos = s.t.stream.Mark()
	s.prompt = ""
	return s.t.send(ctx, text)
}

// A quiet line can still be an unfinished banner or a request for input.
// Include simple shell prompts without a host, which history doesn't parse.
var shellPrompt = regexp.MustCompile(`^([a-zA-Z_][\w.-]*)?[$%]$|^[#>]$`)

func scriptPrompt(line string) bool {
	return !history.AskingForCredentials(line) && !capture.AtPager(line) &&
		(history.IsPrompt(line) || shellPrompt.MatchString(line))
}

// call runs one function of the API.
func (s *scriptAPI) call(ctx context.Context, name string, raw []json.RawMessage) (any, error) {
	if err := s.a.requireOpen(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	arg := func(i int, v any) {
		if i < len(raw) {
			json.Unmarshal(raw[i], v)
		}
	}
	str := func(i int) (v string) { arg(i, &v); return }
	num := func(i int) (v float64) { arg(i, &v); return }
	switch name {
	case "print":
		s.print(str(0))
		return nil, nil
	case "sleep":
		select {
		case <-time.After(time.Duration(num(0) * float64(time.Second))):
			return nil, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	case "term.send":
		return nil, s.send(ctx, str(0))
	case "term.macro":
		return nil, s.t.runMacro(ctx, str(0), nil)
	case "term.wait":
		var pats []pattern
		arg(0, &pats)
		m, err := s.wait(ctx, pats, num(1))
		if m == nil {
			return nil, err
		}
		return m, nil
	case "term.run":
		// Sends a command and returns its output, without echo and prompt.
		cmd := str(0)
		var prompt string
		var pats []pattern
		arg(1, &pats)
		if len(pats) == 0 {
			prompt = strings.TrimSpace(s.t.stream.Current())
			if prompt == "" || s.prompt != prompt {
				// A banner or the first fragment of a prompt can be on screen
				// already. Only infer a prompt from a settled command line.
				timeout := min(10*time.Second, msOr(num(2), 10*time.Second))
				wctx, cancel := context.WithTimeout(ctx, timeout)
				err := s.t.stream.WaitIdle(wctx, min(200*time.Millisecond, timeout/2), func(line string) bool {
					prompt = strings.TrimSpace(line)
					return scriptPrompt(prompt)
				})
				cancel()
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				if err != nil {
					return nil, errors.New("term.run could not recognize a stable command prompt. Check the terminal or pass a prompt as the second argument")
				}
			}
			pats = []pattern{{Text: `^\s*` + rx.Quote(prompt) + `\s*$`, Case: true}}
		}
		if err := s.send(ctx, cmd+"\r"); err != nil {
			return nil, err
		}
		start := s.pos
		s.pos = textstream.Pos{Line: start.Line + 1} // the prompt now on screen does not count
		m, err := s.wait(ctx, pats, num(2))
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, errors.New("the command did not finish in time. Check the terminal before retrying")
		}
		s.prompt = prompt
		return strings.TrimRight(m.Before, "\n"), nil
	case "term.idle":
		wctx, cancel := context.WithTimeout(ctx, msOr(num(1), 30*time.Second))
		defer cancel()
		err := s.t.stream.WaitIdle(wctx, msOr(num(0), 500*time.Millisecond), nil)
		return err == nil, ctx.Err()
	case "term.tail":
		return s.t.stream.Tail(max(1, int(num(0)))), nil
	case "term.line":
		return s.t.stream.Current(), nil
	case "term.break":
		return nil, s.t.sendBreak(ctx, 0)
	case "session.info":
		i := s.t.info()
		return map[string]any{"name": i.Session.Name, "host": i.Session.Host, "port": i.Session.Port, "protocol": i.Session.Protocol, "username": i.Session.Username,
			"folder": i.Session.Folder, "tags": i.Session.Tags, "notes": i.Session.Notes, "criticality": i.Session.Criticality, "connected": i.State == "open", "info": i.Info}, nil
	case "session.list":
		tree, err := s.a.store.Sessions()
		out := []map[string]any{}
		for _, x := range tree.Sessions {
			out = append(out, map[string]any{"name": x.Name, "folder": x.Folder, "host": x.Host, "protocol": x.Protocol, "tags": x.Tags, "criticality": x.Criticality})
		}
		return out, err
	case "session.open":
		return nil, s.open(ctx, str(0))
	case "session.close":
		s.a.CloseTab(s.t.ID)
		return nil, nil
	case "ui.ask":
		var out map[string]string
		q := map[string]any{"label": or(str(0), "Value"), "default": str(1), "secret": str(2) == "secret"}
		var choices []string
		arg(3, &choices)
		if len(choices) > 0 {
			q["choices"] = choices
		}
		if err := s.a.ask(ctx, s.t.ID, "macro", []any{q}, &out); err != nil {
			return nil, err
		}
		return out[q["label"].(string)], nil
	case "ui.confirm":
		var ok bool
		err := s.a.ask(ctx, s.t.ID, "confirm", map[string]string{"text": str(0)}, &ok)
		if err != nil && ctx.Err() == nil {
			return false, nil
		}
		return ok, err
	case "ui.notify":
		s.a.shell.Emit("notice", map[string]any{"tab": s.t.ID, "text": str(0)})
		return nil, nil
	case "ui.openFile":
		list, err := s.a.shell.OpenFiles(or(str(0), "Open"), false)
		if err != nil || len(list) == 0 {
			return nil, err
		}
		return list[0], nil
	case "ui.saveFile":
		p, err := s.a.shell.SaveFile(or(str(0), "Save"), str(1))
		if p == "" {
			return nil, err
		}
		return p, err
	case "python.source":
		p := s.path(str(0))
		if !s.a.managedScript(p) || !strings.EqualFold(filepath.Ext(p), ".py") {
			return nil, errors.New("choose a Python module in the profile scripts folder")
		}
		return s.a.scriptSource(p)
	case "fs.read":
		p := s.path(str(0))
		if s.a.managedScript(p) {
			return s.a.ReadScript(p)
		}
		b, err := os.ReadFile(p)
		return string(b), err
	case "fs.write", "fs.append":
		p := s.path(str(0))
		if s.a.managedScript(p) {
			return nil, s.a.store.Profile.Update(p, func(before []byte) ([]byte, error) {
				if name == "fs.write" {
					before = nil
				}
				return append(before, str(1)...), nil
			})
		}
		if name == "fs.write" {
			return nil, disk.Write(p, []byte(str(1)))
		}
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(str(1))
		return nil, errors.Join(err, f.Close())
	case "fs.list":
		des, err := os.ReadDir(s.path(str(0)))
		out := []string{}
		for _, d := range des {
			out = append(out, d.Name())
		}
		return out, err
	case "fs.exists":
		_, err := os.Stat(s.path(str(0)))
		return err == nil, nil
	}
	return nil, errors.New("unknown function " + name)
}

// path resolves names relative to the script.
func (s *scriptAPI) path(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, rest)
		}
	}
	if filepath.IsAbs(p) {
		return p
	}
	return filepath.Join(filepath.Dir(s.file), p)
}

// open connects a saved session in a new tab and switches the script to it.
func (s *scriptAPI) open(ctx context.Context, name string) error {
	x, err := s.a.sessionByName(name)
	if err != nil {
		return err
	}
	if err = s.a.approveScript(ctx, s.t.ID, s.file, *x, "", nil); err != nil {
		return err
	}
	t, err := s.a.openTab(ctx, x)
	if err == nil {
		s.t, s.own = t, append(s.own, t.ID)
		s.pos, s.prompt = textstream.Pos{}, ""
	}
	return err
}

// sessionByName finds a session by its name, its path or its ID.
func (a *App) sessionByName(name string) (*model.Session, error) {
	tree, err := a.store.Sessions()
	if err != nil {
		return nil, err
	}
	for _, fits := range []func(*model.Session) bool{
		func(x *model.Session) bool { return x.ID == name },
		func(x *model.Session) bool { return strings.EqualFold(strings.Trim(x.Folder+"/"+x.Name, "/"), name) },
		func(x *model.Session) bool { return strings.EqualFold(x.Name, name) },
	} {
		if i := slices.IndexFunc(tree.Sessions, func(x model.Session) bool { return fits(&x) }); i >= 0 {
			return &tree.Sessions[i], nil
		}
	}
	return nil, fmt.Errorf("there is no session named %q", name)
}

// openTab opens a terminal in the window and waits until it is connected.
func (a *App) openTab(ctx context.Context, x *model.Session) (*Tab, error) {
	if x.ID != "" {
		current, err := a.session(x.ID)
		if err != nil {
			return nil, err
		}
		if !same(*current, *x) {
			return nil, errors.New("the saved session changed. Review it before connecting")
		}
	}
	info, err := a.NewTab("", x)
	if err != nil {
		return nil, err
	}
	t, err := a.tab(info.ID)
	if err != nil {
		return nil, err
	}
	a.shell.Emit("opened", info) // the window adds a terminal
	a.Start(info.ID, 0, 0)
	for {
		select {
		case <-ctx.Done():
			return t, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
		switch i := t.info(); i.State {
		case "open":
			return t, nil
		case "closed":
			return t, fmt.Errorf("%s: %s", or(x.Name, x.Host), or(i.Error, "could not connect"))
		}
	}
}

// ScriptFile is an entry of the script list.
type ScriptFile struct {
	Path     string `json:"path"`
	Name     string `json:"name"`
	Language string `json:"language"`
	About    string `json:"about,omitempty"` // first comment line
}

func (a *App) scriptDir() string {
	return or(a.settings().ScriptDir, filepath.Join(a.store.Dir, "scripts"))
}

// ScriptList is the content of the script folder.
type ScriptList struct {
	Dir   string       `json:"dir"`
	Files []ScriptFile `json:"files"`
}

// Scripts lists the script folder.
func (a *App) Scripts() (ScriptList, error) {
	dir := a.scriptDir()
	out := []ScriptFile{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || len(out) > 2000 {
			return nil
		}
		f := ScriptFile{Path: p}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".js":
			f.Language = "JavaScript"
		case ".py":
			f.Language = "Python"
		default:
			return nil
		}
		f.Name, _ = filepath.Rel(dir, p)
		if info, err := d.Info(); err == nil && info.Size() <= 1<<20 {
			if text, err := a.ReadScript(p); err == nil {
				l, _, _ := strings.Cut(text[:min(300, len(text))], "\n")
				if l = strings.TrimSpace(l); strings.HasPrefix(l, "//") || strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "#!") {
					f.About = strings.TrimSpace(strings.TrimLeft(l, "/#"))
				}
			}
		}
		out = append(out, f)
		return nil
	})
	return ScriptList{dir, out}, err
}

func (a *App) managedScript(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	rel, err := filepath.Rel(filepath.Join(a.store.Dir, "scripts"), path)
	return (ext == ".py" || ext == ".js") && err == nil && filepath.IsLocal(rel)
}

// Load scripts managed by this profile only if their authentication succeeds.
// Explicit external files remain usable with other editors.
func (a *App) scriptSource(path string) ([]byte, error) {
	if a.managedScript(path) {
		return a.store.Profile.Read(path)
	}
	return a.store.Profile.ReadSelected(path)
}

func (a *App) ReadScript(path string) (string, error) {
	b, err := a.scriptSource(path)
	return string(b), err
}

// SaveScript writes a script. A bare name goes to the script folder.
func (a *App) SaveScript(path, text string) (string, error) {
	if !filepath.IsAbs(path) {
		if !filepath.IsLocal(path) {
			return "", errors.New("this is not a file name")
		}
		path = filepath.Join(a.scriptDir(), path)
	}
	if e := strings.ToLower(filepath.Ext(path)); e != ".js" && e != ".py" {
		path += ".js"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	write := disk.Write
	if a.managedScript(path) {
		write = a.store.Profile.Write
	}
	return path, a.changed("scripts", write(path, []byte(text)))
}

// DeleteScript is limited to regular scripts in the configured library.
// An editor can also open arbitrary external paths, which are never removed.
func (a *App) DeleteScript(path string) error {
	if err := a.allowed("scripts"); err != nil {
		return err
	}
	dir := a.scriptDir()
	if filepath.IsAbs(path) {
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		path = rel
	}
	ext := strings.ToLower(filepath.Ext(path))
	if !filepath.IsLocal(path) || (ext != ".js" && ext != ".py") {
		return errors.New("choose a Python or JavaScript file in the scripts folder")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("only regular script files can be deleted")
	}
	return a.changed("scripts", root.Remove(path))
}

// RunScript starts a script in a tab. A relative path is looked up in the
// script folder.
func (a *App) RunScript(tab, path string, args []string) error {
	return a.RunScriptAt(tab, 0, path, args)
}

// RunScriptAt checks the intended connection before opening the script.
func (a *App) RunScriptAt(tab string, generation int, path string, args []string) error {
	return a.runScript(a.ctx, tab, generation, path, args, nil)
}

func (a *App) approveScript(ctx context.Context, tab, file string, target model.Session, check string, via *trigger) error {
	production := (target.Production || check != "") && target.Protocol != model.ProtoLocal
	if !production && via == nil {
		return nil
	}
	title, accept := "Run script on production?", "Run the script"
	name := or(target.Name, target.Host)
	if check != "" {
		title = "Review script target"
	} else if production {
		name += " (production)"
	}
	text := "Run " + filepath.Base(file) + " on " + name + "? The script can send commands and access session data."
	if check != "" {
		text = check + " " + text
	}
	if via != nil {
		title, accept = "Allow output trigger “"+via.Name+"”?", "Allow once"
		text = "Terminal output requested a script. Only allow this on a trusted connection. " + text
	}
	ok := false
	q := map[string]any{
		"title": title, "text": text, "ok": accept, "danger": true,
		"code": fmt.Sprintf("%s  %s  %d", target.Protocol, target.Host, target.Port),
	}
	localTrigger := via != nil && target.Protocol == model.ProtoLocal
	if localTrigger {
		q["safe"], q["ok"] = true, "Run once"
		q["text"] = "Run “" + filepath.Base(file) + "” for the local shell “" + or(name, "Local shell") + "”? This script can run commands and access files on this computer."
		delete(q, "code")
	}
	if err := a.ask(ctx, tab, "confirm", q, &ok); err != nil {
		return err
	}
	if !ok || localTrigger && !a.triggerActive(via) {
		return transport.ErrCanceled
	}
	return nil
}

func (a *App) runScript(ctx context.Context, tab string, generation int, path string, args []string, via *trigger) error {
	if err := a.requireOpen(); err != nil {
		return err
	}
	t, err := a.tab(tab)
	if err != nil {
		return err
	}
	if err := a.allowed("scripts"); err != nil {
		return err
	}
	t.mu.Lock()
	target, check := t.session, t.productionCheck
	life, gen, open := t.life, t.gen, !t.closed && t.state == "open"
	t.mu.Unlock()
	if !open || generation != 0 && generation != gen || life == nil || life.Err() != nil || ctx.Err() != nil {
		return errNotConnected
	}
	ctx = bindAttempt(ctx, t, life)
	if !filepath.IsAbs(path) {
		path = filepath.Join(a.scriptDir(), path)
	}
	src, err := a.scriptSource(path)
	if err != nil {
		return err
	}
	// Read the exact source first. A prompt can remain open across an edit.
	if err := a.approveScript(ctx, tab, path, target, check, via); err != nil {
		return err
	}
	if err := a.requireOpen(); err != nil {
		return err
	}
	t.mu.Lock()
	valid := t.gen == gen && t.life == life && !t.closed && t.state == "open" && t.session.Production == target.Production && t.productionCheck == check
	t.mu.Unlock()
	if !valid || ctx.Err() != nil {
		return errNotConnected
	}
	if args == nil {
		args = []string{}
	}
	if via != nil {
		// The trigger job ends as soon as the script starts. Keep the
		// script bound to this connection until its own job finishes.
		ctx = bindAttempt(life, t, life)
	}
	s := &scriptAPI{a: a, t: t, file: path, source: src, args: args, pos: t.stream.Mark()}
	a.start(ctx, t.ID, "script", filepath.Base(path), func(ctx context.Context, j *job) error {
		var err error
		if strings.EqualFold(filepath.Ext(path), ".py") {
			err = s.python(ctx)
		} else {
			err = s.javascript(ctx, string(src))
		}
		if err == nil && !s.printed {
			a.result(j, "Finished without output")
		}
		return err
	})
	return nil
}

func (s *scriptAPI) javascript(ctx context.Context, src string) error {
	vm := goja.New()
	stop := context.AfterFunc(ctx, func() { vm.Interrupt("stopped") })
	defer stop()
	vm.Set("__call", func(c goja.FunctionCall) goja.Value {
		var args []json.RawMessage
		if err := json.Unmarshal([]byte(c.Argument(1).String()), &args); err != nil {
			panic(vm.NewTypeError(err.Error()))
		}
		v, err := s.call(ctx, c.Argument(0).String(), args)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		b, err := json.Marshal(v)
		if err != nil {
			panic(vm.NewGoError(err))
		}
		return vm.ToValue(string(b))
	})
	vm.Set("args", s.args)
	if _, err := vm.RunScript("prelude", jsPrelude); err != nil {
		return err
	}
	// Wrapped so that "return" ends the script. Line numbers stay right.
	_, err := vm.RunScript(filepath.Base(s.file), "(function () {"+src+"\n})()")
	var in *goja.InterruptedError
	if errors.As(err, &in) {
		return context.Canceled
	}
	if err == nil {
		return nil
	}
	msg := scriptFault(err, filepath.Base(s.file), strings.Count(src, "\n")+1)
	s.print(filepath.Base(s.file) + ", " + msg)
	return errors.New(msg)
}

// scriptFault says what went wrong in a script and in which of its lines.
func scriptFault(err error, file string, lines int) string {
	line, msg := 0, err.Error()
	var ex *goja.Exception
	if errors.As(err, &ex) {
		if msg = "nothing"; ex.Value() != nil {
			msg = ex.Value().String()
		}
		for _, f := range ex.Stack() {
			if f.SrcName() == file {
				line = f.Position().Line
				break
			}
		}
	}
	if m := syntaxAt.FindStringSubmatch(msg); m != nil {
		line, _ = strconv.Atoi(m[2])
		if msg = m[1]; line > lines { // in what is put around the script
			return "a bracket or a quote is not closed"
		}
	}
	msg = strings.TrimPrefix(msg, "GoError: ")
	if line > 0 {
		return fmt.Sprintf("line %d: %s", line, msg)
	}
	return msg
}

var syntaxAt = regexp.MustCompile(`^(?:SyntaxError: )+(.+) at .*:(\d+):\d+$`)

func (a *App) pythonPath() (string, error) {
	if p := a.settings().PythonPath; p != "" {
		return p, nil
	}
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"py", "python", "python3"}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p, nil
		}
	}
	return "", errors.New("Python is not installed, or its path is not set in the settings")
}

// python runs the script in a Python process that talks JSON lines over its
// standard streams.
func (s *scriptAPI) python(ctx context.Context) error {
	if err := s.a.allowed("python"); err != nil {
		return err
	}
	bin, err := s.a.scriptPython()
	if err != nil {
		return err
	}
	src := s.source
	if src == nil {
		src, err = s.a.scriptSource(s.file)
		if err != nil {
			return err
		}
	}
	cmd := exec.CommandContext(ctx, bin, append([]string{"-I", "-B", "-X", "utf8", "-u", "-c", pythonModule, s.file}, s.args...)...)
	cmd.Dir = filepath.Dir(s.file)
	hideWindow(cmd)
	wholeTree(cmd)
	// Something that it started can hold on to the streams.
	cmd.WaitDelay = 2 * time.Second
	in, err1 := cmd.StdinPipe()
	out, err2 := cmd.StdoutPipe()
	var stderr strings.Builder
	cmd.Stderr = &limited{w: &stderr, n: 64 << 10}
	if err := errors.Join(err1, err2, cmd.Start()); err != nil {
		return err
	}
	defer context.AfterFunc(ctx, func() { out.Close() })()
	r := bufio.NewReader(out)
	enc := json.NewEncoder(in)
	// Source travels through the existing pipe, never in argv or a temp file.
	var modules string
	if s.a.store.Profile != nil && s.a.managedScript(s.file) {
		modules = filepath.Join(s.a.store.Dir, "scripts")
	}
	if err := enc.Encode([]any{src, modules}); err != nil {
		in.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	incomplete := false
	for {
		l, err := r.ReadBytes('\n')
		if len(l) > 0 {
			var req struct {
				Fn   string            `json:"fn"`
				Args []json.RawMessage `json:"args"`
			}
			if json.Unmarshal(l, &req) != nil || req.Fn == "" {
				s.print(strings.TrimRight(string(l), "\r\n"))
				continue
			}
			if req.Fn == "incomplete" {
				incomplete = true
				continue
			}
			if req.Fn == "printed" { // by a program that the script started
				var text string
				if len(req.Args) == 1 && json.Unmarshal(req.Args[0], &text) == nil {
					s.print(text)
				}
				continue
			}
			v, err := s.call(ctx, req.Fn, req.Args)
			reply := map[string]any{"value": v}
			if err != nil {
				reply = map[string]any{"error": err.Error()}
			}
			enc.Encode(reply)
		}
		if err != nil {
			break
		}
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		incomplete, err = true, nil
	}
	if incomplete {
		s.print("Warning: a child program kept an output stream open. Some output may be missing.")
	}
	if msg := strings.TrimSpace(stderr.String()); msg != "" {
		if err != nil {
			msg, short := pythonFault(msg, s.file)
			s.print(msg)
			return errors.New(short)
		}
		s.print(msg)
	}
	return err
}

// pythonFault leaves out the steps that are not the script's own and names the
// line in one sentence.
func pythonFault(msg, file string) (all, short string) {
	name := filepath.Base(file)
	msg = strings.ReplaceAll(strings.ReplaceAll(msg, "\r\n", "\n"), `"`+file+`"`, `"`+name+`"`)
	msg = notOwnSteps.ReplaceAllString(msg, "")
	short = strings.TrimSpace(msg[strings.LastIndexByte(msg, '\n')+1:])
	at := regexp.MustCompile(`File "`+regexp.QuoteMeta(name)+`", line (\d+)`).FindAllStringSubmatch(msg, -1)
	if len(at) > 0 {
		short = "line " + at[len(at)-1][1] + ": " + short
	}
	return msg, short
}

var notOwnSteps = regexp.MustCompile(`(?m)^  File "<(?:frozen runpy|string)>".*\n(?:    .*\n)*`)

type limited struct {
	w io.Writer
	n int
}

func (l *limited) Write(b []byte) (int, error) {
	k := min(len(b), l.n)
	l.n -= k
	l.w.Write(b[:k])
	return len(b), nil
}
