package app

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/argentumseven/gigaputty/internal/automation"
	"github.com/argentumseven/gigaputty/internal/model"
)

// echoes answers every line, so that a session can be seen to work.
func echoes(t *testing.T) model.Session {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				b := make([]byte, 1024)
				for {
					n, err := c.Read(b)
					if err != nil {
						return
					}
					c.Write([]byte("got " + strings.TrimSpace(string(b[:n])) + "\r\n"))
				}
			}()
		}
	}()
	return model.Session{Name: "echo", Protocol: model.ProtoRaw, Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port}
}

func TestFaultInOneSession(t *testing.T) {
	a, w := open(t)
	bad, good := connect(t, a, w, echoes(t)), connect(t, a, w, echoes(t))
	send := func(id, text string) {
		b, err := a.tab(id)
		if err != nil {
			t.Fatal(err)
		}
		b.mu.Lock()
		c := b.conn
		b.mu.Unlock()
		c.Write([]byte(text + "\n"))
	}
	b, _ := a.tab(bad)
	b.stream.OnLine = func(string) { panic("secret of the device") }
	send(bad, "one")
	w.wait("the bad session to end", func() bool { return w.tabs[bad].State == "closed" })
	w.mu.Lock()
	text := w.tabs[bad].Error
	w.mu.Unlock()
	if !strings.Contains(text, "failed at fault_test.go") || strings.Contains(text, "secret") {
		t.Error(text)
	}
	send(good, "two")
	w.wait("the good session to go on", func() bool { return w.tabs[good].State == "open" && strings.Contains(w.text(good), "got two") })

	// The tab can be used again.
	b.stream.OnLine = nil
	if err := a.Start(bad, 80, 24); err != nil {
		t.Fatal(err)
	}
	w.wait("the bad session to connect again", func() bool { return w.tabs[bad].State == "open" })
	a.start(context.Background(), "", "test", "Broken job", func(context.Context, *job) error { panic("secret") })
	if j := w.finished("Broken job"); j.State != "failed" || !strings.Contains(j.Error, "fault_test.go") || strings.Contains(j.Error, "secret") {
		t.Errorf("%+v", j)
	}
}

func TestFaultFinishesAutomation(t *testing.T) {
	a, w := open(t)
	id := a.run(&link{Connection: model.Connection{ID: "example", Name: "example"}}, "job-key", "Broken run", "run", Activity{}, func(ctx context.Context, watch automation.Watch) (automation.Result, error) {
		watch.Text("started")
		panic("secret of the controller")
	})
	j := w.finished("Broken run")
	w.mu.Lock()
	r := w.runs[id]
	w.mu.Unlock()
	if j.State != "failed" || r.State != "failed" || r.End.IsZero() || !strings.Contains(r.Add, "started") || !strings.Contains(r.Add, "fault_test.go") || strings.Contains(r.Note+r.Add+j.Error, "secret") {
		t.Errorf("job=%+v run=%+v", j, r)
	}
}
