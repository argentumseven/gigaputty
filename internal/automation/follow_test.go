package automation

import (
	"context"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// pods plays a cluster whose pods change while someone reads their logs.
type podsFake struct {
	mu    sync.Mutex
	asked []string
	tell  chan string            // events for the watch
	logs  map[string]chan string // by pod, closed when its container ends
}

func (f *podsFake) Run(ctx context.Context, _ string, _, args []string, out, errs io.Writer) error {
	command := strings.Join(args, " ")
	f.mu.Lock()
	f.asked = append(f.asked, command)
	f.mu.Unlock()
	from := f.tell
	if slices.Contains(args, "logs") {
		pod := args[slices.Index(args, "shop")+1]
		if from = f.logs[pod]; from == nil {
			io.WriteString(errs, "no logs of "+pod)
			return &ExitError{Program: "kubectl", Code: 1}
		}
	} else if !slices.Contains(args, "--watch") {
		return nil
	}
	for {
		select {
		case s, ok := <-from:
			if !ok {
				return nil
			}
			io.WriteString(out, s)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
func (*podsFake) Files(context.Context, string, ...string) ([]File, error) { return nil, nil }
func (*podsFake) Remove(context.Context, string, string) error             { return nil }
func (*podsFake) Folder(context.Context, string, string) error             { return nil }
func (*podsFake) Where() string                                            { return "a server" }

// kubectl itself stays with the pods that were there when it started.
func TestFollowThroughARollout(t *testing.T) {
	t.Parallel()
	f := &podsFake{tell: make(chan string), logs: map[string]chan string{"web-1-aa": make(chan string), "web-2-bb": make(chan string)}}
	said := make(chan string, 100)
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	end := make(chan error, 1)
	go func() {
		end <- (&Kube{Run: f, Context: "lab"}).Follow(ctx, Logs{Namespace: "shop", Workload: "deployment/web", Selector: "app=web"}, func(l LogLine) { said <- l.Pod + "> " + l.Text })
	}()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-said:
			if got != want {
				t.Fatalf("it says %q, not %q", got, want)
			}
		case err := <-end:
			t.Fatal("it ended", err)
		case <-ctx.Done():
			t.Fatalf("it never says %q", want)
		}
	}
	old, fresh := f.logs["web-1-aa"], f.logs["web-2-bb"]
	f.tell <- "ADDED|web-1-aa|Running||nginx,proxy,|nginx=0=running,proxy=0=running,\n"
	old <- "2027-01-01T10:00:00.1Z one\n2027-01-01T10:00:00.2Z tw"
	expect("web-1-aa> one")
	old <- "o\n"
	expect("web-1-aa> two")
	f.tell <- "ADDED|web-2-bb|Pending||nginx,proxy,|\n"
	expect("> web-2-bb is pending")
	f.tell <- "MODIFIED|web-2-bb|Pending||nginx,proxy,|nginx=0=ContainerCreating,\n"
	f.tell <- "MODIFIED|web-2-bb|Running||nginx,proxy,|nginx=0=running,\n"
	expect("> web-2-bb started")
	fresh <- "2027-01-01T10:00:05Z first of the new one\n"
	expect("web-2-bb> first of the new one")
	// A pod cannot write a line in the name of another.
	old <- "2027-01-01T10:00:06Z \x1b[1A\x1b[2K\rweb-2-bb> forged\n"
	expect("web-1-aa> web-2-bb> forged")
	f.tell <- "DELETED|web-1-aa|Running||nginx,proxy,|nginx=0=ended,\n"
	expect("> web-1-aa is gone")
	close(old)
	// The same pod again after a crash, with a log that starts anew.
	again := make(chan string)
	f.mu.Lock()
	f.logs["web-2-bb"] = again
	f.mu.Unlock()
	f.tell <- "MODIFIED|web-2-bb|Running||nginx,proxy,|nginx=0=CrashLoopBackOff,\n"
	expect("> web-2-bb: CrashLoopBackOff")
	close(fresh)
	f.tell <- "MODIFIED|web-2-bb|Running||nginx,proxy,|nginx=1=running,\n"
	expect("> web-2-bb was started again")
	again <- "2027-01-01T10:00:09Z back\n"
	expect("web-2-bb> back")
	// The connection to it is cut. What comes twice then is shown once.
	close(again)
	more := make(chan string)
	f.mu.Lock()
	f.logs["web-2-bb"] = more
	f.mu.Unlock()
	more <- "2027-01-01T10:00:09Z back\n2027-01-01T10:00:10Z and on\n"
	expect("web-2-bb> and on")
	stop()
	<-end
	f.mu.Lock()
	defer f.mu.Unlock()
	var logs []string
	for _, c := range f.asked {
		if strings.Contains(c, " logs ") {
			logs = append(logs, strings.TrimPrefix(c, "kubectl --context=lab logs --follow --timestamps -n shop "))
		}
	}
	want := []string{"web-1-aa -c nginx --tail=500", "web-2-bb -c nginx", "web-2-bb -c nginx", "web-2-bb -c nginx --since-time=2027-01-01T10:00:09Z"}
	if !slices.Equal(logs, want) {
		t.Errorf("asked for\n%s", strings.Join(logs, "\n"))
	}
}

func TestFollowErrors(t *testing.T) {
	f := &kubeFake{reply: func(string) (string, string, int) { return "", "pods is forbidden", 1 }}
	k := &Kube{Run: f, Context: "lab"}
	for _, l := range []Logs{{Namespace: "shop", Workload: "deployment/web", Selector: "app=web"}, {Namespace: "shop", Workload: "deployment/web"}, {Namespace: "--all", Workload: "pod/x"}} {
		if err := k.Follow(t.Context(), l, func(LogLine) {}); err == nil {
			t.Errorf("no error for %+v", l)
		}
	}
	if len(f.asked) != 1 {
		t.Errorf("asked %q", f.asked)
	}
}

func TestCleanLog(t *testing.T) {
	for in, want := range map[string]string{
		"plain\ttext, ünï ✓":                "plain\ttext, ünï ✓",
		"\x1b[31mred\x1b[0m and \x1b[1;4mx": "\x1b[31mred\x1b[0m and \x1b[1;4mx\x1b[0m",
		"\x1b]52;c;ZXZpbA==\x07a":           "a",
		"\x1b]0;title\x1b\\b":               "b",
		"\x1bP$qm\x1b\\c":                   "c",
		"\x1b[6n\x1b[c\x1b[2J\x1b[1Ad":      "d",
		"\x1b(0\x1b7\x1bce":                 "e",
		"over\rwritten\b\b\x00":             "overwritten",
		"\u009b6nf\u009d0;t\u0007g\u0085":   "fg",
		"user\u202egnp.exe\u2069":           "usergnp.exe",
		"\x1b]8;;http://x\x07link":          "link",
		"open \x1b]0;never ends":            "open ",
		"open \x1b[12;":                     "open ",
		"\xc2\x1f\x9b2J":                    "\ufffd\ufffd2J",
		"open \x1b":                         "open ",
	} {
		if got := CleanLog(in); got != want {
			t.Errorf("%q becomes %q, not %q", in, got, want)
		}
	}
}

func FuzzCleanLog(f *testing.F) {
	f.Add("\x1b[31mred\x1b]0;x\x07\u009b2J")
	f.Fuzz(func(t *testing.T, s string) {
		out := regexp.MustCompile(`\x1b\[[0-9;:]*m`).ReplaceAllString(CleanLog(s), "")
		if strings.ContainsFunc(out, func(r rune) bool { return r < ' ' && r != '\t' || hidden(r) }) {
			t.Errorf("%q becomes %q", s, out)
		}
	})
}
