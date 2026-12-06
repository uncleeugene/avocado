package telnet

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// The PROXY protocol (HAProxy's, versions 1 and 2), as nginx's stream
// module (proxy_protocol on) and HAProxy send it: a header before the
// connection's own bytes that names the caller.

var (
	v2Sig = []byte("\r\n\r\n\x00\r\nQUIT\n")
	// headerWait is how long a trusted proxy has to start its header; a
	// connection that says nothing by then is a caller of its own (the
	// sysop on this machine), whom avocado greets first.
	headerWait = time.Second
	// headerTime is how long the whole header may take.
	headerTime = 5 * time.Second
)

// proxied is a connection whose caller is the one its PROXY header names.
type proxied struct {
	net.Conn
	r      *bufio.Reader
	remote net.Addr
}

func (p *proxied) Read(b []byte) (int, error) { return p.r.Read(b) }
func (p *proxied) RemoteAddr() net.Addr       { return p.remote }

// readProxyHeader reads a PROXY header from c, if one comes, and returns
// the connection with the caller's address. A connection that does not
// start with one within headerWait is returned as it is, with nothing it
// sent lost. A header that starts but is not right is an error.
func readProxyHeader(c net.Conn) (net.Conn, error) {
	br := bufio.NewReaderSize(c, 256)
	p := &proxied{Conn: c, r: br, remote: c.RemoteAddr()}
	c.SetReadDeadline(time.Now().Add(headerWait))
	first, err := br.Peek(1)
	if err != nil {
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			c.SetReadDeadline(time.Time{})
			return p, nil
		}
		return nil, err
	}
	c.SetReadDeadline(time.Now().Add(headerTime))
	defer c.SetReadDeadline(time.Time{})
	switch first[0] {
	case 'P':
		if b, err := br.Peek(6); err != nil || string(b) != "PROXY " {
			return p, nil // not a header: the caller's own bytes
		}
		return p, p.readV1()
	case '\r':
		if b, err := br.Peek(len(v2Sig)); err != nil || !bytes.Equal(b, v2Sig) {
			return p, nil
		}
		return p, p.readV2()
	}
	return p, nil
}

// readV1 reads "PROXY TCP4 src dst sport dport\r\n" (at most 107 bytes).
func (p *proxied) readV1() error {
	var line []byte
	for len(line) < 107 {
		b, err := p.r.ReadByte()
		if err != nil {
			return fmt.Errorf("PROXY header: %w", err)
		}
		line = append(line, b)
		if b == '\n' {
			break
		}
	}
	text, ok := strings.CutSuffix(string(line), "\r\n")
	if !ok {
		return errors.New("PROXY header: no end of line")
	}
	f := strings.Fields(text)
	if len(f) >= 2 && f[1] == "UNKNOWN" {
		return nil // the proxy's own connection, e.g. a health check
	}
	if len(f) != 6 || (f[1] != "TCP4" && f[1] != "TCP6") {
		return fmt.Errorf("PROXY header: %q", text)
	}
	ip := net.ParseIP(f[2])
	port, err := strconv.Atoi(f[4])
	if ip == nil || err != nil || port < 0 || port > 65535 || (f[1] == "TCP4") != (ip.To4() != nil) {
		return fmt.Errorf("PROXY header: %q", text)
	}
	p.remote = &net.TCPAddr{IP: ip, Port: port}
	return nil
}

// readV2 reads the binary header: the signature, version and command,
// family, length, then the addresses (and TLVs, skipped).
func (p *proxied) readV2() error {
	var h [16]byte
	if _, err := io.ReadFull(p.r, h[:]); err != nil {
		return fmt.Errorf("PROXY v2 header: %w", err)
	}
	if h[12]>>4 != 2 {
		return fmt.Errorf("PROXY v2 header: version %d", h[12]>>4)
	}
	n := int(binary.BigEndian.Uint16(h[14:16]))
	if n > 512 {
		return fmt.Errorf("PROXY v2 header: %d bytes of addresses", n)
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(p.r, body); err != nil {
		return fmt.Errorf("PROXY v2 header: %w", err)
	}
	switch h[12] & 0x0f {
	case 0: // LOCAL: the proxy's own connection
		return nil
	case 1: // PROXY
	default:
		return fmt.Errorf("PROXY v2 header: command %d", h[12]&0x0f)
	}
	switch h[13] {
	case 0x11: // TCP over IPv4
		if n < 12 {
			return errors.New("PROXY v2 header: short IPv4 addresses")
		}
		p.remote = &net.TCPAddr{IP: net.IP(append([]byte(nil), body[0:4]...)), Port: int(binary.BigEndian.Uint16(body[8:10]))}
	case 0x21: // TCP over IPv6
		if n < 36 {
			return errors.New("PROXY v2 header: short IPv6 addresses")
		}
		p.remote = &net.TCPAddr{IP: net.IP(append([]byte(nil), body[0:16]...)), Port: int(binary.BigEndian.Uint16(body[32:34]))}
	}
	// Other families (UNSPEC, UDP, Unix sockets): the proxy's address.
	return nil
}

// trusted reports whether a connection comes from one of nets.
func trusted(c net.Conn, nets []*net.IPNet) bool {
	host, _, err := net.SplitHostPort(c.RemoteAddr().String())
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}
