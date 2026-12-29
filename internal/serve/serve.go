// Package serve runs small file servers for devices that can only fetch or
// push files: TFTP, FTP, SCP/SFTP, HTTP and HTTPS. It also receives syslog messages.
//
// Every server is confined to one folder. Files are never replaced unless
// Overwrite is set.
package serve

import (
	"cmp"
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/argentumseven/gigaputty/internal/fault"
	"github.com/argentumseven/gigaputty/internal/vault"
)

// Kinds of servers.
const (
	TFTP   = "tftp"
	FTP    = "ftp"
	SCP    = "scp" // SSH with SCP and SFTP, no shell
	HTTP   = "http"
	HTTPS  = "https"
	Syslog = "syslog"
)

// Encrypted reports whether the server always encrypts transfers.
func Encrypted(kind string) bool { return kind == SCP || kind == HTTPS }

// DefaultPort returns the standard port of a server.
func DefaultPort(kind string) int {
	return map[string]int{TFTP: 69, FTP: 21, SCP: 22, HTTP: 80, HTTPS: 443, Syslog: 514}[kind]
}

// Options configure a server.
type Options struct {
	Kind      string `json:"kind"`
	Dir       string `json:"dir"`
	Host      string `json:"host,omitempty"` // address to listen on, "" = all
	Port      int    `json:"port,omitempty"`
	User      string `json:"user,omitempty"` // optional for FTP, HTTP and HTTPS
	Password  string `json:"password,omitempty"`
	Write     bool   `json:"write,omitempty"`     // accept files
	Overwrite bool   `json:"overwrite,omitempty"` // replace existing files
	LimitGB   int    `json:"limitGB,omitempty"`   // how much it receives at most, 0 = 10
	Minutes   int    `json:"minutes,omitempty"`   // stop by itself, 0 = never
	// OldAlgorithms lets the SCP server speak obsolete encryption as well, for
	// devices that know nothing better.
	OldAlgorithms bool   `json:"oldAlgorithms,omitempty"`
	LegacyPeer    string `json:"legacyPeer,omitempty"`
	// HTTPS uses a temporary certificate when both paths are empty.
	CertFile string `json:"certFile,omitempty"`
	KeyFile  string `json:"keyFile,omitempty"`
	// KeyDir holds the host key of the SCP server.
	KeyDir  string         `json:"-"`
	Profile *vault.Profile `json:"-"`
}

// Event is something a server did.
type Event struct {
	Time   int64  `json:"time"` // ms
	Kind   string `json:"kind"`
	Peer   string `json:"peer"`
	Action string `json:"action"` // sent, received, denied, message, started, stopped
	Name   string `json:"name,omitempty"`
	Size   int64  `json:"size,omitempty"`
	Level  int    `json:"level,omitempty"` // of a syslog message, 0 is an emergency and 7 debug
	Error  string `json:"error,omitempty"`
}

var levels = [8]string{"emergency", "alert", "critical", "error", "warning", "notice", "info", "debug"}

// Severity names the level of a syslog message. Other events have none.
func (e Event) Severity() string {
	if e.Kind != Syslog || e.Action != "message" {
		return ""
	}
	return levels[e.Level&7]
}

// Server is a running server.
type Server struct {
	Options
	Listening   string // address and port in use
	Fingerprint string // SHA-256 of the HTTPS leaf certificate
	Certificate string // public certificate in PEM format

	root  *os.Root
	log   func(Event)
	mu    sync.Mutex
	conns map[io.Closer]bool
	stop  func()
	timer *time.Timer
	done  bool

	filesMu sync.Mutex // coordinate publication and no-overwrite renames
	quota   quota
	guests  guests
}

// Start begins listening. log is called from several goroutines.
func Start(o Options, log func(Event)) (*Server, error) {
	if o.OldAlgorithms {
		local, peer := net.ParseIP(o.Host), net.ParseIP(o.LegacyPeer)
		if o.Kind != SCP || local == nil || local.IsUnspecified() || local.IsMulticast() || peer == nil || peer.IsUnspecified() || peer.IsMulticast() {
			return nil, errors.New("legacy SCP needs a specific local address and one device IP address")
		}
		if o.Minutes < 1 || o.Minutes > 15 {
			return nil, errors.New("legacy SCP is limited to 15 minutes")
		}
	} else {
		o.LegacyPeer = ""
	}
	if o.Port == 0 {
		o.Port = DefaultPort(o.Kind)
	}
	if (o.Kind == HTTPS || o.Kind == HTTP || o.Kind == FTP) && o.User == "" && o.Password != "" {
		return nil, errors.New("set a user name to require a password")
	}
	if o.Kind == SCP && (o.User == "" || o.Password == "") {
		return nil, errors.New("the SCP server needs a user name and a password")
	}
	if o.User != "" && o.Password == "" && o.Kind != TFTP && o.Kind != Syslog {
		return nil, errors.New("set a password for " + o.User)
	}
	limit, err := o.limitGB()
	if err != nil {
		return nil, err
	}
	s := &Server{Options: o, log: log, conns: map[io.Closer]bool{}, quota: quota{max: limit}}
	if o.Dir != "" || o.Kind != Syslog {
		st, err := os.Stat(o.Dir)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() {
			return nil, errors.New(o.Dir + " is not a folder")
		}
		if s.root, err = os.OpenRoot(o.Dir); err != nil {
			return nil, err
		}
	}
	addr := net.JoinHostPort(o.Host, strconv.Itoa(o.Port))
	switch o.Kind {
	case TFTP:
		err = s.tftp(addr)
	case FTP:
		err = s.ftp(addr)
	case SCP:
		err = s.scp(addr)
	case HTTP, HTTPS:
		err = s.http(addr)
	case Syslog:
		err = s.syslog(addr)
	default:
		err = errors.New("unknown server " + o.Kind)
	}
	if err != nil {
		if s.root != nil {
			s.root.Close()
		}
		return nil, explain(err, o)
	}
	s.event("", "started", s.Listening, 0, nil)
	if o.Minutes > 0 {
		s.timer = time.AfterFunc(time.Duration(o.Minutes)*time.Minute, s.Close)
	}
	return s, nil
}

