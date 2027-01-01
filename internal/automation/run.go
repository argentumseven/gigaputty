package automation

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

// Runner starts a program on this computer or on the one of a session.
type Runner interface {
	// Run writes the output and the errors of a program to out and errs, which
	// may be the same.
	Run(ctx context.Context, dir string, env, args []string, out, errs io.Writer) error
	// Files lists files with these endings in a folder and one level below it.
	Files(ctx context.Context, dir string, ends ...string) ([]File, error)
	Remove(ctx context.Context, dir, name string) error
	// Folder makes a folder that only its owner can read, unless it is there.
	Folder(ctx context.Context, dir, name string) error
	// Where names the computer.
	Where() string
}

// Feeder is a Runner whose programs can read something.
type Feeder interface {
	Feed(ctx context.Context, args []string, in io.Reader, out, errs io.Writer) error
}

// ExitError is a program that ended with a code other than 0.
type ExitError struct {
	Program string
	Code    int
	Text    string
}

func (e *ExitError) Error() string {
	s := fmt.Sprintf("%s ended with code %d", e.Program, e.Code)
	if e.Code == 127 {
		s = e.Program + " is not installed, or not where programs are looked for"
	}
	if e.Text != "" {
		s += ": " + e.Text
	}
	return s
}

// ExitCode returns the code of a program that failed, or -1.
func ExitCode(err error) int {
	var e *ExitError
	if errors.As(err, &e) {
		return e.Code
	}
	return -1
}

// tail keeps the end of what is written to it.
type tail struct{ bytes.Buffer }

func (t *tail) Write(p []byte) (int, error) {
	if t.Len() > 1<<16 {
		t.Next(t.Len() - 1<<12)
	}
	return t.Buffer.Write(p)
}

// Go reports ErrWaitDelay after a successful exit if a child kept a pipe
// open. Only a finished action can accept that warning. Never suppress it
// for inventory, authorization, planning or any other input to a decision.
func incompleteOutput(err error) bool {
	// A combined error could also carry a real failure.
	return err == exec.ErrWaitDelay
}

const outputWarning = "A child program kept an output stream open. Some output may be missing."

// output runs a program and returns what it prints.
func output(ctx context.Context, r Runner, dir string, args ...string) ([]byte, error) {
	if r == nil {
		return nil, errors.New("no program can be run")
	}
	var out bytes.Buffer
	var errs tail
	err := r.Run(ctx, dir, quietEnv, args, &out, &errs)
	var e *ExitError
	if errors.As(err, &e) && e.Text == "" {
		l := strings.Split(strings.TrimSpace(errs.String()), "\n")
		e.Text = strings.Join(l[max(0, len(l)-3):], " ")
	}
	return out.Bytes(), err
}

var quietEnv = []string{"ANSIBLE_NOCOLOR=1", "ANSIBLE_FORCE_COLOR=0", "PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8", "TF_IN_AUTOMATION=1", "TF_INPUT=0", "CHECKPOINT_DISABLE=1", "AWS_PAGER="}

// Quote makes a word safe for a shell.
func Quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/:._-+@,=") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// File is a file with its beginning.
type File struct{ Name, Head string }

// lines passes on whole lines without colors. Output and errors of a program
// may arrive at the same time only if the runner does not mix them.
type lines struct {
	fn   func(string)
	rest string
}

func (l *lines) Write(p []byte) (int, error) {
	l.rest += string(p)
	if i := strings.LastIndexByte(l.rest, '\n'); i >= 0 {
		text := ansi.ReplaceAllString(l.rest[:i+1], "")
		l.rest = l.rest[i+1:]
		l.fn(strings.ToValidUTF8(text, "?"))
	}
	return len(p), nil
}

func (l *lines) flush() {
	if l.rest != "" {
		l.Write([]byte("\n"))
	}
}
