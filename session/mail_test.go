package session

import (
	"strings"
	"testing"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/internal/testbase"
	"github.com/uncleeugene/avocado/msgs"
	"github.com/uncleeugene/avocado/users"
)

func withMail(t *testing.T) *System {
	t.Helper()
	sys, _ := testSystem(t)
	mb, err := msgs.Open(testbase.Scratch(t), "CP866")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mb.Close() })
	sys.Msgs = mb
	sys.Cfg.Addresses = []string{"2:9999/1"}
	sys.Cfg.PrivateArea = "BBS.PRIVATE"
	if _, err := mb.SetPrivate("BBS.PRIVATE", sys.Cfg.Addresses, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	return sys
}

// tagged is the base's area with the tag.
func tagged(t *testing.T, sys *System, tag string) msgs.Area {
	t.Helper()
	areas, err := sys.Msgs.Areas("x")
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range areas {
		if a.Tag == tag {
			return a
		}
	}
	t.Fatalf("no area %s", tag)
	return msgs.Area{}
}

// A caller with new mail is offered the scan at login: their netmail
// first (at netmail_level), then the areas; they follow a thread, quit,
// pick an area from the list, and look at their netmail.
func TestReadingMail(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.NetmailLevel = 20
	sys.Users.Create(&users.User{Name: "Ann Example", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("Ann Example\r")
	c.expect("Password:")
	c.typeText("secret12\r")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("New netmail: 1")
	c.expect("New messages: 4, in areas: 2")
	c.expect("Read them now?")
	c.typeText("y")

	c.expect("Netmail")
	c.expect("Bob, 2:9999/3")
	c.expect("Ann Example, 2:9999/1")
	c.expect("Netmail to Ann")
	c.expect("Skip area")
	c.typeText("n") // the end of the letters: on to the areas
	c.expect("LOCAL.CHAT")
	c.expect("Local text")
	c.typeText("\r")
	c.expect("TEST.ECHO")
	c.expect("1 of 3")
	c.expect("Hello All!")
	c.expect("Origin: Somewhere")
	c.typeText("]") // to the reply
	c.expect("2 of 3")
	c.expect("replies to 1")
	c.expect("Hi Ann!")
	c.typeText("q") // ends the scan
	c.expect("Your choice")

	c.typeText("A")
	c.expect("Message areas")
	c.expect("LOCAL.CHAT")
	c.expect("TEST.ECHO")
	c.expect("A test echo")
	c.expect("Area number or name")
	c.typeText("test.echo\r") // the first new: the third
	c.expect("3 of 3")
	c.expect("Иван, 2:9999/4")
	c.expect("Привет!")
	c.typeText("n")
	c.expect("No more messages here")
	c.typeText(" ")
	c.expect("Area number or name")
	c.typeText("\r")
	c.expect("Your choice")

	c.typeText("E")
	c.expect("To Ann")
	c.expect("From Ann")
	c.expect("Letter number")
	c.typeText("2\r")
	c.expect("Netmail from Ann")
	c.typeText("q")
	c.expect("Letter number")
	c.typeText("q\r")
	c.expect("Your choice")
	c.hangUp()

	c.mu.Lock()
	screen := c.seen.String()
	c.mu.Unlock()
	if strings.Contains(screen, "MSGID") || strings.Contains(screen, "Elsewhere") || strings.Contains(screen, "To Carl") {
		t.Error("kludges or someone else's mail shown")
	}
	areas, _ := sys.Msgs.Areas("Ann Example")
	for _, a := range areas {
		if a.Tag != "NETMAIL" && a.New != 0 {
			t.Errorf("%s: %d still new", a.Tag, a.New)
		}
	}
}

// A new caller starts with nothing new; a base-less BBS says so.
func TestNewCallerAndNoBase(t *testing.T) {
	sys := withMail(t)
	c := call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("NEW\r")
	c.expect("The name you want")
	c.typeText("Dan New\r")
	c.expect("Where")
	c.typeText("Bay Side\r")
	c.expect("A password")
	c.typeText("secret12\r")
	c.expect("again")
	c.typeText("secret12\r")
	c.expect("Make the account")
	c.typeText("y")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Press any key") // waiting for the sysop
	c.typeText(" ")
	c.expect("Your choice")
	c.typeText("N")
	c.expect("No new mail")
	c.typeText(" ")
	c.expect("Your choice")
	c.hangUp()

	sys.Msgs = nil
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	c = call(t, sys, "web")
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText("Bob\r")
	c.expect("Password:")
	c.typeText("secret12\r")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Your choice")
	c.typeText("A")
	c.expect("no message areas")
	c.hangUp()
}

// A group with flags is shown only to callers who have them.
func TestAreaFlags(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Areas = []config.AreaGroup{
		{Name: "Local", Areas: []string{"LOCAL.*"}, Read: 10},
		{Name: "Echoes", Areas: []string{"*"}, Read: 10, Flags: "E"},
	}
	s := &Session{sys: sys, user: &users.User{Name: "Ann Example", Level: 20}}
	tags := func() string {
		areas, err := s.visibleAreas()
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, a := range areas {
			out = append(out, a.Tag)
		}
		return strings.Join(out, ",")
	}
	if got := tags(); got != "LOCAL.CHAT" {
		t.Errorf("without the flag: %s", got)
	}
	s.user.Flags = "EX"
	if got := tags(); got != "LOCAL.CHAT,TEST.ECHO" {
		t.Errorf("with the flag: %s", got)
	}
}