func explain(err error, o Options) error {
	port := o.Port
	var code syscall.Errno
	windows := runtime.GOOS == "windows" && errors.As(err, &code)
	switch {
	case windows && code == 10048, errors.Is(err, syscall.EADDRINUSE):
		return fmt.Errorf("port %d is in use by another program", port)
	case windows && code == 10013:
		return fmt.Errorf("Windows does not give port %d to this program: another one holds it, or it is reserved. Choose another port", port)
	case windows && code == 10049, errors.Is(err, syscall.EADDRNOTAVAIL):
		return fmt.Errorf("this computer does not have the address %s at the moment", o.Host)
	case errors.Is(err, os.ErrPermission) && port < 1024:
		if runtime.GOOS == "linux" {
			return fmt.Errorf("port %d needs administrator rights: choose a port above 1023, or allow it once with: sudo sysctl net.ipv4.ip_unprivileged_port_start=%d", port, port)
		}
		return fmt.Errorf("port %d needs administrator rights, choose a port above 1023", port)
	}
	return err
}

// Close stops the server and drops its connections.
func (s *Server) Close() {
	s.mu.Lock()
	if s.done {
		s.mu.Unlock()
		return
	}
	s.done = true
	conns := s.conns
	s.conns = nil
	s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
	}
	s.stop()
	for c := range conns {
		c.Close()
	}
	if s.root != nil {
		s.root.Close()
	}
	s.event("", "stopped", "", 0, nil)
}

func (s *Server) track(c io.Closer) (release func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns == nil {
		c.Close()
		return func() {}
	}
	s.conns[c] = true
	return func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}
}

func (s *Server) event(peer, action, name string, size int64, err error) {
	if h, _, e := net.SplitHostPort(peer); e == nil {
		peer = h
	}
	e := Event{Time: time.Now().UnixMilli(), Kind: s.Kind, Peer: peer, Action: action, Name: name, Size: size}
	if err != nil && !errors.Is(err, io.EOF) {
		e.Error = err.Error()
	}
	s.log(e)
}

// guard runs what serves one client. A mistake there ends only that.
func (s *Server) guard(peer string, fn func()) {
	if err := fault.Catch(func() error { fn(); return nil }); err != nil {
		s.event(peer, "denied", "", 0, err)
	}
}

var (
	errWrong   = errors.New("wrong user name or password")
	errBlocked = errors.New("too many wrong passwords, try again in some minutes")
)

// login checks who a client is. An address with many wrong passwords has to wait.
func (s *Server) login(peer, user, pass string) error {
	if s.User == "" {
		return nil
	}
	ok, blocked := s.guests.try(hostOf(peer), func() bool {
		u := subtle.ConstantTimeCompare([]byte(user), []byte(s.User))
		p := subtle.ConstantTimeCompare([]byte(pass), []byte(s.Password))
		return u&p == 1
	})
	switch {
	case ok:
		return nil
	case blocked:
		return errBlocked
	}
	time.Sleep(wrongWait)
	return errWrong
}

