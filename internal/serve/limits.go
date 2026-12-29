package serve

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/argentumseven/gigaputty/internal/disk"
)

// A server takes files from devices that nobody watches, and anyone on the
// network may reach it. So there is an end to everything it takes.

const (
	defaultLimitGB = 10        // received from the start to the stop of a server
	keepFree       = 500 << 20 // that much of the disk is left alone
	checkEvery     = 16 << 20  // how much is received between two looks at the disk

	maxConns     = 32
	maxPerClient = 16 // browsers use six, and several devices can share an address

	maxWrong  = 10 // passwords from one address
	blockTime = 5 * time.Minute
)

// Variables for the tests.
var (
	stalled   = time.Minute // a transfer without any progress ends
	wrongWait = time.Second
	diskSpace = disk.Space
)

var (
	errTooMuch = errors.New("this server has received as much as it may")
	errSpace   = errors.New("the disk is almost full")
)

func hostOf(peer string) string {
	if h, _, err := net.SplitHostPort(peer); err == nil {
		return h
	}
	return peer
}

// quota counts what a server has received.
type quota struct {
	mu        sync.Mutex
	used, max int64
}

func (q *quota) take(n int64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if n > q.max-q.used {
		return errTooMuch
	}
	q.used += n
	return nil
}

func (q *quota) give(n int64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.used -= n
}

// Remaining is the byte allowance for this run, independent of free disk space.
func (s *Server) Remaining() int64 {
	s.quota.mu.Lock()
	defer s.quota.mu.Unlock()
	return s.quota.max - s.quota.used
}

// room tells whether n more bytes fit into the folder.
func (s *Server) room(n int64) error {
	free, total, ok := diskSpace(s.Dir)
	if ok && free < min(keepFree, total/20)+uint64(n) {
		return errSpace
	}
	return nil
}

// guests holds the passwords that were wrong, by address.
type guests struct {
	mu    sync.Mutex
	wrong map[string]*wrong
}

type wrong struct {
	n    int
	last time.Time
}

// try runs right unless the address has to wait. Guesses that come side by side
// count one after the other.
func (g *guests) try(host string, right func() bool) (ok, blocked bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.wrong[host]
	if w != nil && time.Since(w.last) > blockTime {
		delete(g.wrong, host)
		w = nil
	}
	if w != nil && w.n >= maxWrong {
		return false, true
	}
	if right() {
		delete(g.wrong, host)
		return true, false
	}
	if w == nil {
		if g.wrong == nil {
			g.wrong = map[string]*wrong{}
		}
		if len(g.wrong) >= 10000 {
			for h, x := range g.wrong {
				if time.Since(x.last) > blockTime {
					delete(g.wrong, h)
				}
			}
		}
		if len(g.wrong) >= 10000 {
			return false, true
		}
		w = &wrong{}
		g.wrong[host] = w
	}
	w.n, w.last = w.n+1, time.Now()
	return false, false
}

// limited accepts only so many connections at a time.
type limited struct {
	net.Listener
	s   *Server
	mu  sync.Mutex
	all int
	by  map[string]int
}

func (s *Server) limit(l net.Listener) net.Listener {
	return &limited{Listener: l, s: s, by: map[string]int{}}
}

func (l *limited) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		host := hostOf(c.RemoteAddr().String())
		l.mu.Lock()
		fine := l.all < maxConns && l.by[host] < maxPerClient
		if fine {
			l.all++
			l.by[host]++
		}
		l.mu.Unlock()
		if fine {
			return &limitedConn{Conn: c, free: sync.OnceFunc(func() { l.free(host) })}, nil
		}
		c.Close()
		l.s.event(host, "denied", "", 0, errors.New("too many connections"))
	}
}

func (l *limited) free(host string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.all--
	if l.by[host]--; l.by[host] == 0 {
		delete(l.by, host)
	}
}

type limitedConn struct {
	net.Conn
	free func()
}

func (c *limitedConn) Close() error {
	defer c.free()
	return c.Conn.Close()
}

// steady ends an HTTP transfer that stands still, however long one that goes on
// may take.
type steady struct{ c *http.ResponseController }

func (s steady) read()  { s.c.SetReadDeadline(time.Now().Add(stalled)) }
func (s steady) write() { s.c.SetWriteDeadline(time.Now().Add(stalled)) }

// uploads are the files that one client has sent. It may rename them, as many
// programs send a file under another name first.
type uploads struct {
	mu    sync.Mutex
	names map[string]os.FileInfo
}

func (u *uploads) add(name string, info os.FileInfo) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.names == nil {
		u.names = map[string]os.FileInfo{}
	}
	u.names[filepath.Clean(name)] = info
}

func (u *uploads) has(name string, now os.FileInfo) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	saved := u.names[filepath.Clean(name)]
	return saved != nil && now.Mode().IsRegular() && os.SameFile(saved, now)
}

func (u *uploads) moved(from, to string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if info := u.names[filepath.Clean(from)]; info != nil {
		delete(u.names, filepath.Clean(from))
		u.names[filepath.Clean(to)] = info
	}
}

func (o *Options) limitGB() (int64, error) {
	switch {
	case o.LimitGB < 0 || o.LimitGB > 1<<20:
		return 0, fmt.Errorf("a limit of %d GB is not possible", o.LimitGB)
	case o.LimitGB == 0:
		return defaultLimitGB << 30, nil
	}
	return int64(o.LimitGB) << 30, nil
}
