package app

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/argentumseven/gigaputty/internal/model"
	"github.com/argentumseven/gigaputty/internal/serve"
	"github.com/argentumseven/gigaputty/internal/transport"
	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// exercise uses the file browser of a tab. The server sees the same disk when
// same is set; otherwise paths on it start at its own root.
func exercise(t *testing.T, a *App, w *window, id string, same bool) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := "/work"
	if same {
		root = filepath.Join(t.TempDir(), "work")
	}
	must(a.MakeRemoteDir(id, root))
	here := t.TempDir()
	tree := filepath.Join(here, "tree")
	os.MkdirAll(filepath.Join(tree, "sub", "empty"), 0o755)
	big := bytes.Repeat([]byte("0123456789\r\n"), 100_000)
	os.WriteFile(filepath.Join(tree, "big"), big, 0o644)
	os.WriteFile(filepath.Join(tree, "sub", "naïve name.txt"), []byte("first"), 0o644)

	must(a.Upload(id, []string{tree}, root, ""))
	if j := w.finished("Upload tree"); j.State != "done" {
		t.Fatal(j.Error)
	}
	l, err := a.ListRemote(id, root+"/tree")
	must(err)
	if len(l.Entries) != 2 || l.Entries[0].Name != "sub" || !l.Entries[0].Dir || l.Entries[1].Size != int64(len(big)) {
		t.Fatalf("listing: %+v", l)
	}
	name := root + "/tree/sub/naïve name.txt"
	text, err := a.ReadRemote(id, name)
	must(err)
	tab, _ := a.tab(id)
	if err := a.WriteRemoteAt(id, tab.info().Generation+1, name, text, "wrong server"); err == nil {
		t.Fatal("edited after reconnect")
	}
	if !same {
		w.says("confirm", false)
		if err := a.WriteRemote(id, name, text, "overwrite"); !errors.Is(err, transport.ErrCanceled) {
			t.Fatalf("save without consent: %v", err)
		}
		if b, e := a.ReadRemote(id, name); e != nil || b != text {
			t.Fatal("declined save touched the file", e)
		}
		w.says("confirm", true)
	}
	must(a.WriteRemote(id, name, text, "second"))
	if err := a.WriteRemote(id, name, text, "third"); err == nil {
		t.Error("an edit replaced a newer version")
	}
	must(a.RenameRemote(id, name, root+"/tree/sub/plain.txt"))
	if err := a.RenameRemote(id, root+"/tree/big", root+"/tree/sub/plain.txt"); err == nil {
		t.Error("a rename replaced a file")
	}

	must(a.Download(id, []string{root + "/tree"}, filepath.Join(here, "back"), "overwrite"))
	if j := w.finished("Download tree"); j.State != "done" {
		t.Fatal(j.Error)
	}
	if b, _ := os.ReadFile(filepath.Join(here, "back", "tree", "big")); !bytes.Equal(b, big) {
		t.Errorf("big file: %d bytes", len(b))
	}
	if b, _ := os.ReadFile(filepath.Join(here, "back", "tree", "sub", "plain.txt")); string(b) != "second" {
		t.Errorf("small file: %q", b)
	}
	if !isDir(filepath.Join(here, "back", "tree", "sub", "empty")) {
		t.Error("the empty folder is missing")
	}
	must(a.DeleteRemote(id, []string{root + "/tree"}))
	if l, err := a.ListRemote(id, root); err != nil || len(l.Entries) != 0 {
		t.Errorf("after deleting: %+v %v", l, err)
	}
}

