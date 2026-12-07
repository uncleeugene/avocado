// Package zmtest is a ZModem receiver for avocado's tests, written from
// the protocol's description apart from the sender in package zmodem.
package zmtest

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"strconv"
	"strings"
	"sync"
	"time"
)

// TB is what the receiver reports to (a *testing.T).
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Error(args ...any)
}

// Port is the receiver's end of the line.
type Port interface {
	Read(p []byte, timeout time.Duration) (int, error)
	Write(p []byte) error
}

// ErrTimeout is Pipe's error when nothing came in time.
var ErrTimeout = errors.New("timeout")

// The protocol's numbers, as the description gives them.
const (
	zrqinit = 0
	zrinit  = 1
	zack    = 3
	zfile   = 4
	zskip   = 5
	zfin    = 8
	zrpos   = 9
	zdata   = 10
	zeof    = 11
	zcrce   = 'h'
	zcrcq   = 'j'
	zcrcw   = 'k'
	canFDX  = 0x01
	canOVIO = 0x02
	canFC32 = 0x20
)

func (r *Receiver) failf(format string, args ...any) { panic(fmt.Sprintf(format, args...)) }
func (r *Receiver) fail(args ...any)                 { panic(fmt.Sprint(args...)) }

// Pipe is one end of an in-memory line.
type Pipe struct {
	in   chan []byte
	out  chan []byte
	left []byte
	// drop, when set, may change bytes as they go out (line noise).
	mu   sync.Mutex
	hook func([]byte) []byte
}

func Pipes() (*Pipe, *Pipe) {
	a, b := make(chan []byte, 1024), make(chan []byte, 1024)
	return &Pipe{in: a, out: b}, &Pipe{in: b, out: a}
}

func (p *Pipe) Read(b []byte, timeout time.Duration) (int, error) {
	if len(p.left) == 0 {
		select {
		case p.left = <-p.in:
		default:
			if timeout <= 0 {
				return 0, ErrTimeout
			}
			select {
			case p.left = <-p.in:
			case <-time.After(timeout):
				return 0, ErrTimeout
			}
		}
	}
	n := copy(b, p.left)
	p.left = p.left[n:]
	return n, nil
}

func (p *Pipe) Write(b []byte) error {
	c := append([]byte(nil), b...)
	p.mu.Lock()
	if p.hook != nil {
		c = p.hook(c)
	}
	p.mu.Unlock()
	p.out <- c
	return nil
}

// Receiver is a ZModem receiver for the tests, written from the protocol
// description apart from the sender's code: it checks every CRC, keeps
// what it gets, and can resume, skip, cancel or ask for data again.
type Receiver struct {
	T    TB
	P    Port
	in   []byte
	FC32 bool // offer 32-bit CRCs
	// stream: full duplex, overlapped I/O, no buffer limit.
	Stream bool
	// ResumeAt answers ZFILE with ZRPOS there; Skip answers ZSKIP.
	ResumeAt int64
	Skip     bool
	// RewindAt, once the data passes it, asks for it again from RewindTo
	// (as after a bad CRC).
	RewindAt, RewindTo int64
	Rewound            bool
	// CancelAt cancels once the data passes it.
	CancelAt int64

	Name    string
	Info    string
	Data    []byte
	Headers []string // the types the sender sent, in order
	SawOO   bool
}

func (r *Receiver) byte() byte {
	r.T.Helper()
	for len(r.in) == 0 {
		buf := make([]byte, 4096)
		n, err := r.P.Read(buf, 5*time.Second)
		if err != nil {
			panic(fmt.Sprintf("receiver: %v", err))
		}
		r.in = buf[:n]
	}
	b := r.in[0]
	r.in = r.in[1:]
	return b
}

// unescaped reads a byte of binary data: ok false at a subpacket end.
func (r *Receiver) unescaped() (b byte, end byte) {
	for {
		c := r.byte()
		if c == 0x11 || c == 0x13 || c == 0x91 || c == 0x93 {
			continue
		}
		if c != 0x18 {
			// Raw bytes the sender must always escape.
			switch c {
			case 0x10, 0x90, 0x0d, 0x8d, 0x7f, 0xff:
				r.T.Errorf("unescaped %#x on the line", c)
			}
			return c, 0
		}
		c = r.byte()
		switch {
		case c >= 'h' && c <= 'k':
			return 0, c
		case c == 'l':
			return 0x7f, 0
		case c == 'm':
			return 0xff, 0
		case c&0x60 == 0x40:
			return c ^ 0x40, 0
		}
		r.failf("bad ZDLE sequence %#x", c)
	}
}

func crc16t(data []byte) uint16 {
	var crc uint16
	for _, b := range data {
		for i := 0; i < 8; i++ {
			bit := (b>>(7-i))&1 == 1
			top := crc&0x8000 != 0
			crc <<= 1
			if bit != top {
				crc ^= 0x1021
			}
		}
	}
	return crc
}

