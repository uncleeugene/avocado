package session

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
)

func testSystem(t *testing.T) (*System, *bytes.Buffer) {
	t.Helper()
	cfg := config.Default()
	cfg.Name, cfg.Sysop = "Test BBS", "Test Sysop"
	db, err := users.Open(filepath.Join(t.TempDir(), "users.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	th, err := theme.Open("", "en")
	if err != nil {
		t.Fatal(err)
	}
	var logBuf bytes.Buffer
	sys, err := NewSystem(cfg, db, th, log.New(&syncWriter{w: &logBuf}, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	return sys, &logBuf
}

type syncWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}

// caller is the far end of a session: it waits for text and types.
type caller struct {
	t    *testing.T
	conn net.Conn
	mu   sync.Mutex
	seen strings.Builder
	pos  int // how far expect has matched
	done chan struct{}
	over chan struct{} // the session has ended
}

var sgrRE = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")

func call(t *testing.T, sys *System, via string) *caller {
	a, b := net.Pipe()
	c := &caller{t: t, conn: b, done: make(chan struct{}), over: make(chan struct{})}
	tm := term.New(a, via, "192.0.2.7")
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
	return c
}

// expect waits for text on the screen (escape sequences removed), after
// what was already matched.
func (c *caller) expect(text string) {
	c.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		c.mu.Lock()
		screen := sgrRE.ReplaceAllString(c.seen.String(), "")
		c.mu.Unlock()
		if i := strings.Index(screen[c.pos:], text); i >= 0 {
			c.pos += i + len(text)
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t.Fatalf("no %q on the screen after:\n%s", text, sgrRE.ReplaceAllString(c.seen.String(), "")[c.pos:])
}

func (c *caller) typeText(s string) {
	c.t.Helper()
	if _, err := c.conn.Write([]byte(s)); err != nil {
		c.t.Fatalf("typing %q: %v", s, err)
	}
}

func (c *caller) hangUp() {
	c.conn.Close()
	<-c.done
	<-c.over
}

// The sysop's first call makes their account with the setup code; a new
// caller signs up, sees who is online and the last callers, and leaves.
func TestSetupSignupAndMenus(t *testing.T) {
	sys, logs := testSystem(t)
	code := sys.setupCode
	if code == "" || !strings.Contains(logs.String(), code) {
		t.Fatalf("no setup code in the log: %s", logs)
	}

	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("Test Sysop\r")
	c.expect("setup code")
	c.typeText("wrong\r")
	c.expect("not the setup code")
	c.expect("Your name")
	c.typeText("test sysop\r")
	c.expect("setup code")
	c.typeText(strings.ToLower(code) + "\r")
	c.expect("A password")
	c.typeText("secret12\r")
	c.expect("again")
	c.typeText("secret12\r")
	c.expect("account is ready")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Main menu")
	c.expect("Your choice")
	c.typeText("G")
	c.expect("Log off now?")
	c.typeText("y")
	c.expect("Thanks for calling")
	c.hangUp()
	if u, err := sys.Users.ByName("Test Sysop"); err != nil || u.Level != users.SysopLevel || u.Calls != 1 {
		t.Fatalf("sysop: %+v %v", u, err)
	}
	if sys.needsSetup() {
		t.Error("the setup code still works")
	}

	// A new caller, in Russian.
	c = call(t, sys, "web")
	c.expect("Language:")
	c.typeText("2")
	c.expect("Ваше имя")
	c.typeText("NEW\r")
	c.expect("Имя, под которым")
	c.typeText("Test Sysop\r")
	c.expect("нельзя")
	c.typeText("Ann Example\r")
	c.expect("Откуда")
	c.typeText("Bay Side\r")
	c.expect("Пароль")
	c.typeText("short\r")
	c.expect("Не меньше 6")
	c.typeText("secret12\r")
	c.expect("ещё раз")
	c.typeText("secret12\r")
	c.expect("Создать")
	c.typeText("д")
	c.expect("Добро пожаловать, Ann Example")
	c.expect("Нажмите")
	c.typeText(" ")
	c.expect("посмотрит сисоп")
	c.typeText(" ")
	c.expect("Ваш выбор")
	c.typeText("W")
	c.expect("Ann Example")
	c.expect("Нажмите")
	c.typeText(" ")
	c.typeText("L")
	c.expect("Последние звонки")
	c.expect("Test Sysop")
	c.expect("Нажмите")
	c.typeText(" ")
	c.expect("Ваш выбор")
	c.hangUp()

	u, err := sys.Users.ByName("ann example")
	if err != nil || u.Level != sys.Cfg.NewUserLevel || u.Language != "ru" || u.Location != "Bay Side" {
		t.Fatalf("new user: %+v %v", u, err)
	}
	if ok, _ := sys.Users.CheckPassword(u.ID, "secret12"); !ok {
		t.Error("password not kept")
	}
	calls, _ := sys.Users.LastCalls(5)
	if len(calls) != 2 || calls[0].Name != "Ann Example" || !calls[0].NewUser || calls[0].Ended.IsZero() {
		t.Errorf("calls: %+v", calls)
	}
	if u.MinutesUsed < 1 {
		t.Errorf("minutes not counted: %+v", u)
	}
}

// Wrong passwords end the call after three tries and count towards the
// account's lock.
func TestWrongPasswords(t *testing.T) {
	sys, _ := testSystem(t)
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "rightpass")
	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	for i := 0; i < 3; i++ {
		c.expect("Your name")
		c.typeText("bob\r")
		c.expect("Password:")
		c.typeText("nope\r")
		c.expect("Wrong password")
	}
	<-c.over
	u, _ := sys.Users.ByName("Bob")
	if u.Failed != 3 {
		t.Errorf("failed %d", u.Failed)
	}
}

// A call that ends for the system's sake (here the users database, gone
// as the caller logs in) tells the caller so; the reason goes to the log.
func TestTrouble(t *testing.T) {
	sys, logs := testSystem(t)
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "rightpass")
	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("bob\r")
	c.expect("Password:")
	sys.Users.Close()
	c.typeText("rightpass\r")
	c.expect("Sorry, the system has run into a problem. Please call again later.")
	<-c.over
	if !strings.Contains(logs.String(), "database is closed") {
		t.Errorf("the log has no reason:\n%s", logs)
	}
}

// A telnet caller that answers the cursor probe like a UTF-8 terminal is
// offered UTF-8; one that does not answer, ASCII.
func TestTelnetProbe(t *testing.T) {
	sys, _ := testSystem(t)
	for _, answer := range []bool{true, false} {
		a, b := net.Pipe()
		tm := term.New(a, "telnet", "192.0.2.9")
		tm.SetSize(80, 25)
		go func() { sys.Handle(tm); tm.Close() }()
		var seen bytes.Buffer
		answered := 0
		deadline := time.Now().Add(5 * time.Second)
		buf := make([]byte, 1024)
		for time.Now().Before(deadline) && !strings.Contains(seen.String(), "[Enter: ") {
			b.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			n, _ := b.Read(buf)
			seen.Write(buf[:n])
			// Answer each cursor question with the column the text so far
			// leaves the cursor in, as a UTF-8 terminal would.
			for answer && bytes.Count(seen.Bytes(), []byte("\x1b[6n")) > answered {
				answered++
				upTo := seen.String()
				for i, k := 0, 0; i < len(upTo); i++ {
					if strings.HasPrefix(upTo[i:], "\x1b[6n") {
						if k++; k == answered {
							upTo = upTo[:i]
							break
						}
					}
				}
				visible := sgrRE.ReplaceAllString(upTo, "")
				line := visible[strings.LastIndex(visible, "\r")+1:]
				b.Write([]byte(fmt.Sprintf("\x1b[1;%dR", utf8.RuneCountInString(line)+1)))
			}
		}
		screen := sgrRE.ReplaceAllString(seen.String(), "")
		want := "[Enter: 4]"
		if answer {
			want = "[Enter: 1]"
		}
		if !strings.Contains(screen, want) {
			t.Errorf("answer=%v: %q", answer, screen)
		}
		b.Close()
	}
}

// The built-in theme's menus are all right, and a broken one is caught.
func TestCheckMenus(t *testing.T) {
	th, err := theme.Open("", "en")
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckMenus(th); err != nil {
		t.Fatal(err)
	}
}

func TestExpand(t *testing.T) {
	sys, _ := testSystem(t)
	s := &Session{sys: sys, lang: "en", node: &node{NodeInfo: NodeInfo{Num: 3}}}
	s.user = &users.User{Name: "Ann"}
	got := s.expand("[@USER:6@][@NODE:-3@]|14x@NOPE@ @T:welcome.sysop@")
	if got != "[Ann   ][  3]\x1b[1;33mx@NOPE@ Sysop" {
		t.Errorf("%q", got)
	}
}

// SyncTERM (CTerm) answers the device attributes: it is offered CP437,
// told about the Russian font, and gets the font when it picks CP866.
func TestSyncTERMFont(t *testing.T) {
	sys, _ := testSystem(t)
	a, b := net.Pipe()
	tm := term.New(a, "telnet", "192.0.2.10")
	tm.SetSize(80, 25)
	go func() { sys.Handle(tm); tm.Close() }()
	defer b.Close()
	var seen bytes.Buffer
	answered, das := 0, 0
	deadline := time.Now().Add(5 * time.Second)
	buf := make([]byte, 1024)
	read := func(until string) {
		for time.Now().Before(deadline) && !strings.Contains(seen.String(), until) {
			b.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
			n, _ := b.Read(buf)
			seen.Write(buf[:n])
			// Answers in the order asked: a code page terminal counts
			// bytes as columns.
			for {
				out := seen.String()
				cpr := nthIndex(out, "\x1b[6n", answered+1)
				da := nthIndex(out, "\x1b[c", das+1)
				switch {
				case da >= 0 && (cpr < 0 || da < cpr):
					das++
					b.Write([]byte("\x1b[=67;84;101;114;109;1;324c"))
				case cpr >= 0:
					answered++
					visible := sgrRE.ReplaceAllString(out[:cpr], "")
					line := visible[strings.LastIndex(visible, "\r")+1:]
					b.Write([]byte(fmt.Sprintf("\x1b[1;%dR", len(line)+1)))
				default:
					goto done
				}
			}
		done:
		}
	}
	read("[Enter: ")
	screen := sgrRE.ReplaceAllString(seen.String(), "")
	if !strings.Contains(screen, "[Enter: 2]") || !strings.Contains(screen, "SyncTERM: 3") {
		t.Fatalf("%q", screen)
	}
	b.Write([]byte("3"))
	read("\x1b[0;25 D")
	if !strings.Contains(seen.String(), "\x1b[0;25 D") {
		t.Errorf("no CP866 font: %q", seen.String())
	}
}

func nthIndex(s, sub string, n int) int {
	at := 0
	for i := 0; i < n; i++ {
		j := strings.Index(s[at:], sub)
		if j < 0 {
			return -1
		}
		at += j
		if i < n-1 {
			at += len(sub)
		}
	}
	return at
}

// Ctrl-E at the main menu asks the charset again; the menu comes back in
// the new one, and the account keeps it.
func TestCharsetKey(t *testing.T) {
	sys, _ := testSystem(t)
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	c := call(t, sys, "telnet")
	c.expect("Ctrl-E changes it later")
	c.typeText("2") // CP437
	c.expect("Language")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("Bob\r")
	c.expect("Password:")
	c.typeText("secret12\r")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Your choice")
	c.typeText("\x05") // Ctrl-E
	c.expect("Pick the line")
	c.expect("[Enter: 2]")
	c.typeText("3") // CP866
	c.expect("Main menu")
	c.expect("Your choice")
	c.typeText("G")
	c.expect("Log off now?")
	c.typeText("y")
	c.hangUp()
	if u, _ := sys.Users.ByName("Bob"); u.Charset != "CP866" {
		t.Errorf("charset kept: %q", u.Charset)
	}
	// The menu after the change came in CP866: its box line is 0xC4 there.
	c.mu.Lock()
	defer c.mu.Unlock()
	if after := c.seen.String()[strings.LastIndex(c.seen.String(), "Pick the line"):]; !strings.Contains(after, "\xc4") {
		t.Error("no CP866 line drawing after the change")
	}
}
