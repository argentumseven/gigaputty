package desktop

import (
	"runtime"
	"strings"
	"testing"

	"gioui.org/io/key"
	"github.com/argentumseven/gigaputty/internal/model"
)

// Run the real shell and click the native dialog. Split each marker in the
// input so the terminal's echo cannot be mistaken for the command's result.
func TestLocalReplyDialog(t *testing.T) {
	p := sit(t)
	shell := model.LocalOptions{Command: "/bin/sh"}
	split, end := "''", ""
	if runtime.GOOS == "windows" {
		shell = model.LocalOptions{Command: "cmd.exe", Args: []string{"/d", "/k", "prompt", "GP-ready$G"}}
		// A ConPTY cursor move to the prompt need not include a line feed.
		// Follow each marker with another printed line so it is complete.
		split, end = "^", "&echo GP-end"
	}
	v := p.launch(model.Session{Name: "Lab console", Protocol: model.ProtoLocal, Local: shell}, false)
	p.signIn(v)
	if runtime.GOOS == "windows" {
		p.wait("cmd.exe prompt", func() bool { return strings.Contains(v.all(), "GP-ready>") })
	}
	input := func(cmd string) {
		t.Helper()
		if err := p.a.Input(v.info.ID, cmd+end+"\r"); err != nil {
			t.Fatal(err)
		}
	}
	for _, action := range []string{"escape", "decline", "approve", "close"} {
		tr := model.Trigger{Name: action, Pattern: "match-" + action, Action: "send", Value: "echo sent-" + split + action + `\r`}
		if _, err := p.a.SaveTrigger(tr); err != nil {
			t.Fatal(err)
		}
		input("echo match-" + split + action)
		p.wait("shell output for "+action, func() bool { return strings.Contains(v.all(), "match-"+action) })
		p.expect("Send once")
		d := p.top()
		if !d.safe || d.askID == "" || !p.reads("local shell") || !p.reads("Lab console") || d.k.vals["view:"] != "" {
			t.Fatal("missing target, unsafe default or exposed macro", p.all())
		}
		p.key(key.NameReturn, 0)
		if p.top() != d {
			t.Fatal("a stray Enter answered the question")
		}
		switch action {
		case "escape":
			p.key(key.NameEscape, 0)
		case "decline":
			p.click("No")
		case "approve":
			p.click("Show saved macro")
			p.wait("read-only template", func() bool { return d.k.vals["view:"] == tr.Value })
			p.click("Send once")
		case "close":
			p.a.Disconnect(v.info.ID)
		}
		p.wait("reply finished", func() bool {
			for _, j := range p.jobs {
				if j.Name == action && j.State != "running" {
					if j.State != firstIf(action == "approve", "done", "stopped") {
						t.Fatalf("%s: %+v", action, j)
					}
					return p.top() == nil
				}
			}
			return false
		})
		if action == "close" {
			if err := p.a.Answer(d.askID, []byte("true")); err == nil {
				t.Fatal("accepted a stale reply")
			}
			return
		}
		input("echo done-" + split + action)
		p.wait("shell fence", func() bool { return strings.Contains(v.all(), "done-"+action) })
		if got := strings.Count(v.all(), "sent-"+action); got != firstInt(action == "approve", 1, 0) {
			t.Fatalf("%s sent %d replies: %s", action, got, v.all())
		}
	}
}

func TestLocalReplySettings(t *testing.T) {
	p := sit(t)
	p.session(model.Session{Protocol: model.ProtoLocal})
	p.expect("After sign-in")
	p.click("After sign-in")
	p.expect("Declining stops")
	if p.reads("No paging on") {
		t.Fatal("device paging steps offered in a local shell")
	}
}
