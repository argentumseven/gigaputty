package app

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/automation"
)

// podSet is the file system of a container. One shell in it does the work, so
// that the image needs only the small programs that come along with a shell,
// not tar as for kubectl cp, and that looking around starts kubectl only once.
type podSet struct {
	ctx context.Context
	// feed runs a script in the container.
	feed  func(ctx context.Context, in io.Reader, out io.Writer, script string) error
	start string // the folder to begin in, empty = the one of the container
	mu    sync.Mutex
	sh    *podShell
}

type podShell struct {
	in   *io.PipeWriter
	out  *bufio.Reader
	mark string
	stop context.CancelFunc
	over chan struct{}
	err  error
}

func (s *podSet) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop()
}

func (s *podSet) drop() {
	if s.sh != nil {
		s.sh.in.Close() // ends the shell in the container
		s.sh.stop()
		s.sh = nil
	}
}

func (s *podSet) shell() (*podShell, error) {
	if s.sh != nil {
		select {
		case <-s.sh.over:
			s.drop()
		default:
			return s.sh, nil
		}
	}
	ctx, stop := context.WithCancel(s.ctx)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	sh := &podShell{in: inW, out: bufio.NewReaderSize(outR, 64<<10), mark: rand.Text(), stop: func() { stop(); outR.Close() }, over: make(chan struct{})}
	go func() {
		sh.err = s.feed(ctx, inR, outW, "exec sh")
		close(sh.over)
		inR.Close()
		outW.Close()
	}()
	s.sh = sh
	// A login shell can say something before kubectl starts.
	a, err := sh.ask(":")
	if err == nil {
		_, err = io.Copy(io.Discard, a)
	}
	if err != nil {
		s.drop()
		return nil, err
	}
	return sh, nil
}

// ask runs a script and lets its output be read. What files hold never comes
// into this shell, where it could be taken for commands.
func (sh *podShell) ask(script string) (*podAnswer, error) {
	_, err := io.WriteString(sh.in, "( "+script+"\n) </dev/null 2>&1; printf '\\036%s %d\\036' "+sh.mark+" \"$?\"\n")
	if err != nil {
		return nil, sh.broken()
	}
	return &podAnswer{sh: sh}, nil
}

// NoShell is why a container cannot be opened. There is a way around it.
const NoShell = "This image has no shell"

var saysNoShell = regexp.MustCompile(`"(?:/bin/)?sh": (?:executable file not found|[^\n]{0,80}no such file)`)

func (sh *podShell) broken() error {
	select {
	case <-sh.over:
	case <-time.After(5 * time.Second):
		return errNotConnected
	}
	var e *automation.ExitError
	if errors.As(sh.err, &e) && saysNoShell.MatchString(e.Text) {
		return errors.New(NoShell + ", so its files cannot be listed")
	}
	if sh.err != nil {
		return sh.err
	}
	return errNotConnected
}

// podAnswer ends where the mark of its shell stands, which no file can know.
type podAnswer struct {
	sh   *podShell
	over bool
	code int
}

func (r *podAnswer) Read(p []byte) (int, error) {
	if r.over {
		return 0, io.EOF
	}
	out := r.sh.out
	if _, err := out.Peek(1); err != nil {
		return 0, r.sh.broken()
	}
	b, _ := out.Peek(min(out.Buffered(), len(p)))
	switch i := bytes.IndexByte(b, 0x1e); {
	case i > 0:
		b = b[:i]
	case i == 0:
		want := "\x1e" + r.sh.mark + " "
		m, err := out.Peek(len(want))
		if err != nil {
			return 0, r.sh.broken()
		}
		if string(m) != want {
			b = m[:1] // Peek may have moved what b was
			break
		}
		out.Discard(len(want))
		code, err := out.ReadString(0x1e)
		if err != nil {
			return 0, r.sh.broken()
		}
		r.code, _ = strconv.Atoi(strings.TrimSuffix(code, "\x1e"))
		r.over = true
		return 0, io.EOF
	}
	n := copy(p, b)
	out.Discard(n)
	return n, nil
}

const mostListed = 64 << 20

