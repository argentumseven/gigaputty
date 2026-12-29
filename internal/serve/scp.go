package serve

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	ssh "github.com/argentumseven/gigaputty/internal/xssh"
)

// hostKey loads or creates a key of the server.
func (s *Server) hostKey(file string, make func() (any, error)) (ssh.Signer, error) {
	data, err := s.Profile.Read(file)
	if errors.Is(err, os.ErrNotExist) {
		k, err := make()
		if err != nil {
			return nil, err
		}
		block, err := ssh.MarshalPrivateKey(k, "file server")
		if err != nil {
			return nil, err
		}
		data = pem.EncodeToMemory(block)
		if err := s.Profile.Write(file, data); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return ssh.ParsePrivateKey(data)
}

func (s *Server) scp(addr string) error {
	good := ssh.SupportedAlgorithms()
	cfg := &ssh.ServerConfig{
		MaxAuthTries: 4,
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			err := s.login(c.RemoteAddr().String(), c.User(), string(pass))
			if err == nil {
				return nil, nil
			}
			s.event(c.RemoteAddr().String(), "denied", c.User(), 0, err)
			return nil, err
		},
	}
	cfg.KeyExchanges, cfg.Ciphers, cfg.MACs = good.KeyExchanges, good.Ciphers, good.MACs
	if s.OldAlgorithms {
		// No DES, RC4, group 1 or MD5, even during maintenance.
		cfg.KeyExchanges = append(cfg.KeyExchanges, ssh.InsecureKeyExchangeDH14SHA1)
		cfg.Ciphers = append(cfg.Ciphers, ssh.InsecureCipherAES128CBC)
	}
	ed, err := s.hostKey(filepath.Join(s.KeyDir, "server_ed25519"), func() (any, error) {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		return k, err
	})
	if err != nil {
		return err
	}
	rs, err := s.hostKey(filepath.Join(s.KeyDir, "server_rsa"), func() (any, error) { return rsa.GenerateKey(rand.Reader, 2048) })
	if err != nil {
		return err
	}
	if !s.OldAlgorithms { // no signatures with SHA-1
		as, ok := rs.(ssh.AlgorithmSigner)
		if !ok {
			return errors.New("the RSA host key cannot choose how it signs")
		}
		if rs, err = ssh.NewSignerWithAlgorithms(as, []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512}); err != nil {
			return err
		}
	}
	cfg.AddHostKey(ed)
	cfg.AddHostKey(rs)
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.Listening = l.Addr().String()
	s.stop = func() { l.Close() }
	l = s.limit(l)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			if s.OldAlgorithms && !net.ParseIP(hostOf(c.RemoteAddr().String())).Equal(net.ParseIP(s.LegacyPeer)) {
				c.Close()
				continue
			}
			go s.guard(c.RemoteAddr().String(), func() { s.serveSSH(c, cfg) })
		}
	}()
	return nil
}

func (s *Server) serveSSH(nc net.Conn, cfg *ssh.ServerConfig) {
	defer s.track(nc)()
	defer nc.Close()
	nc.SetDeadline(time.Now().Add(time.Minute))
	c, chans, reqs, err := ssh.NewServerConn(nc, cfg)
	if err != nil {
		if !errors.Is(err, io.EOF) && !strings.Contains(err.Error(), "no auth passed yet") {
			s.event(nc.RemoteAddr().String(), "denied", "", 0, err)
		}
		return
	}
	nc.SetDeadline(time.Time{})
	peer := c.RemoteAddr().String()
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() != "session" {
			nch.Reject(ssh.Prohibited, "files only")
			continue
		}
		ch, reqs, err := nch.Accept()
		if err != nil {
			return
		}
		go s.guard(peer, func() {
			defer ch.Close()
			for r := range reqs {
				var p struct{ Value string }
				switch r.Type {
				case "subsystem":
					if ssh.Unmarshal(r.Payload, &p) == nil && p.Value == "sftp" {
						r.Reply(true, nil)
						go ssh.DiscardRequests(reqs)
						h := &sftpHandler{s: s, peer: peer, sent: &uploads{}}
						srv := sftp.NewRequestServer(ch, sftp.Handlers{FileGet: h, FilePut: h, FileCmd: h, FileList: h})
						srv.Serve()
						srv.Close()
						return
					}
				case "exec":
					if ssh.Unmarshal(r.Payload, &p) == nil {
						if from, name, ok := scpCommand(p.Value); ok {
							r.Reply(true, nil)
							go ssh.DiscardRequests(reqs)
							code := byte(0)
							if err := s.scpCopy(ch, peer, from, name); err != nil {
								code = 1
							}
							ch.SendRequest("exit-status", false, []byte{0, 0, 0, code})
							return
						}
					}
				case "shell":
					r.Reply(true, nil)
					io.WriteString(ch, "This server only copies files.\r\n")
					ch.SendRequest("exit-status", false, []byte{0, 0, 0, 1})
					return
				case "pty-req", "env":
					r.Reply(true, nil)
					continue
				}
				r.Reply(false, nil)
			}
		})
	}
}

// scpCommand understands "scp -t name" and "scp -f name".
func scpCommand(cmd string) (from bool, name string, ok bool) {
	f := strings.Fields(cmd)
	if len(f) < 2 || path.Base(f[0]) != "scp" {
		return
	}
	mode := byte(0)
	i := 1
	for ; i < len(f) && strings.HasPrefix(f[i], "-"); i++ {
		if f[i] == "--" {
			i++
			break
		}
		for _, c := range []byte(f[i][1:]) {
			if c == 't' || c == 'f' {
				mode = c
			}
			if c == 'r' {
				return // folders are left to SFTP
			}
		}
	}
	name = strings.Trim(strings.Join(f[i:], " "), `'"`)
	return mode == 'f', name, mode != 0
}

