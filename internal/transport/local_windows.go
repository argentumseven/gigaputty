package transport

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// localConn is a program in a Windows pseudo console.
//
// Three things end it, in any order and at the same time: the program exits,
// the user closes the tile, or the program window goes away. The console must
// be released exactly once: a second release damages the memory of the whole
// process. And its output has to be read until it is gone, because older
// versions of Windows wait for that.
type localConn struct {
	name    string
	in, out *os.File
	process windows.Handle

	mu      sync.Mutex
	console windows.Handle // 0 = released
	hangup  sync.Once
	gone    chan struct{} // closed when the user closed the connection
	ended   chan struct{} // closed when there is no more output

	data chan []byte
	rest []byte
	exit atomic.Uint32
}

func openLocal(o *Options) (Conn, error) {
	if windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find() != nil {
		return nil, errors.New("local shells need Windows 10 1809 or newer")
	}
	l := o.Session.Local
	name, args := expandHome(l.Command), l.Args
	if name == "" {
		sh := LocalShells()[0]
		name, args = sh.Command, sh.Args
	}
	// Windows itself would also look in the current folder.
	path, err := exec.LookPath(name)
	if err != nil {
		return nil, err
	}
	line := syscall.EscapeArg(path)
	for _, a := range args {
		line += " " + syscall.EscapeArg(a)
	}
	dir := expandHome(l.Dir)
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(strings.ToUpper(kv), "TERM_PROGRAM=") })
	c, err := startConsole(line, dir, append(env, "TERM_PROGRAM=GigaPuTTY"), o.Cols, o.Rows)
	if err != nil {
		return nil, err
	}
	base := filepath.Base(path)
	c.name = strings.TrimSuffix(base, filepath.Ext(base))
	return c, nil
}

func coord(cols, rows int) windows.Coord {
	return windows.Coord{X: int16(min(max(cols, 1), 32767)), Y: int16(min(max(rows, 1), 32767))}
}

func startConsole(line, dir string, env []string, cols, rows int) (*localConn, error) {
	var theirIn, ourIn, ourOut, theirOut, console windows.Handle
	if err := windows.CreatePipe(&theirIn, &ourIn, nil, 0); err != nil {
		return nil, os.NewSyscallError("CreatePipe", err)
	}
	if err := windows.CreatePipe(&ourOut, &theirOut, nil, 0); err != nil {
		windows.CloseHandle(theirIn)
		windows.CloseHandle(ourIn)
		return nil, os.NewSyscallError("CreatePipe", err)
	}
	err := windows.CreatePseudoConsole(coord(cols, rows), theirIn, theirOut, 0, &console)
	// The console has its own copies. With ours open, the end would never show.
	windows.CloseHandle(theirIn)
	windows.CloseHandle(theirOut)
	if err != nil {
		windows.CloseHandle(ourIn)
		windows.CloseHandle(ourOut)
		return nil, os.NewSyscallError("CreatePseudoConsole", err)
	}
	c := &localConn{
		in: os.NewFile(uintptr(ourIn), "console input"), out: os.NewFile(uintptr(ourOut), "console output"),
		console: console, gone: make(chan struct{}), ended: make(chan struct{}), data: make(chan []byte),
	}
	c.exit.Store(exitUnknown)
	go c.pump()
	c.process, err = startIn(console, line, dir, env)
	if err != nil {
		c.Close()
		go func() {
			<-c.ended
			c.in.Close()
			c.out.Close()
		}()
		return nil, err
	}
	go c.watch()
	return c, nil
}

