package automation

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Shell is a Runner on a computer with a POSIX shell.
type Shell struct {
	Name string
	// Start runs a command line until it ends. A code other than 0 has to be
	// reported as an ExitError.
	Start func(ctx context.Context, command string, in io.Reader, out, errs io.Writer) error
}

func (s *Shell) Where() string { return s.Name }

const mark = "\x1eGP"

// started drops what a login shell prints before the program begins.
type started struct {
	w    io.Writer
	mu   sync.Mutex
	head []byte
	pid  int
}

func (m *started) Write(p []byte) (int, error) {
	m.mu.Lock()
	if m.pid != 0 {
		m.mu.Unlock()
		return m.w.Write(p)
	}
	defer m.mu.Unlock()
	m.head = append(m.head, p...)
	_, rest, ok := bytes.Cut(m.head, []byte(mark))
	if !ok {
		return len(p), nil
	}
	id, rest, ok := bytes.Cut(rest, []byte("\n"))
	if !ok {
		return len(p), nil
	}
	if m.pid, _ = strconv.Atoi(string(id)); m.pid == 0 {
		m.pid = -1
	}
	if len(rest) > 0 {
		if _, err := m.w.Write(rest); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (m *started) id() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.pid
}

func home(dir string) string {
	switch {
	case dir == "" || dir == "~":
		return `"$HOME"`
	case strings.HasPrefix(dir, "~/"):
		return `"$HOME"/` + Quote(dir[2:])
	}
	return Quote(dir)
}

// morePlaces are where programs are that a login shell may not look for.
const morePlaces = `PATH="$PATH:$HOME/.local/bin:/usr/local/bin:/opt/homebrew/bin:/snap/bin:/var/lib/rancher/rke2/bin"; `

func (s *Shell) script(ctx context.Context, script string, out, errs io.Writer) error {
	return s.Start(ctx, Login(morePlaces+script), nil, out, errs)
}

// Login is a command line for a script, as the login shell may be anything.
func Login(script string) string { return "sh -lc " + Quote(script) }

// InHome is a script that turns into a program, in the home folder.
func InHome(args []string) string {
	words := make([]string, len(args))
	for i, x := range args {
		words[i] = Quote(x)
	}
	return morePlaces + "cd && exec " + strings.Join(words, " ")
}

// tree lists a program and all that it has started, which Ctrl+C in a terminal
// would reach as well.
const tree = `tree() { for c in $(ps -A -o pid= -o ppid= | awk -v p="$1" '$2 == p { print $1 }'); do tree "$c"; done; echo "$1"; }; `

func (s *Shell) Run(ctx context.Context, dir string, env, args []string, out, errs io.Writer) error {
	words := []string{"env"}
	for _, x := range append(append([]string{}, env...), args...) {
		words = append(words, Quote(x))
	}
	command := strings.Join(words, " ")
	if out == errs {
		command += " 2>&1"
	}
	m := &started{w: out}
	// The program gets time to stop properly when it is interrupted.
	run, stop := context.WithCancel(context.WithoutCancel(ctx))
	defer stop()
	defer context.AfterFunc(ctx, func() {
		for i, sig := range []string{"INT", "TERM"} {
			if pid := m.id(); pid > 0 {
				c, end := context.WithTimeout(run, 10*time.Second)
				s.script(c, tree+"kill -"+sig+" $(tree "+strconv.Itoa(pid)+")", io.Discard, io.Discard)
				end()
			}
			select {
			case <-time.After(time.Duration(8-4*i) * time.Second):
			case <-run.Done():
				return
			}
		}
		stop()
	})()
	err := s.script(run, "cd -- "+home(dir)+` && printf '\036GP%s\n' "$$" && exec `+command, m, errs)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if e, ok := err.(*ExitError); ok && len(args) > 0 {
		e.Program = args[0]
	}
	return err
}

// Feed runs a program that reads from in. Nothing of it stays when ctx ends, as
// its input ends then too.
func (s *Shell) Feed(ctx context.Context, args []string, in io.Reader, out, errs io.Writer) error {
	return s.Start(ctx, Login(InHome(args)), in, out, errs)
}

func (s *Shell) Files(ctx context.Context, dir string, ends ...string) ([]File, error) {
	var names []string
	for _, e := range ends {
		names = append(names, "-name "+Quote("*"+e))
	}
	var out bytes.Buffer
	var errs tail
	err := s.script(ctx, "cd -- "+home(dir)+` && find -L . -maxdepth 2 -type f \( `+strings.Join(names, " -o ")+` \) ! -path '*/.*/*' 2>/dev/null | sort | head -n 400 | while IFS= read -r f; do printf '\036%s\037' "$f"; head -c 4000 "$f" 2>/dev/null; done`, &out, &errs)
	if err != nil {
		if e, ok := err.(*ExitError); ok {
			e.Program, e.Text = "Looking into "+or(dir, "the folder"), strings.TrimSpace(errs.String())
		}
		return nil, err
	}
	var list []File
	for i, part := range strings.Split(out.String(), "\x1e") {
		if name, head, ok := strings.Cut(part, "\x1f"); ok && i > 0 {
			list = append(list, File{strings.TrimPrefix(name, "./"), head})
		}
	}
	return list, nil
}

func (s *Shell) Remove(ctx context.Context, dir, name string) error {
	return s.script(ctx, "cd -- "+home(dir)+" && rm -f -- "+Quote(name), io.Discard, io.Discard)
}

func (s *Shell) Folder(ctx context.Context, dir, name string) error {
	return s.script(ctx, "cd -- "+home(dir)+" && mkdir -p -- "+Quote(name)+" && chmod 700 -- "+Quote(name), io.Discard, io.Discard)
}
