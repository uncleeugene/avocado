// Package telnet is avocado's telnet server: it negotiates what a BBS
// needs (the server echoes, character at a time, 8-bit, the window size,
// the terminal type) and hands each caller on as a term.Term.
package telnet

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"

	"github.com/uncleeugene/avocado/term"
)

// Telnet commands and options (RFC 854, 857, 858, 1073, 1091, 856).
const (
	se   = 240
	sb   = 250
	will = 251
	wont = 252
	do   = 253
	dont = 254
	iac  = 255

	optBinary = 0
	optEcho   = 1
	optSGA    = 3
	optTType  = 24
	optNAWS   = 31

	ttypeIs   = 0
	ttypeSend = 1
)

// Options are how Serve takes callers.
type Options struct {
	// ProxyProtocol reads a PROXY header (v1 or v2) on connections from
	// Trusted, and takes the caller's address from it.
	ProxyProtocol bool
	Trusted       []*net.IPNet
	// Logf logs what goes wrong with a connection; nil: nothing.
	Logf func(string, ...any)
}

// Serve accepts callers on ln until ctx ends, and runs handle for each in
// its own goroutine.
func Serve(ctx context.Context, ln net.Listener, o Options, handle func(*term.Term)) error {
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		go func() {
			if o.ProxyProtocol && trusted(c, o.Trusted) {
				from := c.RemoteAddr()
				pc, err := readProxyHeader(c)
				if err != nil {
					if o.Logf != nil {
						o.Logf("telnet from %s: %v", from, err)
					}
					c.Close()
					return
				}
				c = pc
			}
			t := Open(c)
			defer t.Close()
			handle(t)
		}()
	}
}

// Open starts the telnet protocol on a connection and returns the
// caller's terminal.
func Open(c net.Conn) *term.Term {
	tc := &conn{Conn: c, ready: make(chan struct{})}
	remote := c.RemoteAddr().String()
	if host, _, err := net.SplitHostPort(remote); err == nil {
		remote = host
	}
	t := term.New(tc, "telnet", remote)
	tc.t = t
	close(tc.ready)
	tc.send(iac, will, optEcho, iac, will, optSGA, iac, do, optSGA,
		iac, will, optBinary, iac, do, optBinary, iac, do, optNAWS, iac, do, optTType)
	return t
}

// conn removes the telnet protocol from what comes in, and escapes IAC in
// what goes out.
type conn struct {
	net.Conn
	t     *term.Term
	ready chan struct{} // closed once t is set
	wmu   sync.Mutex

	state  int // of the parser, below
	cmd    byte
	sbData []byte
	asked  bool // TTYPE SEND sent
}

const (
	stData = iota
	stIAC
	stCmd // after WILL/WONT/DO/DONT: the option
	stSB
	stSBIAC
)

func (c *conn) send(b ...byte) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.Conn.Write(b)
}

// Write sends data, doubling IAC.
func (c *conn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if !containsIAC(p) {
		return c.Conn.Write(p)
	}
	out := make([]byte, 0, len(p)+8)
	for _, b := range p {
		out = append(out, b)
		if b == iac {
			out = append(out, iac)
		}
	}
	if _, err := c.Conn.Write(out); err != nil {
		return 0, err
	}
	return len(p), nil
}

func containsIAC(p []byte) bool {
	for _, b := range p {
		if b == iac {
			return true
		}
	}
	return false
}

// Read returns what the caller typed, after the protocol.
func (c *conn) Read(p []byte) (int, error) {
	for {
		buf := make([]byte, len(p))
		n, err := c.Conn.Read(buf)
		out := p[:0]
		for _, b := range buf[:n] {
			if d, ok := c.parse(b); ok {
				out = append(out, d)
			}
		}
		if len(out) > 0 || err != nil {
			return len(out), err
		}
	}
}

// parse takes one byte: ok when it is data.
func (c *conn) parse(b byte) (byte, bool) {
	switch c.state {
	case stData:
		if b == iac {
			c.state = stIAC
			return 0, false
		}
		return b, true
	case stIAC:
		switch b {
		case iac:
			c.state = stData
			return iac, true
		case will, wont, do, dont:
			c.cmd, c.state = b, stCmd
		case sb:
			c.state, c.sbData = stSB, c.sbData[:0]
		default: // NOP, GA, AYT, ...: nothing to do
			c.state = stData
		}
	case stCmd:
		c.state = stData
		c.option(c.cmd, b)
	case stSB:
		if b == iac {
			c.state = stSBIAC
		} else if len(c.sbData) < 256 {
			c.sbData = append(c.sbData, b)
		}
	case stSBIAC:
		switch b {
		case se:
			c.state = stData
			c.subnegotiation(c.sbData)
		case iac:
			c.state = stSB
			if len(c.sbData) < 256 {
				c.sbData = append(c.sbData, iac)
			}
		default:
			c.state = stData
		}
	}
	return 0, false
}

// option answers WILL/WONT/DO/DONT. What we asked for at the start needs
// no answer; anything else is refused, once, so no loop starts.
func (c *conn) option(cmd, opt byte) {
	switch cmd {
	case do:
		switch opt {
		case optEcho, optSGA, optBinary:
		default:
			c.send(iac, wont, opt)
		}
	case will:
		switch opt {
		case optTType:
			if !c.asked {
				c.asked = true
				c.send(iac, sb, optTType, ttypeSend, iac, se)
			}
		case optNAWS, optSGA, optBinary:
		default:
			c.send(iac, dont, opt)
		}
	}
}

func (c *conn) subnegotiation(d []byte) {
	if len(d) == 0 {
		return
	}
	<-c.ready
	switch d[0] {
	case optNAWS:
		if len(d) >= 5 {
			c.t.SetSize(int(d[1])<<8|int(d[2]), int(d[3])<<8|int(d[4]))
		}
	case optTType:
		if len(d) >= 2 && d[1] == ttypeIs {
			c.t.SetType(strings.ToUpper(string(d[2:])))
		}
	}
}