// do runs a script whose output is short.
func (s *podSet) do(script string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sh, err := s.shell()
	if err != nil {
		return "", err
	}
	a, err := sh.ask(script)
	if err != nil {
		s.drop()
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(a, mostListed))
	if err == nil && !a.over {
		err = errors.New("there is too much in this folder")
	}
	if err != nil {
		s.drop()
		return "", err
	}
	if a.code != 0 {
		return "", podTrouble(string(b))
	}
	return string(b), nil
}

// podTrouble is what a program in the container said.
func podTrouble(text string) error {
	text = strings.TrimSpace(automation.CleanLog(strings.ReplaceAll(strings.TrimSpace(text), "\n", " ")))
	for end, err := range map[string]error{"No such file or directory": os.ErrNotExist, "Permission denied": os.ErrPermission, "File exists": os.ErrExist} {
		if strings.HasSuffix(text, end) {
			return err
		}
	}
	return errors.New(or(text, "this did not work in the container"))
}

const podStat = `stat -c '%f %s %Y %n'`

type podInfo struct {
	name string
	mode uint32 // as the system has it
	size int64
	time int64
	to   os.FileInfo // what a link leads to
}

func (i podInfo) Name() string       { return i.name }
func (i podInfo) Size() int64        { return i.size }
func (i podInfo) ModTime() time.Time { return time.Unix(i.time, 0) }
func (i podInfo) IsDir() bool        { return i.Mode().IsDir() }
func (i podInfo) Sys() any           { return nil }

// target is what a link leads to, or nil.
func (i podInfo) target() os.FileInfo { return i.to }

func (i podInfo) Mode() os.FileMode {
	m := os.FileMode(i.mode & 0o777)
	switch i.mode & 0o170000 {
	case 0o040000:
		m |= os.ModeDir
	case 0o120000:
		m |= os.ModeSymlink
	case 0o100000:
	case 0o010000:
		m |= os.ModeNamedPipe
	case 0o140000:
		m |= os.ModeSocket
	case 0o060000:
		m |= os.ModeDevice
	case 0o020000:
		m |= os.ModeDevice | os.ModeCharDevice
	default:
		m |= os.ModeIrregular
	}
	for bit, x := range map[uint32]os.FileMode{0o4000: os.ModeSetuid, 0o2000: os.ModeSetgid, 0o1000: os.ModeSticky} {
		if i.mode&bit != 0 {
			m |= x
		}
	}
	return m
}

func readPodInfo(line string) (i podInfo, ok bool) {
	f := strings.SplitN(line, " ", 4)
	if len(f) != 4 {
		return i, false
	}
	m, err := strconv.ParseUint(f[0], 16, 32)
	if err != nil {
		return i, false
	}
	i.mode = uint32(m)
	i.size, err = strconv.ParseInt(f[1], 10, 64)
	if err != nil {
		return i, false
	}
	i.time, err = strconv.ParseInt(f[2], 10, 64)
	i.name = f[3]
	return i, err == nil
}

func podPath(p string) string { return automation.Quote(path.Clean("/" + p)) }

func (s *podSet) info(p, how string) (os.FileInfo, error) {
	q := podPath(p)
	out, err := s.do("if [ -e " + q + " ] || [ -L " + q + " ]; then " + podStat + how + " " + q + "; else echo none; fi")
	if err != nil {
		return nil, err
	}
	out = strings.TrimSuffix(out, "\n")
	if out == "none" {
		return nil, os.ErrNotExist
	}
	i, ok := readPodInfo(out)
	if !ok {
		return nil, podTrouble(out)
	}
	i.name = path.Base(p)
	return i, nil
}

func (s *podSet) lstat(p string) (os.FileInfo, error) { return s.info(p, "") }
func (s *podSet) stat(p string) (os.FileInfo, error)  { return s.info(p, " -L") }

