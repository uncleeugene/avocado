package session

import (
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/uncleeugene/avocado/config"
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

// Downloads need the group's download level; a telnet caller is sent to
// the browser terminal for now.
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
	bob.expect("download in the browser terminal")
	bob.hangUp()
}
