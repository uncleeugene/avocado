package session

import (
	"bytes"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/internal/zmtest"
	"github.com/uncleeugene/avocado/telnet"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/users"
)

// ctlConn is the browser terminal's connection, as far as the session
// can tell: it takes control messages beside the screen.
type ctlConn struct {
	net.Conn
	mu  sync.Mutex
	got []map[string]string
}

func (c *ctlConn) Control(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, v.(map[string]string))
	return nil
}

func (c *ctlConn) controls() []map[string]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]map[string]string(nil), c.got...)
}

// callBrowser is call, with a connection that takes control messages.
func callBrowser(t *testing.T, sys *System) (*caller, *ctlConn) {
	a, b := net.Pipe()
	cc := &ctlConn{Conn: a}
	c := &caller{t: t, conn: b, done: make(chan struct{}), over: make(chan struct{})}
	tm := term.New(cc, "web", "192.0.2.8")
	go func() {
		sys.Handle(tm)
		tm.Close()
		close(c.over)
	}()
	go func() {
		defer close(c.done)
		buf := make([]byte, 4096)
		for {
			n, err := b.Read(buf)
			c.mu.Lock()
			c.seen.Write(buf[:n])
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return c, cc
}

func fileSystem(t *testing.T) *System {
	t.Helper()
	sys, _ := testSystem(t)
	root := t.TempDir()
	for _, d := range []string{"nodediff", "soft"} {
		os.Mkdir(filepath.Join(root, d), 0o755)
	}
	os.WriteFile(filepath.Join(root, "nodediff", "NODEDIFF.A42"), []byte("the diff"), 0o644)
	os.WriteFile(filepath.Join(root, "nodediff", "files.bbs"), []byte("NODEDIFF.A42 Nodelist difference\r\n             for day 42\r\n"), 0o644)
	os.WriteFile(filepath.Join(root, "soft", "avocado.zip"), []byte("zip"), 0o644)
	sys.Cfg.FileAreas = []config.FileArea{
		{Tag: "NODEDIFF", Description: "Nodelist differences", Path: filepath.Join(root, "nodediff")},
		{Tag: "SOFT", Description: "Software", Path: filepath.Join(root, "soft")},
	}
	sys.Cfg.FileGroups = []config.FileGroup{{Areas: []string{"*"}, Read: 10, Download: 20}}
	sys.Cfg.Levels = map[int]config.Level{20: {DownloadsPerDay: 1}}
	return sys
}

// A browser caller lists the areas and an area's files with their
// descriptions, downloads one through the page (the link serves it), and
// is held to the day's limit; new files and the search find files in
// every area.
func TestFileAreas(t *testing.T) {
	sys := fileSystem(t)
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	bob, cc := callBrowser(t, sys)
	logIn(t, bob, "Bob", "secret12")
	bob.typeText("f")
	bob.expect("New files since your last call")
	bob.typeText("a")
	bob.expect("NODEDIFF")
	bob.expect("Nodelist differences")
	bob.expect("SOFT")
	bob.expect("Area number or name")
	bob.typeText("1\r")
	bob.expect("NODEDIFF.A42")
	bob.expect("Nodelist difference")
	bob.expect("for day 42")
	bob.expect("File number to download")
	bob.typeText("1\r")
	bob.expect("Download NODEDIFF.A42?")
	bob.typeText("y")
	bob.expect("Your browser is downloading NODEDIFF.A42.")
	got := cc.controls()
	if len(got) != 1 || got[0]["name"] != "NODEDIFF.A42" || !strings.HasPrefix(got[0]["download"], "dl/") {
		t.Fatalf("controls %v", got)
	}
	rec := httptest.NewRecorder()
	sys.Files.ServeHTTP(rec, httptest.NewRequest("GET", "/"+got[0]["download"], nil))
	if rec.Code != 200 || rec.Body.String() != "the diff" {
		t.Errorf("the link: %d %q", rec.Code, rec.Body.String())
	}
	// One file a day at level 20.
	bob.expect("File number to download")
	bob.typeText("1\r")
	bob.expect("your limit for the day")
	bob.typeText("\r")
	bob.expect("Area number or name")
	bob.typeText("\r")
	bob.expect("Your choice")
	// The first call: the last two weeks are new.
	bob.typeText("n")
	bob.expect("New files since")
	bob.expect("NODEDIFF")
	bob.expect("NODEDIFF.A42")
	bob.expect("SOFT")
	bob.expect("avocado.zip")
	bob.typeText("\r")
	bob.typeText("s")
	bob.expect("Search for")
	bob.typeText("ZIP\r")
	bob.expect(`Files matching "ZIP"`)
	bob.expect("avocado.zip")
	bob.typeText("\r")
	bob.typeText("s")
	bob.expect("Search for")
	bob.typeText("nothing like it\r")
	bob.expect(`No files match "nothing like it"`)
	bob.hangUp()
	if n, b, _ := sys.Users.DownloadsSince(1, sys.started.AddDate(0, 0, -1)); n != 1 || b != 8 {
		t.Errorf("downloads recorded: %d files, %d bytes", n, b)
	}
}

// Downloads need the group's download level; a telnet caller is offered
// ZModem.
func TestFileDownloadRefused(t *testing.T) {
	sys := fileSystem(t)
	sys.Users.Create(&users.User{Name: "Ann", Level: 10, Hotkeys: true, Pager: true}, "secret12")
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	ann, cc := callBrowser(t, sys)
	logIn(t, ann, "Ann", "secret12")
	ann.typeText("fa")
	ann.typeText("soft\r")
	ann.expect("avocado.zip")
	ann.typeText("1\r")
	ann.expect("Downloads from this area need a higher level.")
	ann.hangUp()
	if len(cc.controls()) != 0 {
		t.Errorf("controls %v", cc.controls())
	}

	bob := call(t, sys, "telnet")
	bob.expect("1)")
	bob.typeText("1")
	logIn(t, bob, "Bob", "secret12")
	bob.typeText("fa")
	bob.typeText("2\r")
	bob.typeText("1\r")
	bob.expect("with ZModem?")
	bob.hangUp()
}

// callTelnet is call through the telnet layer itself: what the caller
// gets is read with telnet's protocol taken out (IAC IAC is 255), into
// the screen and, for a ZModem receiver, into data.
func callTelnet(t *testing.T, sys *System) (*caller, *telnetLine) {
	a, b := net.Pipe()
	c := &caller{t: t, conn: b, done: make(chan struct{}), over: make(chan struct{})}
	line := &telnetLine{conn: b, data: make(chan []byte, 8192)}
	go func() {
		tm := telnet.Open(a)
		sys.Handle(tm)
		tm.Close()
		close(c.over)
	}()
	go func() {
		defer close(c.done)
		buf := make([]byte, 4096)
		state := 0
		for {
			n, err := b.Read(buf)
			var out []byte
			for _, x := range buf[:n] {
				switch state {
				case 0: // data
					if x == 255 {
						state = 1
					} else {
						out = append(out, x)
					}
				case 1: // after IAC
					switch {
					case x == 255:
						out = append(out, x)
						state = 0
					case x >= 251 && x <= 254:
						state = 2
					case x == 250:
						state = 3
					default:
						state = 0
					}
				case 2: // the option of WILL/WONT/DO/DONT
					state = 0
				case 3: // subnegotiation, to IAC SE
					if x == 255 {
						state = 4
					}
				case 4:
					state = 0
					if x != 240 {
						state = 3
					}
				}
			}
			c.mu.Lock()
			c.seen.Write(out)
			c.mu.Unlock()
			if len(out) > 0 {
				line.data <- out
			}
			if err != nil {
				return
			}
		}
	}()
	return c, line
}

// telnetLine is the caller's end of a telnet line, for a ZModem receiver.
type telnetLine struct {
	conn net.Conn
	data chan []byte
	left []byte
}

func (l *telnetLine) Read(p []byte, timeout time.Duration) (int, error) {
	if len(l.left) == 0 {
		select {
		case l.left = <-l.data:
		case <-time.After(timeout):
			return 0, zmtest.ErrTimeout
		}
	}
	n := copy(p, l.left)
	l.left = l.left[n:]
	return n, nil
}

// Write sends bytes, doubling IAC.
func (l *telnetLine) Write(p []byte) error {
	_, err := l.conn.Write(bytes.ReplaceAll(p, []byte{255}, []byte{255, 255}))
	return err
}

// A telnet caller downloads a file by ZModem through the telnet layer
// (every byte value arrives as it was), and gets a link for a browser
// when the BBS has a web_url.
func TestTelnetDownload(t *testing.T) {
	sys := fileSystem(t)
	sys.Cfg.Levels = nil
	data := zmtest.Content(70000)
	os.WriteFile(filepath.Join(sys.Cfg.FileAreas[1].Path, "big.bin"), data, 0o644)
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	bob, line := callTelnet(t, sys)
	bob.expect("1)")
	bob.typeText("1")
	logIn(t, bob, "Bob", "secret12")
	bob.typeText("fa")
	bob.typeText("2\r")
	bob.expect("big.bin")
	bob.expect("File number to download")
	bob.typeText("2\r")
	bob.expect("Download big.bin with ZModem?")
	bob.typeText("y")
	bob.expect("Starting ZModem")
	r := &zmtest.Receiver{T: t, P: line, FC32: true, Stream: true}
	got := make(chan struct{})
	go func() { r.Run(); close(got) }()
	select {
	case <-got:
	case <-time.After(20 * time.Second):
		t.Fatal("the receiver did not finish")
	}
	bob.expect("Done: big.bin, 68K")
	if r.Name != "big.bin" || !bytes.Equal(r.Data, data) || !r.SawOO {
		t.Errorf("received %q, %d bytes, same %v, OO %v", r.Name, len(r.Data), bytes.Equal(r.Data, data), r.SawOO)
	}
	// With web_url, a link instead.
	sys.Cfg.WebURL = "https://bbs.example.org/"
	bob.expect("File number to download")
	bob.typeText("1\r")
	bob.expect("ZModem, a Link for your browser")
	bob.typeText("l\r")
	bob.expect("Open this in a browser within an hour")
	bob.expect("https://bbs.example.org/dl/")
	bob.expect("/avocado.zip")
	bob.hangUp()
	if n, _, _ := sys.Users.DownloadsSince(1, sys.started.AddDate(0, 0, -1)); n != 2 {
		t.Errorf("downloads recorded: %d", n)
	}
}