// header reads the sender's next header.
func (r *Receiver) header() (typ byte, d [4]byte) {
	for {
		for r.byte() != '*' {
		}
		c := r.byte()
		for c == '*' {
			c = r.byte()
		}
		if c != 0x18 {
			continue
		}
		kind := r.byte()
		var raw []byte
		switch kind {
		case 'B':
			digits := make([]byte, 14)
			for i := range digits {
				digits[i] = r.byte()
			}
			raw = make([]byte, 7)
			if _, err := hex.Decode(raw, digits); err != nil {
				r.failf("hex header %q", digits)
			}
			if crc16t(raw[:5]) != uint16(raw[5])<<8|uint16(raw[6]) {
				r.fail("hex header CRC")
			}
		case 'A', 'C':
			n := 7
			if kind == 'C' {
				n = 9
			}
			for len(raw) < n {
				b, end := r.unescaped()
				if end != 0 {
					r.fail("end in a header")
				}
				raw = append(raw, b)
			}
			if kind == 'C' {
				if crc32.ChecksumIEEE(raw[:5]) != uint32(raw[5])|uint32(raw[6])<<8|uint32(raw[7])<<16|uint32(raw[8])<<24 {
					r.fail("binary header CRC-32")
				}
				if !r.FC32 {
					r.T.Error("a CRC-32 header to a receiver that did not offer it")
				}
			} else if crc16t(raw[:5]) != uint16(raw[5])<<8|uint16(raw[6]) {
				r.fail("binary header CRC-16")
			}
		default:
			continue
		}
		r.Headers = append(r.Headers, strconv.Itoa(int(raw[0])))
		return raw[0], [4]byte{raw[1], raw[2], raw[3], raw[4]}
	}
}

// subpacket reads data up to its end, and checks the CRC.
func (r *Receiver) subpacket() ([]byte, byte) {
	var data []byte
	for {
		b, end := r.unescaped()
		if end == 0 {
			data = append(data, b)
			continue
		}
		if r.FC32 {
			var c [4]byte
			for i := range c {
				c[i], _ = r.unescaped()
			}
			want := crc32.ChecksumIEEE(append(append([]byte(nil), data...), end))
			if want != uint32(c[0])|uint32(c[1])<<8|uint32(c[2])<<16|uint32(c[3])<<24 {
				r.fail("subpacket CRC-32")
			}
		} else {
			hi, _ := r.unescaped()
			lo, _ := r.unescaped()
			if crc16t(append(append([]byte(nil), data...), end)) != uint16(hi)<<8|uint16(lo) {
				r.fail("subpacket CRC-16")
			}
		}
		return data, end
	}
}

func (r *Receiver) send(typ byte, d [4]byte) {
	raw := []byte{typ, d[0], d[1], d[2], d[3]}
	c := crc16t(raw)
	raw = append(raw, byte(c>>8), byte(c))
	r.P.Write([]byte("**\x18B" + hex.EncodeToString(raw) + "\r\x8a\x11"))
}

func pos4(n int64) [4]byte { return [4]byte{byte(n), byte(n >> 8), byte(n >> 16), byte(n >> 24)} }

func (r *Receiver) zrinit() {
	flags := byte(0)
	if r.FC32 {
		flags |= canFC32
	}
	if r.Stream {
		flags |= canFDX | canOVIO
	}
	r.send(zrinit, [4]byte{0, 0, 0, flags})
}

// Run receives a session; it returns when the sender says OO (or it
// cancels). What goes wrong is reported to T.
func (r *Receiver) Run() {
	defer func() {
		if e := recover(); e != nil {
			r.T.Errorf("%v", e)
		}
	}()
	typ, _ := r.header()
	if typ != zrqinit {
		r.failf("first header %d", typ)
	}
	r.zrinit()
	var pos int64
	for {
		typ, d := r.header()
		switch typ {
		case zrqinit:
			r.zrinit()
		case zfile:
			info, end := r.subpacket()
			if end != zcrcw {
				r.T.Errorf("ZFILE subpacket ends %c", end)
			}
			r.Info = string(info)
			r.Name, _, _ = strings.Cut(r.Info, "\x00")
			if r.Skip {
				r.send(zskip, [4]byte{})
				continue
			}
			pos = r.ResumeAt
			r.Data = r.Data[:min(int64(len(r.Data)), pos)]
			r.send(zrpos, pos4(pos))
		case zdata:
			at := int64(d[0]) | int64(d[1])<<8 | int64(d[2])<<16 | int64(d[3])<<24
			if at != pos {
				r.failf("ZDATA at %d, want %d", at, pos)
			}
			for {
				data, end := r.subpacket()
				r.Data = append(r.Data[:pos], data...)
				pos += int64(len(data))
				if r.CancelAt > 0 && pos >= r.CancelAt {
					r.P.Write(bytes.Repeat([]byte{0x18}, 8))
					return
				}
				if r.RewindAt > 0 && !r.Rewound && pos >= r.RewindAt {
					r.Rewound = true
					pos = r.RewindTo
					r.send(zrpos, pos4(pos))
					// Skip what is on the way, up to the next ZDATA.
					break
				}
				if end == zcrcw || end == zcrcq {
					r.send(zack, pos4(pos))
				}
				if end == zcrce || end == zcrcw {
					break
				}
			}
		case zeof:
			at := int64(d[0]) | int64(d[1])<<8 | int64(d[2])<<16 | int64(d[3])<<24
			if at != pos {
				continue // after a rewind: the old ZEOF
			}
			r.zrinit()
		case zfin:
			r.send(zfin, [4]byte{})
			for r.byte() != 'O' {
			}
			r.SawOO = r.byte() == 'O'
			return
		}
	}
}

// Content is test data with every byte value, the ones ZModem and telnet
// care about among them.
func Content(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/256)
	}
	copy(b, "@\r@\x8d\x18\x18\xff\xff\x11\x13*\x18B")
	return b
}
