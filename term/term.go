// Package term is a caller's terminal, whichever way they came in:
// telnet or the browser. Sessions write UTF-8 text with ANSI sequences
// and read decoded keys; Term encodes the text in the caller's charset
// and turns the bytes they send into keys.
package term

import (
	"errors"
	"io"
	"regexp"
	"sync"
	"sync/atomic"
	"time"
)

// Conn is a caller's connection: what they typed (with any protocol of
// the transport already removed) and what goes to them.
type Conn interface {
	io.ReadWriteCloser
}

// ErrTimeout is ReadKey's error when no key came in time.
var ErrTimeout = errors.New("no key in time")

// escWait is how long a lone Esc waits for the rest of a sequence.
const escWait = 80 * time.Millisecond

// Term is one caller's terminal.
type Term struct {
	conn   Conn
	Via    string // "telnet" or "web"
	Remote string // the caller's address, for logs and limits

	wmu     sync.Mutex
	charset atomic.Int32
	ansi    atomic.Bool
	cols    atomic.Int32
	rows    atomic.Int32
	ttype   atomic.Value // string

	keys   chan Key
	done   chan struct{}
	err    error
	closed sync.Once
	sized  chan struct{} // closed when the terminal first tells its size
	sizeOn sync.Once
	// raw, during a transfer, takes what the caller sends as it is.
	raw atomic.Pointer[rawSink]
}

// rawSink is where the caller's bytes go during a transfer.
type rawSink struct {
	ch   chan []byte
	stop chan struct{}
}

// New starts reading the connection. The terminal starts as an 80x25
// ANSI one in UTF-8, until told otherwise.
func New(conn Conn, via, remote string) *Term {
	t := &Term{conn: conn, Via: via, Remote: remote, keys: make(chan Key, 256), done: make(chan struct{}), sized: make(chan struct{})}
	t.ansi.Store(true)
	t.cols.Store(80)
	t.rows.Store(25)
	t.ttype.Store("")
	go t.read()
	return t
}

func (t *Term) read() {
	raw := make(chan []byte)
	go func() {
		defer close(raw)
		for {
			buf := make([]byte, 1024)
			n, err := t.conn.Read(buf)
			if n > 0 {
				raw <- buf[:n]
			}
			if err != nil {
				t.err = err
				return
			}
		}
	}()
	var d decoder
	var escTimer <-chan time.Time
	defer close(t.done)
	emit := func(ks []Key) bool {
		for _, k := range ks {
			select {
			case t.keys <- k:
			default: // nobody reads: typing ahead beyond 256 keys is dropped
			}
		}
		return true
	}
	for {
		select {
		case b, ok := <-raw:
			if !ok {
				emit(d.flush())
				return
			}
			if rs := t.raw.Load(); rs != nil {
				select {
				case rs.ch <- b:
				case <-rs.stop:
				}
				continue
			}
			emit(d.feed(b, t.Charset()))
			escTimer = nil
			if d.pending() {
				escTimer = time.After(escWait)
			}
		case <-escTimer:
			escTimer = nil
			emit(d.flush())
		}
	}
}

// ReadKey waits for a key until the deadline (zero: no deadline). After
// the caller has gone, it returns io.EOF (or the connection's error).
func (t *Term) ReadKey(deadline time.Time) (Key, error) {
	var timeout <-chan time.Time
	if !deadline.IsZero() {
		d := time.Until(deadline)
		if d <= 0 {
			d = time.Millisecond
		}
		tm := time.NewTimer(d)
		defer tm.Stop()
		timeout = tm.C
	}
	select {
	case k := <-t.keys:
		return k, nil
	default:
	}
	select {
	case k := <-t.keys:
		return k, nil
	case <-t.done:
		select {
		case k := <-t.keys:
			return k, nil
		default:
		}
		if t.err != nil && !errors.Is(t.err, io.EOF) {
			return Key{}, t.err
		}
		return Key{}, io.EOF
	case <-timeout:
		return Key{}, ErrTimeout
	}
}

// Drain forgets keys typed ahead (before a question that must not be
// answered by accident).
func (t *Term) Drain() {
	for {
		select {
		case <-t.keys:
		default:
			return
		}
	}
}

