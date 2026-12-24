package serve

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"

	"github.com/pin/tftp/v3"
)

func (s *Server) tftp(addr string) error {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	s.Listening = pc.LocalAddr().String()
	srv := tftp.NewServer(func(name string, rf io.ReaderFrom) error {
		peer := ""
		t, ok := rf.(tftp.OutgoingTransfer)
		if ok {
			a := t.RemoteAddr()
			peer = a.String()
		}
		f, err := s.open(name)
		if err != nil {
			s.event(peer, "denied", name, 0, err)
			return err
		}
		defer f.Close()
		st, err := f.Stat()
		if err == nil && st.IsDir() {
			err = os.ErrNotExist
		}
		if err != nil {
			return err
		}
		if ok {
			t.SetSize(st.Size())
		}
		n, err := rf.ReadFrom(f)
		s.event(peer, "sent", name, n, err)
		return err
	}, func(name string, wt io.WriterTo) error {
		peer := ""
		if t, ok := wt.(tftp.IncomingTransfer); ok {
			a := t.RemoteAddr()
			peer = a.String()
		}
		u, err := s.create(name, peer)
		if err != nil {
			s.event(peer, "denied", name, 0, err)
			return err
		}
		_, err = wt.WriteTo(u)
		return u.finish(err)
	})
	srv.SetTimeout(5 * time.Second)
	srv.SetRetries(6)
	go srv.Serve(pc)
	s.stop = func() { pc.Close(); go srv.Shutdown() }
	return nil
}

func (s *Server) syslog(addr string) error {
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return err
	}
	s.Listening = pc.LocalAddr().String()
	s.stop = func() { pc.Close() }
	go func() {
		files := map[string]*bufio.Writer{}
		buf := make([]byte, 64<<10)
		for {
			n, from, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			host, _, _ := net.SplitHostPort(from.String())
			text := strings.Map(func(r rune) rune {
				if r < 0x20 && r != '\t' || r == 0x7f {
					return -1
				}
				return r
			}, string(bytes.ToValidUTF8(buf[:n], []byte("?"))))
			sev, text := severity(text)
			s.log(Event{Time: time.Now().UnixMilli(), Kind: Syslog, Peer: host, Action: "message", Name: text, Size: int64(sev)})
			if s.root == nil {
				continue
			}
			w := files[host]
			if w == nil && len(files) < 1000 {
				name := strings.NewReplacer(":", "_", "%", "_").Replace(host) + ".log"
				f, err := s.root.OpenFile(name, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
				if err != nil {
					continue
				}
				s.track(f)
				w = bufio.NewWriter(f)
				files[host] = w
			}
			if w != nil {
				fmt.Fprintf(w, "%s %s\n", time.Now().Format(time.RFC3339), text)
				w.Flush()
			}
		}
	}()
	return nil
}

// severity splits off the leading <priority>. 0 is an emergency and 7 debug.
func severity(s string) (int, string) {
	if i := strings.IndexByte(s, '>'); len(s) > 2 && s[0] == '<' && i > 1 && i <= 4 {
		n := 0
		for _, c := range s[1:i] {
			if c < '0' || c > '9' {
				return 6, s
			}
			n = n*10 + int(c-'0')
		}
		return n & 7, s[i+1:]
	}
	return 6, s
}
