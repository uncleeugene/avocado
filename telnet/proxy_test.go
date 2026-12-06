package telnet

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/term"
)

func v2Header(ip net.IP, port int) []byte {
	h := append([]byte(nil), v2Sig...)
	h = append(h, 0x21, 0x21) // version 2, PROXY; TCP over IPv6
	h = binary.BigEndian.AppendUint16(h, 36+3)
	h = append(h, ip.To16()...)
	h = append(h, net.ParseIP("2001:db8::1").To16()...)
	h = binary.BigEndian.AppendUint16(h, uint16(port))
	h = binary.BigEndian.AppendUint16(h, 2323)
	return append(h, 0x04, 0, 0) // a TLV, skipped
}

// Callers through a trusted proxy are known by the address its header
// names; others, and those who send no header, by their own.
func TestProxyProtocol(t *testing.T) {
	headerWait = 100 * time.Millisecond
	_, local, _ := net.ParseCIDR("127.0.0.0/8")
	serve := func(o Options) (addr string, remotes chan string) {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		remotes = make(chan string, 1)
		go Serve(ctx, ln, o, func(tm *term.Term) {
			// The bytes after the header are the caller's keys.
			k, err := tm.ReadKey(time.Now().Add(2 * time.Second))
			if err != nil || k.Rune != 'x' {
				remotes <- "no key"
				return
			}
			remotes <- tm.Remote
		})
		return ln.Addr().String(), remotes
	}
	on := Options{ProxyProtocol: true, Trusted: []*net.IPNet{local}}
	for _, c := range []struct {
		name string
		o    Options
		send []byte
		want string
	}{
		{"v1", on, []byte("PROXY TCP4 203.0.113.5 192.0.2.1 40000 2323\r\nx"), "203.0.113.5"},
		{"v2", on, append(v2Header(net.ParseIP("2001:db8::77"), 40000), 'x'), "2001:db8::77"},
		{"v1 unknown", on, []byte("PROXY UNKNOWN\r\nx"), "127.0.0.1"},
		{"no header", on, nil, "127.0.0.1"},
		{"not a header", on, []byte("x"), "127.0.0.1"},
		{"untrusted", Options{ProxyProtocol: true}, nil, "127.0.0.1"},
		{"off", Options{Trusted: []*net.IPNet{local}}, nil, "127.0.0.1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			addr, remotes := serve(c.o)
			conn, err := net.Dial("tcp", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			go io.Copy(io.Discard, conn)
			if c.send != nil {
				conn.Write(c.send)
			} else {
				time.Sleep(200 * time.Millisecond) // past headerWait
				conn.Write([]byte("x"))
			}
			select {
			case got := <-remotes:
				if got != c.want {
					t.Errorf("caller %q, want %q", got, c.want)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("no caller")
			}
		})
	}
	// A header that starts but is wrong ends the connection.
	logged := make(chan string, 1)
	o := on
	o.Logf = func(f string, a ...any) { logged <- f }
	addr, remotes := serve(o)
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write([]byte("PROXY TCP4 nonsense\r\n"))
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.ReadAll(conn); err != nil {
		t.Errorf("not closed: %v", err)
	}
	select {
	case <-logged:
	case r := <-remotes:
		t.Errorf("served %q", r)
	case <-time.After(time.Second):
		t.Error("not logged")
	}
}
