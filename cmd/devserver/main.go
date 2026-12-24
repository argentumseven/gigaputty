// Old equipment has RSA keys shorter than 1024 bits.
//go:debug rsa1024min=0

// Command devserver runs the application without a window: the user interface
// is opened in a browser instead. It exists for development and the tests and
// is not part of a release.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	gigaputty "github.com/argentumseven/gigaputty"
	"github.com/argentumseven/gigaputty/internal/app"
	"github.com/argentumseven/gigaputty/internal/rpc"
	"github.com/argentumseven/gigaputty/internal/store"
)

// browser replaces the desktop window. File dialogs are asked in the page.
type browser struct {
	mu    sync.Mutex
	conns map[*websocket.Conn]chan []byte
	asks  map[string]chan json.RawMessage
}

func (b *browser) Emit(event string, data any) {
	msg, err := json.Marshal(map[string]any{"event": event, "data": data})
	if err != nil {
		log.Print(err)
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for c, ch := range b.conns {
		select {
		case ch <- msg:
		default: // hopelessly behind
			delete(b.conns, c)
			close(ch)
		}
	}
}

func (b *browser) dialog(kind, title, name string) ([]string, error) {
	id, ch := store.NewID(), make(chan json.RawMessage, 1)
	b.mu.Lock()
	b.asks[id] = ch
	b.mu.Unlock()
	b.Emit("dialog", map[string]string{"id": id, "kind": kind, "title": title, "name": name})
	select {
	case raw := <-ch:
		var out []string
		return out, json.Unmarshal(raw, &out)
	case <-time.After(5 * time.Minute):
		return nil, errors.New("no answer")
	}
}

func (b *browser) one(kind, title, name string) (string, error) {
	l, err := b.dialog(kind, title, name)
	if err != nil || len(l) == 0 {
		return "", err
	}
	return l[0], nil
}

func (b *browser) OpenFiles(title string, multiple bool) ([]string, error) {
	return b.dialog("open", title, "")
}
func (b *browser) OpenDir(title string) (string, error)        { return b.one("dir", title, "") }
func (b *browser) SaveFile(title, name string) (string, error) { return b.one("save", title, name) }
func (b *browser) OpenURL(url string)                          { b.Emit("url", url) }
func (b *browser) Clipboard() (string, error)                  { return b.one("clipboard", "", "") }

func main() {
	addr := flag.String("addr", "127.0.0.1:0", "address, loopback only")
	dir := flag.String("dir", "", "configuration directory")
	token := flag.String("token", "", "access token, random when empty")
	flag.Parse()
	if *dir == "" {
		d, err := os.MkdirTemp("", "gigaputty-dev")
		if err != nil {
			log.Fatal(err)
		}
		*dir = d
	}
	if *token == "" {
		b := make([]byte, 16)
		rand.Read(b)
		*token = hex.EncodeToString(b)
	}
	b := &browser{conns: map[*websocket.Conn]chan []byte{}, asks: map[string]chan json.RawMessage{}}
	a, err := app.New(b, app.Options{Dir: *dir})
	if err != nil {
		log.Fatal(err)
	}
	l, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	if !l.Addr().(*net.TCPAddr).IP.IsLoopback() {
		log.Fatal("the development server only listens on this computer")
	}
	files, err := fs.Sub(gigaputty.Assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	ok := func(r *http.Request) bool {
		t := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if t == "" {
			t = r.URL.Query().Get("token")
		}
		return subtle.ConstantTimeCompare([]byte(t), []byte(*token)) == 1
	}
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServerFS(files))
	mux.HandleFunc("POST /rpc", func(w http.ResponseWriter, r *http.Request) {
		if !ok(r) {
			http.Error(w, "wrong token", http.StatusUnauthorized)
			return
		}
		var req struct {
			Method string            `json:"method"`
			Args   []json.RawMessage `json:"args"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if req.Method == "dialog" {
			var id string
			json.Unmarshal(req.Args[0], &id)
			b.mu.Lock()
			ch := b.asks[id]
			delete(b.asks, id)
			b.mu.Unlock()
			if ch != nil {
				ch <- req.Args[1]
			}
			w.Write([]byte("{}"))
			return
		}
		res, err := rpc.Call(a, req.Method, req.Args)
		out := map[string]any{"result": res}
		if err != nil {
			out["error"] = err.Error()
		}
		json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) {
		if !ok(r) {
			http.Error(w, "wrong token", http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		ch := make(chan []byte, 4096)
		b.mu.Lock()
		b.conns[c] = ch
		b.mu.Unlock()
		ctx := c.CloseRead(r.Context())
		defer func() {
			b.mu.Lock()
			delete(b.conns, c)
			b.mu.Unlock()
			c.CloseNow()
		}()
		for {
			select {
			case msg, open := <-ch:
				if !open {
					return
				}
				wctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				err := c.Write(wctx, websocket.MessageText, msg)
				cancel()
				if err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	})
	fmt.Printf("http://%s/#token=%s\n", l.Addr(), *token)
	log.Fatal(http.Serve(l, mux))
}
