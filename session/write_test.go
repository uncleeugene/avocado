package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/users"
)

// A caller replies to a message: the quote comes from the template, a
// long line wraps, the message is saved as local mail with the kludges,
// and the poke flag asks for a toss.
func TestWriting(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Address = "2:9999/1"
	sys.Toss.poke = filepath.Join(t.TempDir(), "moread.poke")
	sys.Toss.delay = 50 * time.Millisecond
	sys.Users.Create(&users.User{Name: "Ann Example", Level: 20, Hotkeys: true, Pager: true, LineEditor: true}, "secret12")
	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("Ann Example\r")
	c.expect("Password:")
	c.typeText("secret12\r")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Read them now?")
	c.typeText("n")
	c.expect("Your choice")
	c.typeText("A")
	c.expect("Area number or name")
	c.typeText("test.echo\r")
	c.expect("Hello All!") // nothing read yet: the first
	c.typeText("j")
	c.expect("Message number")
	c.typeText("3\r")
	c.expect("Привет!")
	c.expect("Reply Enter")
	c.typeText("r")
	c.expect("Area: TEST.ECHO")
	c.expect("To (Enter: as shown): Иван")
	c.typeText("\r")
	c.expect("Subject: Re: Привет")
	c.typeText("\r")
	c.expect("/S saves")
	c.expect("Hello Иван!")
	c.expect("И> Привет!")
	c.expect("(you type here)")
	c.typeText("Nice to meet you.\r")
	c.typeText(strings.Repeat("word ", 16) + "tail\r")
	c.expect("tail")
	c.typeText("/d 99\r")
	c.expect("There are lines 1 to")
	c.typeText("/l\r")
	c.expect("Nice to meet you.")
	c.typeText("/s\r")
	c.expect("Saved.")
	c.typeText(" ")
	c.expect("Привет!") // the message again
	c.typeText("q")
	c.expect("Area number or name")
	c.typeText("\r")
	c.expect("Your choice")
	c.hangUp()

	areas, _ := sys.Msgs.Areas("Ann Example")
	ids, _ := sys.Msgs.IDs(areas[2].ID)
	orig, _ := sys.Msgs.Get(ids[2])
	m, _ := sys.Msgs.Get(ids[len(ids)-1])
	if len(ids) != 4 || m.Reply != orig.MsgID || m.ReplyToID != orig.ID || m.Charset != "CP866" || m.OrigAddr != "2:9999/1" {
		t.Fatalf("saved: %d messages, %+v", len(ids), m)
	}
	h, lines := sys.Msgs.Decode(m, "")
	var text []string
	for _, l := range lines {
		text = append(text, l.Text)
	}
	body := strings.Join(text, "\n")
	for _, want := range []string{"Hello Иван!", " И> Привет!", "Nice to meet you.", "word\nword word tail", "--- avocado ", " * Origin: Test BBS (2:9999/1)", "Ann"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in:\n%s", want, body)
		}
	}
	if h.To != "Иван" || h.Subject != "Re: Привет" || h.From != "Ann Example" {
		t.Errorf("header %+v", h)
	}
	if strings.Index(body, "Nice to meet") > strings.Index(body, "\nAnn") {
		t.Errorf("typed after the signature:\n%s", body)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(sys.Toss.poke); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no poke flag")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Who may write where: the group's level and write flags, and motoss's
// read-only areas, closed even to the sysop.
func TestCanWrite(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Areas = []config.AreaGroup{
		{Name: "Local", Areas: []string{"LOCAL.*"}, Read: 10, Write: 10},
		{Name: "Echoes", Areas: []string{"*"}, Read: 10, Write: 20, WriteFlags: "F"},
	}
	areas, _ := sys.Msgs.Areas("x")
	local, echo := areas[0], areas[2]
	s := &Session{sys: sys, user: &users.User{Name: "Ann Example", Level: 20}}
	if ok, _ := s.canWrite(local); !ok {
		t.Error("local closed")
	}
	if ok, why := s.canWrite(echo); ok || why != "write.not_allowed" {
		t.Errorf("echo without F: %v %s", ok, why)
	}
	s.user.Flags = "F"
	if ok, _ := s.canWrite(echo); !ok {
		t.Error("echo with F closed")
	}
	s.user.Level = users.SysopLevel
	echo.ReadOnly = true
	if ok, why := s.canWrite(echo); ok || why != "write.read_only" {
		t.Errorf("read-only: %v %s", ok, why)
	}
}