func (s *Server) scpCopy(ch ssh.Channel, peer string, from bool, name string) error {
	r := bufio.NewReader(ch)
	fail := func(err error) error {
		s.event(peer, "denied", name, 0, err)
		fmt.Fprintf(ch, "\x01scp: %s\n", err)
		return err
	}
	ack := func() error {
		b, err := r.ReadByte()
		if err == nil && b != 0 {
			msg, _ := r.ReadSlice('\n') // no more than the buffer holds
			err = errors.New(strings.TrimSpace(string(msg)))
		}
		return err
	}
	if from {
		if err := ack(); err != nil {
			return err
		}
		f, err := s.open(name)
		if err != nil {
			return fail(err)
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil || !st.Mode().IsRegular() {
			return fail(errors.New("not a regular file"))
		}
		fmt.Fprintf(ch, "C0644 %d %s\n", st.Size(), path.Base(filepath.ToSlash(clean(name))))
		if err := ack(); err != nil {
			return err
		}
		n, err := io.CopyN(ch, f, st.Size())
		if err == nil {
			ch.Write([]byte{0})
			ack()
		}
		s.event(peer, "sent", name, n, err)
		return err
	}
	ch.Write([]byte{0})
	for {
		b, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			return fail(errors.New("unexpected request"))
		}
		if err != nil {
			return nil // no more files
		}
		l := string(b)
		if l[0] == 'T' {
			ch.Write([]byte{0})
			continue
		}
		p := strings.SplitN(strings.TrimRight(l, "\r\n"), " ", 3)
		size, perr := int64(0), errors.New("unexpected request")
		if l[0] == 'C' && len(p) == 3 {
			size, perr = strconv.ParseInt(p[1], 10, 64)
		}
		if perr != nil || size < 0 {
			return fail(errors.New("unexpected request"))
		}
		dst := name
		if i, err := s.root.Stat(or(clean(name), ".")); err == nil && i.IsDir() {
			dst = path.Join(name, path.Base(p[2]))
		}
		u, err := s.create(dst, peer, nil)
		if err != nil {
			return fail(err)
		}
		ch.Write([]byte{0})
		if _, err := io.CopyN(u, r, size); err != nil {
			return u.finish(err)
		}
		if err := u.finish(ack()); err != nil {
			fmt.Fprintf(ch, "\x01scp: %s\n", plain(err))
			return err
		}
		ch.Write([]byte{0})
	}
}

type sftpHandler struct {
	s    *Server
	peer string
	sent *uploads
}

type countingReader struct { // read by several goroutines
	*os.File
	h    *sftpHandler
	name string
	mu   sync.Mutex
	n    int64
}

func (c *countingReader) ReadAt(b []byte, at int64) (int, error) {
	n, err := c.File.ReadAt(b, at)
	if n > 0 {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.n = max(c.n, at+int64(n))
	}
	return n, err
}
func (c *countingReader) Close() error {
	c.h.s.event(c.h.peer, "sent", c.name, c.n, nil)
	return c.File.Close()
}

func (h *sftpHandler) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	f, err := h.s.open(r.Filepath)
	if err != nil {
		h.s.event(h.peer, "denied", r.Filepath, 0, err)
		return nil, err
	}
	return &countingReader{File: f, h: h, name: r.Filepath}, nil
}

type sftpUpload struct {
	*upload
	err error
}

func (u *sftpUpload) Close() error            { return u.finish(u.err) }
func (u *sftpUpload) TransferError(err error) { u.err = err }

func (h *sftpHandler) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	if r.Pflags().Append {
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	u, err := h.s.create(r.Filepath, h.peer, h.sent)
	if err != nil {
		h.s.event(h.peer, "denied", r.Filepath, 0, err)
		if errors.Is(err, errReadOnly) {
			err = sftp.ErrSSHFxPermissionDenied
		}
		return nil, err
	}
	return &sftpUpload{upload: u}, nil
}

func (h *sftpHandler) Filecmd(r *sftp.Request) error {
	fs := &rootFs{s: h.s, peer: h.peer, sent: h.sent}
	switch r.Method {
	case "Rename", "PosixRename":
		return fs.Rename(r.Filepath, r.Target)
	case "Remove", "Rmdir":
		return fs.Remove(r.Filepath)
	case "Mkdir":
		return fs.Mkdir(r.Filepath, 0)
	case "Setstat":
		return nil // times and permissions of an upload still in progress
	}
	return sftp.ErrSSHFxOpUnsupported
}

type infos []os.FileInfo

func (l infos) ListAt(out []os.FileInfo, at int64) (int, error) {
	if at >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[at:])
	if n < len(out) {
		return n, io.EOF
	}
	return n, nil
}

func (h *sftpHandler) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	if r.Method != "List" {
		if r.Method == "Readlink" {
			return nil, sftp.ErrSSHFxOpUnsupported
		}
		i, err := h.s.root.Stat(or(clean(r.Filepath), "."))
		if err != nil {
			return nil, plain(err)
		}
		return infos{i}, nil
	}
	f, err := h.s.open(r.Filepath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	list, err := f.Readdir(-1)
	return infos(list), plainOrNil(err)
}
