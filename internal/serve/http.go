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
	http.ResponseWriter
	n      int64
	status int
}

func (c *counter) WriteHeader(code int) { c.status = code; c.ResponseWriter.WriteHeader(code) }
func (c *counter) Write(b []byte) (int, error) {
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
	if cfg != nil {
		l = tls.NewListener(l, cfg)
	}
	s.Listening = l.Addr().String()
	files := http.FileServerFS(s.root.FS())
	srv := &http.Server{ReadHeaderTimeout: 20 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); !s.allowed(u, p) {
			w.Header().Set("WWW-Authenticate", `Basic realm="Files"`)
			http.Error(w, "a user name and password are needed", http.StatusUnauthorized)
			if u != "" {
				s.event(r.RemoteAddr, "denied", r.URL.Path, 0, errors.New("wrong password"))
			}
			return
		}
		// A page in the folder must not run in a browser as if it were ours.
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
			c := &counter{ResponseWriter: w, status: 200}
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
			u, err := s.create(r.URL.Path, r.RemoteAddr)
			if err == nil {
				_, err = io.Copy(u, r.Body)
				err = u.finish(err)
			}
			switch {
			case errors.Is(err, errReadOnly):
				s.event(r.RemoteAddr, "denied", r.URL.Path, 0, err)
				http.Error(w, err.Error(), http.StatusForbidden)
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