func freePort(t *testing.T) int {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// Windows can reserve a UDP port even when the same TCP port is free.
func freeUDPPort(t *testing.T) int {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	return pc.LocalAddr().(*net.UDPAddr).Port
}

// The FTP client talks to our own server, which other clients are tested
// against in package serve.
func TestFTPClient(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	w.reply["secret"] = map[string]any{"value": "pw"}
	port := freePort(t)
	if err := a.StartServer(serve.Options{Kind: serve.FTP, Dir: t.TempDir(), Host: "127.0.0.1", Port: port, User: "admin", Password: "pw", Write: true, Overwrite: true}); err != nil {
		t.Fatal(err)
	}
	id := connect(t, a, w, model.Session{Name: "ftp", Protocol: model.ProtoFTP, Host: "127.0.0.1", Port: port, Username: "admin"})
	exercise(t, a, w, id, false)
	if v := a.Servers(); len(v.Running) != 1 || len(v.Log) < 3 {
		t.Errorf("servers: %+v", v)
	}
	a.StopServer(serve.FTP)
	w.wait("the connection to end", func() bool { return w.tabs[id].State == "closed" || a.pingFTP(id) != nil })
}

func (a *App) pingFTP(tab string) error {
	_, err := a.ListRemote(tab, "")
	return err
}

func TestTFTPClient(t *testing.T) {
	t.Parallel()
	a, w := open(t)
	dir, here := t.TempDir(), t.TempDir()
	port := freeUDPPort(t)
	if err := a.StartServer(serve.Options{Kind: serve.TFTP, Dir: dir, Host: "127.0.0.1", Port: port, Write: true}); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("abc"), 50_000)
	os.WriteFile(filepath.Join(here, "up"), data, 0o644)
	host := net.JoinHostPort("127.0.0.1", itoa(port))
	a.TFTPPut(host, filepath.Join(here, "up"), "")
	if j := w.finished("TFTP put"); j.State != "done" || j.Result != "Sent up as up" {
		t.Fatal(j.Error, j.Result)
	}
	a.TFTPGet(host, "up", filepath.Join(here, "down"))
	if j := w.finished("TFTP get"); j.State != "done" || j.Result != "Received "+filepath.Join(here, "down") {
		t.Fatal(j.Error, j.Result)
	}
	if b, _ := os.ReadFile(filepath.Join(here, "down")); !bytes.Equal(b, data) {
		t.Errorf("got %d bytes", len(b))
	}
}

