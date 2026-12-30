package app

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// onWSL as the place of a command line tool is the Linux inside of Windows.
const onWSL = "wsl"

// runner finds out where the tools of a connection run.
func (a *App) runner(on string) (automation.Runner, error) {
	if err := a.requireOpen(); err != nil {
		return nil, err
	}
	if err := a.allowed("automation"); err != nil {
		return nil, err
	}
	switch on {
	case "":
		return thisComputer{}, nil
	case onWSL:
		return &automation.Shell{Name: "Linux on this computer", Start: func(ctx context.Context, command string, out, errs io.Writer) error {
			// Without a shell in between, which would change the quotes.
			script, _ := strings.CutPrefix(command, "sh -lc ")
			return start(exec.CommandContext(ctx, "wsl.exe", "-e", "sh", "-lc", unquote(script)), out, errs)
		}}, nil
	}
	s, err := a.session(on)
	if err != nil {
		return nil, errors.New("the session where the tools run does not exist any more")
	}
	return &automation.Shell{Name: s.Name, Start: func(ctx context.Context, command string, out, errs io.Writer) error {
		var run *ssh.Session
		for try := 0; ; try++ {
			c, err := a.toolSSH(ctx, *s, try > 0)
			if err != nil {
				return err
			}
			if run, err = c.NewSession(); err == nil {
				break
			} else if try > 0 {
				return err
			}
		}
		defer run.Close()
		run.Stdout, run.Stderr = out, errs
		defer context.AfterFunc(ctx, func() { run.Close() })()
		err := run.Run(command)
		var e *ssh.ExitError
		if errors.As(err, &e) {
			return &automation.ExitError{Program: "sh", Code: e.ExitStatus()}
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return err
	}}, nil
}

// unquote undoes automation.Quote.
func unquote(s string) string {
	if len(s) > 1 && s[0] == '\'' {
		return strings.ReplaceAll(s[1:len(s)-1], `'\''`, "'")
	}
	return s
}

type toolClient struct {
	session model.Session
	client  *transport.SSHClient
}

// toolSSH uses the connection of an open tab, or opens one of its own that
// stays for the next time.
func (a *App) toolSSH(ctx context.Context, expected model.Session, fresh bool) (*transport.SSHClient, error) {
	id := expected.ID
	s, err := a.session(id)
	if err != nil {
		return nil, err
	}
	if !same(*s, expected) {
		return nil, errors.New("the session for these tools changed. Review the connection and reopen it before running commands")
	}
	if !fresh {
		for _, t := range a.allTabs() {
			t.mu.Lock()
			c, ok := t.conn.(*transport.SSHConn)
			reuse := ok && !t.temporary && !t.deleted && t.pending == nil && t.state == "open" && t.session.ID == id && same(t.session, expected)
			t.mu.Unlock()
			if reuse {
				return c.Client, nil
			}
		}
	}
	a.links.toolsMu.Lock()
	defer a.links.toolsMu.Unlock()
	if c, ok := a.links.tools[id]; ok {
		if !fresh && same(c.session, expected) {
			return c.client, nil
		}
		c.client.Close()
		delete(a.links.tools, id)
		a.links.got.Clear()
	}
	if quiet(ctx) {
		return nil, errors.New("the session where the tools run is not open")
	}
	if s.Protocol != model.ProtoSSH && s.Protocol != "" {
		return nil, errors.New(s.Name + " is no SSH session, so no tools can run there")
	}
	g := a.settings()
	o := a.options(s, &g, &prompter{a: a}, &a.links.got)
	if err := o.Prepare(ctx, o); err != nil {
		return nil, err
	}
	c, err := transport.DialSSH(ctx, o)
	if err != nil {
		return nil, err
	}
	a.links.tools[id] = toolClient{expected, c}
	return c, nil
}

// thisComputer runs programs here.
type thisComputer struct{}

func (thisComputer) Where() string { return "this computer" }

func localDir(dir string) string {
	if home, err := os.UserHomeDir(); err == nil && (dir == "" || dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`)) {
		return filepath.Join(home, strings.TrimPrefix(dir, "~"))
	}
	return dir
}

// Programs that were started from a desktop do not know the places that a
// shell adds to its PATH.
func morePlaces() []string {
	if runtime.GOOS == "windows" {
		return nil
	}
	home, _ := os.UserHomeDir()
	return []string{"/usr/local/bin", "/opt/homebrew/bin", "/snap/bin", filepath.Join(home, ".local", "bin"), filepath.Join(home, "bin")}
}

func (thisComputer) Run(ctx context.Context, dir string, env, args []string, out, errs io.Writer) error {
	name, path := args[0], os.Getenv("PATH")
	for _, p := range morePlaces() {
		if !slices.Contains(filepath.SplitList(path), p) {
			path += string(filepath.ListSeparator) + p
		}
		if _, err := exec.LookPath(name); err != nil && !strings.ContainsAny(name, `/\`) {
			if q := filepath.Join(p, name); isFile(q) {
				name = q
			}
		}
	}
	c := exec.CommandContext(ctx, name, args[1:]...)
	c.Dir = localDir(dir)
	c.Env = append(append(os.Environ(), "PATH="+path), env...)
	finish := interruptible(c)
	err := start(c, out, errs)
	if ctx.Err() != nil {
		finish()
		return ctx.Err()
	}
	var e *automation.ExitError
	if errors.As(err, &e) {
		e.Program = args[0]
	}
	return err
}

func isFile(p string) bool {
	i, err := os.Stat(p)
	return err == nil && !i.IsDir()
}

func start(c *exec.Cmd, out, errs io.Writer) error {
	hideWindow(c)
	c.Stdout, c.Stderr = out, errs
	c.WaitDelay = 10 * time.Second
	err := c.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		// It ended well, but something that it started still has its output.
		io.WriteString(errs, "Warning: a child program kept an output stream open. Some output may be missing.\n")
		return nil
	}
	var e *exec.ExitError
	switch {
	case errors.As(err, &e) && e.ExitCode() >= 0:
		return &automation.ExitError{Program: filepath.Base(c.Path), Code: e.ExitCode()}
	case errors.Is(err, exec.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		if !dirExists(c.Dir) {
			return errors.New("the folder " + c.Dir + " does not exist")
		}
		return &automation.ExitError{Program: filepath.Base(c.Path), Code: 127}
	}
	return err
}

func dirExists(p string) bool {
	i, err := os.Stat(p)
	return p == "" || err == nil && i.IsDir()
}

func (thisComputer) Files(ctx context.Context, dir string, ends ...string) ([]automation.File, error) {
	root := localDir(dir)
	var out []automation.File
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == root {
				return errors.New("the folder " + root + " cannot be read")
			}
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || strings.Contains(rel, "/")) {
				return fs.SkipDir
			}
			return ctx.Err()
		}
		if len(out) >= 400 || !slices.ContainsFunc(ends, func(e string) bool { return strings.HasSuffix(rel, e) }) {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, 4000))
		out = append(out, automation.File{Name: rel, Head: string(b)})
		return nil
	})
	return out, err
}

func (thisComputer) Remove(_ context.Context, dir, name string) error {
	err := os.Remove(filepath.Join(localDir(dir), filepath.FromSlash(name)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (thisComputer) Folder(_ context.Context, dir, name string) error {
	p := filepath.Join(localDir(dir), filepath.FromSlash(name))
	if err := planDirectory(filepath.Join(p, "plan")); err != nil {
		return err
	}
	if err := os.MkdirAll(p, 0o700); err != nil {
		return err
	}
	return os.Chmod(p, 0o700)
}