// list asks at once for the links and for what they lead to. A name with a
// line break is left out, as no line of this can be relied on to be its own.
func (s *podSet) list(p string) ([]os.FileInfo, error) {
	q := podPath(p)
	out, err := s.do("cd " + q + " 2>/dev/null || { ls -d " + q + "/. >/dev/null; echo; exit 1; }; [ -r . ] || { echo 'Permission denied'; exit 1; }; set -- ./* ./.[!.]* ./..?*; " +
		podStat + ` "$@" 2>/dev/null; [ $? -lt 126 ] || { echo 'There are too many files in this folder'; exit 1; }; printf '\035'; ` + podStat + ` -L "$@" 2>/dev/null; exit 0`)
	if err != nil {
		return nil, err
	}
	own, followed, _ := strings.Cut(out, "\x1d")
	read := func(text string) (list []podInfo) {
		for line := range strings.Lines(text) {
			i, ok := readPodInfo(strings.TrimSuffix(line, "\n"))
			name, local := strings.CutPrefix(i.name, "./")
			if !ok || !local || name == "" || strings.Contains(name, "/") {
				if !ok && len(list) > 0 { // the name before goes on here
					list = list[:len(list)-1]
				}
				continue
			}
			i.name = name
			list = append(list, i)
		}
		return list
	}
	to := map[string]os.FileInfo{}
	for _, i := range read(followed) {
		to[i.name] = i
	}
	infos := []os.FileInfo{}
	for _, i := range read(own) {
		if i.Mode()&os.ModeSymlink != 0 {
			i.to = to[i.name]
		}
		infos = append(infos, i)
	}
	return infos, nil
}

func (s *podSet) real(p string) (string, error) {
	out, err := s.do("readlink -f " + podPath(p))
	return strings.TrimSuffix(out, "\n"), err
}

func (s *podSet) home() (string, error) {
	out, err := s.do(s.begin() + "pwd")
	return strings.TrimSuffix(out, "\n"), err
}

func (s *podSet) begin() string {
	if s.start == "" {
		return ""
	}
	return "cd " + podPath(s.start) + " 2>/dev/null; "
}

func (s *podSet) abs(p string) (string, error) {
	if path.IsAbs(p) {
		return path.Clean(p), nil
	}
	h, err := s.home()
	return path.Join(h, p), err
}

func (s *podSet) run(script string) error { _, err := s.do(script); return err }

func (s *podSet) mkdir(p string) error     { return s.run("mkdir -p " + podPath(p)) }
func (s *podSet) remove(p string) error    { return s.run("rm -f " + podPath(p)) }
func (s *podSet) removeDir(p string) error { return s.run("rmdir " + podPath(p)) }
func (s *podSet) removeAll(p string) error { return s.run("rm -rf " + podPath(p)) }
func (s *podSet) join(a, b string) string  { return path.Join(a, b) }
func (s *podSet) base(p string) string     { return path.Base(p) }
func (s *podSet) chmod(p string, m os.FileMode) error {
	return s.run(fmt.Sprintf("chmod %o %s", fileBits(m), podPath(p)))
}

func fileBits(m os.FileMode) uint32 {
	n := uint32(m.Perm())
	for bit, x := range map[uint32]os.FileMode{0o4000: os.ModeSetuid, 0o2000: os.ModeSetgid, 0o1000: os.ModeSticky} {
		if m&x != 0 {
			n |= bit
		}
	}
	return n
}

// A file that takes the place of another gets its rights and its owner.
func (s *podSet) rename(from, to string, replace bool) error {
	f, t := podPath(from), podPath(to)
	if !replace {
		return s.run("if [ -e " + t + " ] || [ -L " + t + " ]; then echo 'File exists'; exit 1; fi; mv " + f + " " + t)
	}
	return s.run("if [ -d " + t + " ]; then echo 'There is a folder with this name'; exit 1; fi; " +
		"if m=$(stat -c '%a %u:%g' " + t + " 2>/dev/null); then chown \"${m#* }\" " + f + " 2>/dev/null; chmod \"${m% *}\" " + f + "; fi; mv -f " + f + " " + t)
}

func (s *podSet) finish(p string, i os.FileInfo) {
	m := os.FileMode(0o644)
	if runtime.GOOS != "windows" {
		m = i.Mode().Perm()
	}
	q := podPath(p)
	s.run(fmt.Sprintf("chmod %o %s; touch -d @%d %s 2>/dev/null || TZ=UTC touch -t %s %s", m, q, i.ModTime().Unix(), q, i.ModTime().UTC().Format("200601021504.05"), q))
}