// startIn starts a program inside the console.
func startIn(console windows.Handle, line, dir string, env []string) (windows.Handle, error) {
	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return 0, os.NewSyscallError("InitializeProcThreadAttributeList", err)
	}
	defer attrs.Delete()
	// The value is the handle itself, not a pointer to it.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&console)), unsafe.Sizeof(console)); err != nil {
		return 0, os.NewSyscallError("UpdateProcThreadAttribute", err)
	}
	cmd, err := windows.UTF16PtrFromString(line)
	if err != nil {
		return 0, err
	}
	var in *uint16
	if dir != "" {
		if in, err = windows.UTF16PtrFromString(dir); err != nil {
			return 0, err
		}
	}
	block, err := envBlock(env)
	if err != nil {
		return 0, err
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	si.Flags = windows.STARTF_USESTDHANDLES // none, so that ours are not passed on
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, cmd, nil, nil, false, windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT, &block[0], in, &si.StartupInfo, &pi); err != nil {
		return 0, &os.PathError{Op: "start", Path: line, Err: err}
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

func envBlock(env []string) ([]uint16, error) {
	var out []uint16
	for _, kv := range env {
		if strings.IndexByte(kv, 0) >= 0 {
			return nil, windows.ERROR_INVALID_PARAMETER
		}
		out = append(append(out, utf16.Encode([]rune(kv))...), 0)
	}
	if len(out) == 0 {
		out = append(out, 0)
	}
	return append(out, 0), nil
}

// pump reads all output until the console is gone, also when nobody wants it.
func (c *localConn) pump() {
	defer close(c.ended)
	for {
		buf := make([]byte, 32<<10)
		n, err := c.out.Read(buf)
		if n > 0 {
			select {
			case c.data <- buf[:n]:
			case <-c.gone:
			}
		}
		if err != nil {
			return
		}
	}
}

// watch waits for the program and takes the console down after it.
func (c *localConn) watch() {
	windows.WaitForSingleObject(c.process, windows.INFINITE)
	var code uint32
	if windows.GetExitCodeProcess(c.process, &code) == nil {
		c.exit.Store(code)
	}
	c.release()
	<-c.ended
	c.in.Close()
	c.out.Close()
	windows.CloseHandle(c.process)
}

// release gives the console back once. It ends the programs in it.
func (c *localConn) release() {
	c.mu.Lock()
	h := c.console
	c.console = 0
	c.mu.Unlock()
	if h != 0 {
		windows.ClosePseudoConsole(h)
	}
}

func (c *localConn) Read(b []byte) (int, error) {
	if len(c.rest) == 0 {
		select {
		case c.rest = <-c.data:
		case <-c.gone:
			return 0, io.EOF
		case <-c.ended:
			return 0, io.EOF
		}
	}
	n := copy(b, c.rest)
	c.rest = c.rest[n:]
	return n, nil
}

func (c *localConn) Write(b []byte) (int, error) { return c.in.Write(b) }

func (c *localConn) Resize(cols, rows int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.console == 0 {
		return os.ErrClosed
	}
	return windows.ResizePseudoConsole(c.console, coord(cols, rows))
}

// Close hangs up. It does not wait: a program may take its time to end.
func (c *localConn) Close() error {
	c.hangup.Do(func() {
		close(c.gone)
		go c.release() // watch does the rest when the program is gone
	})
	return nil
}

func (c *localConn) Info() Info { return Info{Protocol: "local", Remote: c.name} }

const exitUnknown = ^uint32(0)

// ExitStatus is the exit code of the program, or -1 while it is not known.
func (c *localConn) ExitStatus() int {
	select {
	case <-c.ended:
		if code := c.exit.Load(); code != exitUnknown {
			return int(int32(code))
		}
	default:
	}
	return -1
}

// LocalShells lists shells worth offering, best first.
func LocalShells() []LocalShell {
	out := []LocalShell{}
	for _, s := range []LocalShell{
		{"PowerShell 7", "pwsh.exe", []string{"-NoLogo"}},
		{"Windows PowerShell", "powershell.exe", []string{"-NoLogo"}},
		{"Command Prompt", "cmd.exe", nil},
		{"WSL", "wsl.exe", []string{"~"}},
	} {
		if p, err := exec.LookPath(s.Command); err == nil {
			s.Command = p
			out = append(out, s)
		}
	}
	for _, p := range []string{filepath.Join(os.Getenv("ProgramFiles"), `Git\bin\bash.exe`)} {
		if _, err := os.Stat(p); err == nil && filepath.IsAbs(p) {
			out = append(out, LocalShell{"Git Bash", p, []string{"-l", "-i"}})
		}
	}
	if len(out) == 0 {
		out = append(out, LocalShell{Name: "Command Prompt", Command: "cmd.exe"})
	}
	return out
}
