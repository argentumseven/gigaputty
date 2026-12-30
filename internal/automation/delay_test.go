package automation

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// A successful CLI exit with a lingering child must not turn incomplete
// evidence into permission to launch a playbook or publish a plan.
type slowChild struct {
	Runner
	probe bool
	ran   bool
	recap string
}

func (s *slowChild) Where() string                                { return "local" }
func (s *slowChild) Folder(context.Context, string, string) error { return nil }
func (s *slowChild) Remove(context.Context, string, string) error { return nil }
func (s *slowChild) Run(_ context.Context, _ string, _, args []string, out, errs io.Writer) error {
	switch {
	case args[0] == "ansible-inventory":
		io.WriteString(out, `{"_meta":{"hostvars":{"core":{}}},"all":{"hosts":["core"]}}`)
		return nil
	case slices.Contains(args, "--list-hosts"):
		io.WriteString(out, "hosts (1):\ncore\n")
		if !s.probe {
			return nil
		}
	default:
		s.ran = true
		io.WriteString(out, s.recap)
	}
	return exec.ErrWaitDelay
}

func TestIncompleteToolOutput(t *testing.T) {
	if incompleteOutput(errors.Join(exec.ErrWaitDelay, io.ErrClosedPipe)) {
		t.Fatal("ignored another failure")
	}
	s := &slowChild{probe: true}
	p := Playbooks{Run: s}
	l := Launch{Template: "run.yml", Hosts: []string{"core"}}
	var log log
	w := log.watch()
	authorized := false
	w.Authorize = func([]Known, bool) error { authorized = true; return nil }
	if _, err := p.Launch(t.Context(), l, w); !errors.Is(err, exec.ErrWaitDelay) || authorized || s.ran {
		t.Fatalf("incomplete host list: authorized=%v ran=%v err=%v", authorized, s.ran, err)
	}
	s.probe = false
	if _, err := p.Launch(t.Context(), l, w); err == nil {
		t.Fatal("missing recap accepted")
	}
	for _, x := range []struct{ failed, state string }{{"0", "ok"}, {"1", "failed"}} {
		s.recap = "PLAY RECAP ***\ncore : ok=1 changed=0 unreachable=0 failed=" + x.failed + "\n"
		r, err := p.Launch(t.Context(), l, w)
		if err != nil || r.State != x.state || !strings.Contains(r.Text, outputWarning) {
			t.Error(r, err)
		}
	}
	c := Configurations{Run: s}
	if _, err := c.Start(t.Context(), "site", w); !errors.Is(err, exec.ErrWaitDelay) || c.plans["site"] != nil {
		t.Fatalf("plan accepted: %v", err)
	}
	c.set("site", &Plan{Run: "1", Apply: true})
	r, err := c.Apply(t.Context(), "site", "1", w)
	if err != nil || r.State != "ok" || !strings.Contains(r.Text, outputWarning) || !strings.Contains(c.plans["site"].Output, outputWarning) || c.plans["site"].Apply {
		t.Error(r, err)
	}
}
