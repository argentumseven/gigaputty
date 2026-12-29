package serve

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"path"
	"time"
)

type counter struct {
	pace steady
	http.ResponseWriter
	n      int64
	status int
}

func (c *counter) WriteHeader(code int) { c.status = code; c.ResponseWriter.WriteHeader(code) }
func (c *counter) Write(b []byte) (int, error) {
	c.pace.write()
	n, err := c.ResponseWriter.Write(b)
	c.n += int64(n)
	return n, err
}

func (s *Server) http(addr string) error {
	var cfg *tls.Config
	var err error
	if s.Kind == HTTPS {
		cfg, err = s.httpsConfig()
		if err != nil {
			return err
		}
	}
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	listening := l.Addr().String()
	l = s.limit(l)
	if cfg != nil {
		l = tls.NewListener(l, cfg)
	}
	s.Listening = listening
	files := http.FileServerFS(s.root.FS())
	srv := &http.Server{ReadHeaderTimeout: 20 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pace := steady{http.NewResponseController(w)}
		pace.write()
		u, p, given := r.BasicAuth()
		denied := errWrong
		if given || s.User == "" { // programs ask without a password first
			denied = s.login(r.RemoteAddr, u, p)
			pace.write()
		}
		if denied != nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="Files"`)
			http.Error(w, "a user name and password are needed", http.StatusUnauthorized)
			if given {
				s.event(r.RemoteAddr, "denied", r.URL.Path, 0, denied)
			}
			return
		}
		// A page in the folder must not run in a browser as if it were ours.
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			c := &counter{ResponseWriter: w, status: 200, pace: pace}
			files.ServeHTTP(c, r)
			if c.status >= 400 {
				s.event(r.RemoteAddr, "denied", r.URL.Path, 0, errors.New(http.StatusText(c.status)))
			} else if r.Method == http.MethodGet && path.Base(r.URL.Path) != "/" && r.URL.Path[len(r.URL.Path)-1] != '/' && c.status < 300 {
				s.event(r.RemoteAddr, "sent", r.URL.Path, c.n, nil)
			}
		case http.MethodPut:
			// Browsers of other sites must not be able to write here.
			if r.Header.Get("Origin") != "" {
				http.Error(w, "not from a web page", http.StatusForbidden)
				return
			}
			u, err := s.create(r.URL.Path, r.RemoteAddr, nil)
			if err == nil {
				_, err = io.Copy(u, body{r.Body, pace})
				err = u.finish(err)
				pace.write()
			}
			switch {
			case errors.Is(err, errReadOnly):
				s.event(r.RemoteAddr, "denied", r.URL.Path, 0, err)
				http.Error(w, err.Error(), http.StatusForbidden)
			case errors.Is(err, errTooMuch) || errors.Is(err, errSpace):
				http.Error(w, err.Error(), http.StatusInsufficientStorage)
			case err != nil:
				http.Error(w, plain(err).Error(), http.StatusInternalServerError)
			default:
				w.WriteHeader(http.StatusCreated)
			}
		default:
			http.Error(w, "GET or PUT", http.StatusMethodNotAllowed)
		}
	})}
	go srv.Serve(l)
	s.stop = func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if srv.Shutdown(ctx) != nil {
			srv.Close()
		}
	}
	return nil
}

// body is what a client sends.
type body struct {
	io.Reader
	pace steady
}

func (b body) Read(p []byte) (int, error) {
	b.pace.read()
	return b.Reader.Read(p)
}
