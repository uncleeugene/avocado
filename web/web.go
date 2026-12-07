// Package web serves the browser terminal: one page that draws a terminal,
// and a WebSocket that carries the same bytes telnet would.
package web

import (
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/uncleeugene/avocado/term"
)

//go:embed static
var static embed.FS

// Options are the web server's settings.
type Options struct {
	// Origins are other origins the page may be served from (a reverse
	// proxy's name); the request's own host is always allowed.
	Origins []string
	// TrustedProxies are the networks whose X-Forwarded-For is believed:
	// the caller's address comes from it when the connection is from one.
	TrustedProxies []*net.IPNet
	// Handle runs a session.
	Handle func(*term.Term)
	// Downloads serves /dl/: the files callers chose to download.
	Downloads http.Handler
}

// Handler is the web server.
func Handler(o Options) http.Handler {
	files, _ := fs.Sub(static, "static")
	mux := http.NewServeMux()
	fileServer := http.FileServer(http.FS(files))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFileFS(w, r, files, "index.html")
			return
		}
		fileServer.ServeHTTP(w, r)
	})
	up := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 16384,
		CheckOrigin:     func(r *http.Request) bool { return originOK(r, o.Origins) },
	}
	if o.Downloads != nil {
		mux.Handle("/dl/", o.Downloads)
	}
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		ws, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		c := newConn(ws)
		t := term.New(c, "web", remoteAddr(r, o.TrustedProxies))
		c.setTerm(t)
		defer t.Close()
		o.Handle(t)
	})
	return headers(mux)
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// originOK lets the page's own origin (and configured ones) open the
// WebSocket, so other sites cannot.
func originOK(r *http.Request, extra []string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // not a browser
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	for _, o := range extra {
		if strings.EqualFold(strings.TrimRight(o, "/"), origin) {
			return true
		}
	}
	return false
}

// remoteAddr is the caller's address: from X-Forwarded-For when the
// connection comes from a trusted proxy.
func remoteAddr(r *http.Request, trusted []*net.IPNet) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return host
	}
	for _, n := range trusted {
		if n.Contains(ip) {
			if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
				parts := strings.Split(xff, ",")
				if a := strings.TrimSpace(parts[len(parts)-1]); net.ParseIP(a) != nil {
					return a
				}
			}
			if a := strings.TrimSpace(r.Header.Get("X-Real-IP")); net.ParseIP(a) != nil {
				return a
			}
			break
		}
	}
	return host
}

// conn is a WebSocket as a term.Conn: binary messages carry the bytes;
// text messages are the page's control messages (the terminal's size).
type conn struct {
	ws    *websocket.Conn
	wmu   sync.Mutex
	t     *term.Term
	ready chan struct{}
	cur   io.Reader
	done  chan struct{}
	once  sync.Once
}

func newConn(ws *websocket.Conn) *conn {
	ws.SetReadLimit(16384)
	c := &conn{ws: ws, ready: make(chan struct{}), done: make(chan struct{})}
	ws.SetPongHandler(func(string) error { ws.SetReadDeadline(time.Now().Add(90 * time.Second)); return nil })
	ws.SetReadDeadline(time.Now().Add(90 * time.Second))
	go c.ping()
	return c
}

func (c *conn) setTerm(t *term.Term) {
	c.t = t
	close(c.ready)
}

func (c *conn) ping() {
	tk := time.NewTicker(30 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-tk.C:
			c.wmu.Lock()
			err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(10*time.Second))
			c.wmu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// control is a message from the page.
type control struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

func (c *conn) Read(p []byte) (int, error) {
	for {
		if c.cur != nil {
			n, err := c.cur.Read(p)
			if errors.Is(err, io.EOF) {
				c.cur = nil
				if n > 0 {
					return n, nil
				}
				continue
			}
			return n, err
		}
		kind, r, err := c.ws.NextReader()
		if err != nil {
			var ce *websocket.CloseError
			if errors.As(err, &ce) {
				return 0, io.EOF
			}
			return 0, err
		}
		c.ws.SetReadDeadline(time.Now().Add(90 * time.Second))
		if kind == websocket.TextMessage {
			var m control
			if json.NewDecoder(io.LimitReader(r, 1024)).Decode(&m) == nil && m.Cols > 0 {
				<-c.ready
				c.t.SetSize(m.Cols, m.Rows)
			}
			continue
		}
		c.cur = r
	}
}

func (c *conn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(30 * time.Second))
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Control sends the page a message, as a text message beside the screen's
// binary ones.
func (c *conn) Control(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.ws.SetWriteDeadline(time.Now().Add(30 * time.Second))
	return c.ws.WriteMessage(websocket.TextMessage, b)
}

func (c *conn) Close() error {
	c.once.Do(func() { close(c.done) })
	c.wmu.Lock()
	c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	c.wmu.Unlock()
	return c.ws.Close()
}