// Raw is the line during a transfer: what the caller sends, as it is.
type Raw struct {
	t    *Term
	sink *rawSink
	left []byte
}

// Read waits up to timeout for bytes from the caller: ErrTimeout when none
// came, io.EOF when the caller has gone.
func (r *Raw) Read(p []byte, timeout time.Duration) (int, error) {
	if len(r.left) == 0 {
		var tm <-chan time.Time
		if timeout > 0 {
			timer := time.NewTimer(timeout)
			defer timer.Stop()
			tm = timer.C
		}
		select {
		case b := <-r.sink.ch:
			r.left = b
		default:
			if timeout <= 0 {
				return 0, ErrTimeout
			}
			select {
			case b := <-r.sink.ch:
				r.left = b
			case <-r.t.done:
				return 0, io.EOF
			case <-tm:
				return 0, ErrTimeout
			}
		}
	}
	n := copy(p, r.left)
	r.left = r.left[n:]
	return n, nil
}

// Write sends bytes as they are (the connection's own protocol, telnet's
// IAC doubling, still applies).
func (r *Raw) Write(p []byte) error { return r.t.WriteRaw(p) }

// Transfer hands the line to f for a file transfer: until f returns, what
// the caller sends goes to f as it is, not as keys. Keys typed before are
// dropped, and so is what comes after f is done with the line.
func (t *Term) Transfer(f func(*Raw) error) error {
	t.Drain()
	rs := &rawSink{ch: make(chan []byte, 64), stop: make(chan struct{})}
	t.raw.Store(rs)
	defer func() {
		t.raw.Store(nil)
		close(rs.stop)
		t.Drain()
	}()
	return f(&Raw{t: t, sink: rs})
}

// Gone is closed when the caller has hung up.
func (t *Term) Gone() <-chan struct{} { return t.done }

var csiRE = regexp.MustCompile("\x1b\\[[0-9;?]*[@-~]")

// Print writes UTF-8 text with ANSI sequences, encoded for the caller
// (sequences left out for a terminal without ANSI).
func (t *Term) Print(s string) error {
	if !t.ANSI() {
		s = csiRE.ReplaceAllString(s, "")
	}
	b := t.Charset().Encode(make([]byte, 0, len(s)+16), s)
	return t.WriteRaw(b)
}

// WriteRaw writes bytes as they are.
func (t *Term) WriteRaw(b []byte) error {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	_, err := t.conn.Write(b)
	return err
}

// Controller is a connection that can send the caller's program messages
// beside the screen: the browser terminal's page.
type Controller interface {
	Control(v any) error
}

// Control sends the caller's program a message (as JSON), in order with
// the screen. ok is false for a connection that has no such way (telnet).
func (t *Term) Control(v any) (ok bool, err error) {
	c, ok := t.conn.(Controller)
	if !ok {
		return false, nil
	}
	t.wmu.Lock()
	defer t.wmu.Unlock()
	return true, c.Control(v)
}

// Close hangs up.
func (t *Term) Close() error {
	var err error
	t.closed.Do(func() { err = t.conn.Close() })
	return err
}

func (t *Term) Charset() Charset     { return Charset(t.charset.Load()) }
func (t *Term) SetCharset(c Charset) { t.charset.Store(int32(c)) }
func (t *Term) ANSI() bool           { return t.ansi.Load() }
func (t *Term) SetANSI(on bool)      { t.ansi.Store(on) }
func (t *Term) Type() string         { return t.ttype.Load().(string) }
func (t *Term) SetType(s string)     { t.ttype.Store(s) }

// Size is the terminal's width and height.
func (t *Term) Size() (cols, rows int) { return int(t.cols.Load()), int(t.rows.Load()) }

// SetSize records the terminal's size (telnet NAWS, the browser). Sizes
// out of reason are ignored.
func (t *Term) SetSize(cols, rows int) {
	if cols >= 20 && cols <= 500 {
		t.cols.Store(int32(cols))
	}
	if rows >= 5 && rows <= 300 {
		t.rows.Store(int32(rows))
	}
	t.sizeOn.Do(func() { close(t.sized) })
}

// Sized is closed once the terminal has told its size.
func (t *Term) Sized() <-chan struct{} { return t.sized }
