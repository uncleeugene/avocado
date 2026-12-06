package web

import (
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/uncleeugene/avocado/term"
)

func TestOriginAndProxy(t *testing.T) {
	r := httptest.NewRequest("GET", "http://bbs.example.org/ws", nil)
	r.Host = "bbs.example.org"
	for origin, ok := range map[string]bool{"": true, "http://bbs.example.org": true, "https://evil.example": false, "https://proxy.example": true} {
		r.Header.Set("Origin", origin)
		if originOK(r, []string{"https://proxy.example/"}) != ok {
			t.Errorf("origin %q", origin)
		}
	}
	_, lo, _ := net.ParseCIDR("127.0.0.0/8")
	r.RemoteAddr = "127.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 198.51.100.4")
	if got := remoteAddr(r, []*net.IPNet{lo}); got != "198.51.100.4" {
		t.Errorf("behind the proxy: %s", got)
	}
	r.RemoteAddr = "192.0.2.1:5555"
	if got := remoteAddr(r, []*net.IPNet{lo}); got != "192.0.2.1" {
		t.Errorf("not a proxy: %s", got)
	}
}

func TestWebSocketCall(t *testing.T) {
	got := make(chan string, 4)
	h := Handler(Options{Handle: func(tm *term.Term) {
		<-tm.Sized()
		c, r := tm.Size()
		tm.Print("hello ж")
		k, err := tm.ReadKey(time.Now().Add(2 * time.Second))
		if err != nil {
			got <- err.Error()
			return
		}
		got <- string(k.Rune) + " " + tm.Remote + " " + strings.Repeat("x", c/40) + strings.Repeat("y", r/25)
	}})
	srv := httptest.NewServer(h)
	defer srv.Close()
	ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", http.Header{"Origin": {srv.URL}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.WriteMessage(websocket.TextMessage, []byte(`{"cols":80,"rows":25}`))
	_, msg, err := ws.ReadMessage()
	if err != nil || string(msg) != "hello ж" {
		t.Fatalf("%q %v", msg, err)
	}
	ws.WriteMessage(websocket.BinaryMessage, []byte("ж"))
	if s := <-got; s != "ж 127.0.0.1 xxy" {
		t.Errorf("%q", s)
	}
	// Another site may not open it.
	if _, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", http.Header{"Origin": {"https://evil.example"}}); err == nil {
		t.Error("a foreign origin was let in")
	}
	// The page is served with its policy.
	res, err := http.Get(srv.URL + "/")
	if err != nil || res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Security-Policy"), "script-src 'self'") {
		t.Errorf("page: %v %v", res, err)
	}
	res, _ = http.Get(srv.URL + "/fonts/vga8x16.json")
	if res.StatusCode != 200 {
		t.Errorf("font: %d", res.StatusCode)
	}
}