// clean turns a name sent by a client into one relative to the folder.
func clean(name string) string {
	name = strings.ReplaceAll(name, `\`, "/")
	return filepath.FromSlash(strings.TrimPrefix(path.Clean("/"+name), "/"))
}

func (s *Server) open(name string) (*os.File, error) {
	f, err := s.root.Open(or(clean(name), "."))
	if err != nil {
		return nil, plain(err)
	}
	return f, nil
}

func or(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

var errReadOnly = errors.New("this server only hands out files")

// upload receives a file. The data is written under a temporary name first, so
// that a broken transfer does not replace anything or look complete.
type upload struct {
	*os.File
	s         *Server
	tmp, name string
	peer      string
	from      *uploads
	mu        sync.Mutex // SFTP writes parts side by side
	at        int64      // where Write goes on
	size      int64
	checked   int64 // the size when the disk was looked at
	failed    error // of the first part that is missing
	closed    bool
}

// create begins to receive a file. It is added to the uploads of the client, if
// there are any.
func (s *Server) create(name, peer string, from *uploads) (*upload, error) {
	if !s.Write {
		return nil, errReadOnly
	}
	name = clean(name)
	if name == "" {
		return nil, errors.New("a file name is needed")
	}
	if err := s.room(0); err != nil {
		return nil, err
	}
	tmp := name + ".gppart-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	f, err := s.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, plain(err)
	}
	return &upload{File: f, s: s, tmp: tmp, name: name, peer: peer, from: from}, nil
}

// grow makes sure that a file may have this size. A client that writes far
// behind the end pays for the gap as well.
func (u *upload) grow(size int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if size < 0 {
		return errTooMuch
	}
	if size <= u.size {
		return nil
	}
	if u.size == 0 || size-u.checked > checkEvery {
		if err := u.s.room(size - u.size); err != nil {
			return err
		}
		u.checked = size
	}
	if err := u.s.quota.take(size - u.size); err != nil {
		return err
	}
	u.size = size
	return nil
}

func (u *upload) Write(b []byte) (int, error) {
	if err := u.grow(u.at + int64(len(b))); err != nil {
		return 0, u.fail(err)
	}
	n, err := u.File.Write(b)
	u.at += int64(n)
	return n, u.fail(err)
}

// ReadFrom and WriteString hide those of the file, which would pass by what is
// counted.
func (u *upload) ReadFrom(r io.Reader) (int64, error) {
	return io.Copy(struct{ io.Writer }{u}, r)
}
func (u *upload) WriteString(s string) (int, error) { return u.Write([]byte(s)) }

func (u *upload) WriteAt(b []byte, at int64) (int, error) {
	if at < 0 {
		return 0, os.ErrInvalid
	}
	if err := u.grow(at + int64(len(b))); err != nil {
		return 0, u.fail(err)
	}
	n, err := u.File.WriteAt(b, at)
	return n, u.fail(err)
}

// fail remembers an error, as a client may close the file as if all were well.
func (u *upload) fail(err error) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed == nil {
		u.failed = err
	}
	return err
}

// finish keeps the file, or drops it when err is set.
func (u *upload) finish(err error) error {
	if u.closed {
		return nil
	}
	u.closed = true
	if err == nil {
		err = u.failed
	}
	var written os.FileInfo
	if u.from != nil && !u.s.Overwrite && err == nil {
		written, err = u.File.Stat()
	}
	if cerr := u.File.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		u.s.filesMu.Lock()
		err = u.place()
		if err == nil && written != nil {
			u.from.add(u.name, written)
		}
		u.s.filesMu.Unlock()
	}
	if err != nil {
		u.s.root.Remove(u.tmp)
		u.s.quota.give(u.size)
	}
	u.s.event(u.peer, "received", filepath.ToSlash(u.name), u.size, err)
	return err
}

func (u *upload) place() error {
	if u.s.Overwrite {
		return u.s.root.Rename(u.tmp, u.name)
	}
	ext := filepath.Ext(u.name)
	base := strings.TrimSuffix(u.name, ext)
	for i := 1; i < 10000; i++ {
		n := u.name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		// Reserve the name, so that two uploads cannot take the same one.
		f, err := u.s.root.OpenFile(n, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return plain(err)
		}
		f.Close()
		u.name = n
		if err := u.s.root.Rename(u.tmp, n); err != nil {
			u.s.root.Remove(n)
			return err
		}
		return nil
	}
	return errors.New("too many files of that name")
}

// plain drops the local path from an error before a client sees it.
func plain(err error) error {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return os.ErrNotExist
	case errors.Is(err, os.ErrPermission):
		return os.ErrPermission
	case errors.Is(err, os.ErrExist):
		return os.ErrExist
	}
	var p *os.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	return err
}

// Address is one at which devices could reach this computer.
type Address struct {
	IP   string `json:"ip"`
	Name string `json:"name"` // of the network adapter, as the system calls it
}

// Addresses lists the addresses devices could reach this computer at. The one
// that the system would use for a way out of its own networks comes first.
func Addresses() []Address {
	usual, ways := wayOut(), map[Address]bool{}
	var out []Address
	adapters, _ := net.Interfaces()
	for _, i := range adapters {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		list, _ := i.Addrs()
		for _, a := range list {
			if n, ok := a.(*net.IPNet); ok && !n.IP.IsLoopback() && !n.IP.IsLinkLocalUnicast() {
				a := Address{n.IP.String(), i.Name}
				ways[a] = i.Index == usual
				out = append(out, a)
			}
		}
	}
	rank := func(a Address) int {
		switch {
		case strings.Contains(a.IP, ":"):
			return 2
		case ways[a]:
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b Address) int {
		return cmp.Or(rank(a)-rank(b), strings.Compare(a.Name, b.Name), strings.Compare(a.IP, b.IP))
	})
	return out
}