// A server that is not there does not keep anybody waiting, and errors are in
// words that somebody can use.
func TestTFTPWithoutAnswer(t *testing.T) {
	a, w := open(t)
	dir, here := t.TempDir(), t.TempDir()
	port := freeUDPPort(t)
	if err := a.StartServer(serve.Options{Kind: serve.TFTP, Dir: dir, Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	host := net.JoinHostPort("127.0.0.1", itoa(port))
	a.TFTPGet(host, "missing", filepath.Join(here, "down"))
	if j := w.finished("TFTP get"); j.State != "failed" || !strings.HasPrefix(j.Error, host+" says: ") {
		t.Errorf("%s %q", j.State, j.Error)
	}
	os.WriteFile(filepath.Join(here, "up"), []byte("x"), 0o600)
	a.TFTPPut(host, filepath.Join(here, "up"), "")
	if j := w.finished("TFTP put"); j.State != "failed" || !strings.HasPrefix(j.Error, host+" says: ") || j.Result != "" {
		t.Errorf("%s %q %q", j.State, j.Error, j.Result)
	}

	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	os.WriteFile(filepath.Join(here, "later"), []byte("x"), 0o600)
	for _, name := range []string{"TFTP get x", "TFTP put later"} {
		if name == "TFTP get x" {
			a.TFTPGet(silent.LocalAddr().String(), "x", filepath.Join(here, "down"))
		} else {
			a.TFTPPut(silent.LocalAddr().String(), filepath.Join(here, "later"), "")
		}
		silent.ReadFrom(make([]byte, 600)) // it is waiting now
		begun := time.Now()
		a.mu.Lock()
		ids := slices.Collect(maps.Keys(a.jobs))
		a.mu.Unlock()
		for _, id := range ids {
			a.StopJob(id)
		}
		if j := w.finished(name); j.State != "stopped" || time.Since(begun) > 2*time.Second {
			t.Errorf("%s is %s after %v", name, j.State, time.Since(begun))
		}
	}
	if _, err := os.Stat(filepath.Join(here, "down")); err == nil {
		t.Error("an empty file is left")
	}
}

func TestDeviceCommands(t *testing.T) {
	o := serve.Options{Kind: serve.FTP, Port: 2121, User: "u", Password: "p", Write: true}
	for set, want := range map[string]string{
		"cisco-ios": "copy ftp://u@10.0.0.5:2121/ios.bin flash:ios.bin; copy running-config ftp://u@10.0.0.5:2121/core-sw-01.cfg",
		"juniper":   "file copy ftp://u@10.0.0.5:2121/ios.bin /var/tmp/ios.bin; show configuration | save ftp://u@10.0.0.5:2121/core-sw-01.cfg",
	} {
		var got []string
		for _, c := range deviceCommands(o, set, "core sw/01", "10.0.0.5", "ios.bin") {
			got = append(got, c.Text)
		}
		if g := strings.Join(got, "; "); g != want {
			t.Errorf("%s: %s", set, g)
		}
	}
}

func TestTransferCommandsOmitPasswords(t *testing.T) {
	for _, kind := range []string{serve.FTP, serve.HTTP, serve.HTTPS, serve.SCP} {
		o := serve.Options{Kind: kind, User: "files", Password: "private-secret-7834", Write: true}
		for _, set := range []string{"cisco-ios", "juniper", "linux", "windows"} {
			for _, c := range deviceCommands(o, set, "sw", "10.0.0.5", "image.bin") {
				if strings.Contains(c.Text, o.Password) {
					t.Errorf("%s %s command exposed the server password", set, kind)
				}
			}
		}
	}
}

func TestModeText(t *testing.T) {
	for m, want := range map[os.FileMode]string{
		0o644:                                     "-rw-r--r--",
		os.ModeDir | os.ModeSticky | 0o777:        "drwxrwxrwt",
		os.ModeSetuid | 0o755:                     "-rwsr-xr-x",
		os.ModeSetgid | os.ModeDir | 0o760:        "drwxrwS---",
		os.ModeSymlink | 0o777:                    "lrwxrwxrwx",
		os.ModeDevice | os.ModeCharDevice | 0o620: "crw--w----",
	} {
		if got := modeText(m); got != want {
			t.Errorf("%s, not %s", got, want)
		}
	}
}

type refusingChannel struct {
	ssh.Conn
	reason ssh.RejectionReason
	opens  int
	cancel context.CancelFunc
}

func (c *refusingChannel) OpenChannel(string, []byte) (ssh.Channel, <-chan *ssh.Request, error) {
	c.opens++
	if c.cancel != nil {
		c.cancel()
	}
	return nil, nil, &ssh.OpenChannelError{Reason: c.reason}
}

func TestSCPChannelRefusal(t *testing.T) {
	for _, tc := range []struct {
		reason ssh.RejectionReason
		cancel bool
		want   int
	}{
		{ssh.ConnectionFailed, false, 2},
		{ssh.ConnectionFailed, true, 1},
		{ssh.Prohibited, false, 1},
		{ssh.ResourceShortage, false, 1},
		{ssh.UnknownChannelType, false, 1},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		conn := &refusingChannel{reason: tc.reason}
		if tc.cancel {
			conn.cancel = cancel
		}
		c := &transport.SSHClient{Client: &ssh.Client{Conn: conn}}
		err := scp(ctx, c, "scp -f test", nil)
		cancel()
		if err == nil || errors.Is(err, context.Canceled) != tc.cancel || conn.opens != tc.want {
			t.Errorf("%+v: %d opens, error %v", tc, conn.opens, err)
		}
	}
}

func TestSCPOnly(t *testing.T) {
	a, w := open(t)
	s := sshd(t, "MaxSessions 1")
	s.Protocol = model.ProtoSCP
	id := connect(t, a, w, s)
	if _, err := a.ListRemote(id, ""); err == nil || !strings.Contains(err.Error(), "SCP") {
		t.Fatalf("SCP silently tried SFTP: %v", err)
	}
	dir := t.TempDir()
	src, remote, dst := filepath.Join(dir, "original"), filepath.Join(dir, "remote file"), filepath.Join(dir, "received")
	data := []byte("first\nfile\x00")
	if err := os.WriteFile(src, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.ScpUpload(id, src, remote); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("SCP upload"); j.State != "done" {
		t.Fatal(j.Error)
	}
	if err := a.ScpDownload(id, remote, dst); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("SCP download"); j.State != "done" {
		t.Fatal(j.Error)
	}
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, data) {
		t.Fatalf("copy: %q, %v", b, err)
	}
	if err := a.ScpUpload(id, dir, remote); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("SCP upload " + filepath.Base(dir)); j.State != "failed" {
		t.Fatal("SCP accepted a directory")
	}
	if b, err := os.ReadFile(remote); err != nil || !bytes.Equal(b, data) {
		t.Fatal("invalid source changed the remote file")
	}
	for _, name := range []string{"", "-r", "dir/", "foo\nbar"} {
		if a.ScpUpload(id, src, name) == nil || a.ScpDownload(id, name, dst) == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}

func TestHTTPSLifecycle(t *testing.T) {
	a, _ := open(t)
	a.admin.Off = []string{"insecureProtocols"}
	o := serve.Options{Kind: serve.HTTPS, Host: "127.0.0.1", Dir: t.TempDir(), Port: freePort(t), User: "files", Password: "test-password"}
	if err := a.StartServer(o); err != nil {
		t.Fatal(err)
	}
	v := a.Servers()
	if len(v.Running) != 1 || v.Running[0].Kind != serve.HTTPS || len(v.Running[0].Fingerprint) != 64 || v.Running[0].Certificate == "" {
		t.Fatal("missing HTTPS status")
	}
	commands, err := a.DeviceCommands(serve.HTTPS, "", "", "image.bin")
	if err != nil || len(commands) != 1 || !strings.Contains(commands[0].Text, "https://files@127.0.0.1:"+itoa(o.Port)+"/image.bin") || strings.Contains(commands[0].Text, o.Password) {
		t.Fatal("wrong HTTPS command", err)
	}
	a.StopServer(serve.HTTPS)
	o.Kind = serve.HTTP
	if a.StartServer(o) == nil {
		t.Fatal("policy allowed plain HTTP")
	}
}

// An upload that replaces a file keeps who may read it, and several calls at
// once share one SFTP channel.
func TestReplaceKeepsMode(t *testing.T) {
	a, w := open(t)
	id := connect(t, a, w, sshd(t))
	var wg sync.WaitGroup
	var all [8]remoteFS
	for i := range all {
		wg.Go(func() { all[i], _ = a.remote(id) })
	}
	wg.Wait()
	for _, f := range all {
		if f == nil || f != all[0] {
			t.Fatal("more than one SFTP channel", all)
		}
	}
	from, to := filepath.Join(t.TempDir(), "run.sh"), t.TempDir()
	os.WriteFile(from, []byte("new"), 0o644)
	os.WriteFile(filepath.Join(to, "run.sh"), []byte("old"), 0o600)
	os.Chmod(filepath.Join(to, "run.sh"), 0o710)
	if err := a.Upload(id, []string{from}, to, overwrite); err != nil {
		t.Fatal(err)
	}
	if j := w.finished("Upload run.sh"); j.State != "done" {
		t.Fatal(j.Error)
	}
	b, _ := os.ReadFile(filepath.Join(to, "run.sh"))
	if st, err := os.Stat(filepath.Join(to, "run.sh")); err != nil {
		t.Fatal(err)
	} else if st.Mode().Perm() != 0o710 || string(b) != "new" {
		t.Error(st.Mode(), string(b), err)
	}
}