// podFile holds the shell of its podSet until it is closed.
type podFile struct {
	s *podSet
	a *podAnswer
}

func (f *podFile) Read(p []byte) (int, error) {
	n, err := f.a.Read(p)
	if err == io.EOF && f.a.code != 0 {
		err = errors.New("the file could not be read to its end")
	}
	return n, err
}

func (f *podFile) Close() error {
	if !f.a.over { // what is still to come would mix with the next answer
		f.s.drop()
	}
	f.s.mu.Unlock()
	return nil
}

func (s *podSet) open(p string, at int64) (io.ReadCloser, error) {
	s.mu.Lock()
	r, err := s.opened(podPath(p), at)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return r, nil
}

func (s *podSet) opened(q string, at int64) (io.ReadCloser, error) {
	sh, err := s.shell()
	if err != nil {
		return nil, err
	}
	how := "cat"
	if at > 0 {
		how = "tail -c +" + strconv.FormatInt(at+1, 10)
	}
	a, err := sh.ask("[ -f " + q + " ] && [ -r " + q + " ] || { cat " + q + " | head -c 0; echo 'This cannot be read'; exit 1; }; echo ok; exec " + how + " " + q)
	if err != nil {
		s.drop()
		return nil, err
	}
	var first [3]byte
	if _, err := io.ReadFull(a, first[:]); err == nil && string(first[:]) == "ok\n" {
		return &podFile{s, a}, nil
	}
	rest, err := io.ReadAll(io.LimitReader(a, 4096))
	if err != nil || !a.over {
		s.drop()
		return nil, errors.Join(err, errNotConnected)
	}
	return nil, podTrouble(string(first[:]) + string(rest))
}

// podWriter is a program of its own in the container, so that what comes from
// a file is only ever read as that.
type podWriter struct {
	*io.PipeWriter
	sent int64 // what the file has at the end
	done chan error
	size strings.Builder
}

func (w *podWriter) Write(b []byte) (int, error) {
	n, err := w.PipeWriter.Write(b)
	w.sent += int64(n)
	return n, err
}

func (w *podWriter) Close() error {
	w.PipeWriter.Close()
	if err := <-w.done; err != nil {
		return err
	}
	if n, err := strconv.ParseInt(strings.TrimSpace(w.size.String()), 10, 64); err != nil || n != w.sent {
		return fmt.Errorf("kubectl has passed on %s of %d bytes", or(strings.TrimSpace(w.size.String()), "none"), w.sent)
	}
	return nil
}

// write fills a file. kubectl drops the rest of its input without a word when
// the other side closes its output, as a cat does that writes to a file. So
// the shell stays until the end, and tells how much has arrived.
func (s *podSet) write(before, sign, p string, at int64) (io.WriteCloser, error) {
	p = podPath(p)
	r, w := io.Pipe()
	out := &podWriter{PipeWriter: w, sent: at, done: make(chan error, 1)}
	go func() {
		err := s.feed(s.ctx, r, &out.size, before+"cat "+sign+" "+p+" || exit 1; wc -c < "+p)
		if err == nil { // it has read all, or the next Write fails
			r.CloseWithError(io.ErrClosedPipe)
		} else {
			r.CloseWithError(err)
		}
		out.done <- err
	}()
	return out, nil
}

func (s *podSet) create(p string, at int64) (io.WriteCloser, error) {
	if at > 0 {
		return s.write("", ">>", p, at)
	}
	return s.write("", ">", p, 0)
}

// stage makes a file that only its owner can read until finish.
func (s *podSet) stage(p string, at int64) (io.WriteCloser, error) {
	if at > 0 {
		return s.create(p, at)
	}
	return s.write("umask 077; set -C; ", ">", p, 0)
}

func (s *podSet) fork(ctx context.Context) (remoteFS, func(), error) {
	f := &podSet{ctx: ctx, feed: s.feed, start: s.start}
	return f, f.close, nil
}
