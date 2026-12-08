package session

import (
	"strings"
	"testing"

	"github.com/uncleeugene/motoss/msgbase"

	"github.com/uncleeugene/ftnkit/compose"

	"github.com/uncleeugene/avocado/users"
)

func logInAs(t *testing.T, c *caller, name string) {
	t.Helper()
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText(name + "\r")
	c.expect("Password:")
	c.typeText("secret12\r")
	c.expect("Press any key")
	c.typeText(" ")
}

// Ann writes Bob a private message while he is online; he is told at his
// next menu, reads it in his mailbox and replies. The mailbox has only
// private messages: Ann's netmail is not there, and below netmail_level
// she has no Netmail either.
func TestPrivateMessages(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Address = "2:9999/1"
	for _, n := range []string{"Ann Example", "Bob"} {
		sys.Users.Create(&users.User{Name: n, Level: 20, Hotkeys: true, Pager: true, LineEditor: true}, "secret12")
	}
	bob := call(t, sys, "web")
	logInAs(t, bob, "Bob")
	bob.expect("Read them now?")
	bob.typeText("n")
	bob.expect("Your choice")

	ann := call(t, sys, "web")
	logInAs(t, ann, "Ann Example")
	ann.expect("Read them now?")
	ann.typeText("n")
	ann.expect("Your choice")
	ann.typeText("M")
	ann.expect("W writes to another caller")
	ann.typeText("w\r")
	ann.expect("A private message")
	ann.typeText("Nobody\r")
	ann.expect("There is no Nobody here.")
	ann.typeText("bob\r")
	ann.expect("Subject:")
	ann.typeText("Hi Bob\r")
	ann.expect("/S saves")
	ann.typeText("Coffee tomorrow?\r/s\r")
	ann.expect("Sent. Bob finds it in their mailbox.")
	ann.typeText(" ")
	ann.expect("Hi Bob")
	ann.expect("Letter number")
	ann.typeText("q\r")
	ann.expect("Your choice")
	ann.typeText("E") // not hers: nothing happens
	ann.typeText("W")
	ann.expect("Press any key")
	ann.hangUp()
	ann.mu.Lock()
	seen := ann.seen.String()
	ann.mu.Unlock()
	if strings.Contains(seen, "Netmail to Ann") || strings.Contains(seen, "Netmail") {
		t.Error("netmail shown below netmail_level")
	}

	bob.typeText("W") // who is online, then back at the menu
	bob.expect("Press any key")
	bob.typeText(" ")
	bob.expect("A private message from Ann Example is in your mailbox.")
	bob.typeText("M")
	bob.expect("Hi Bob")
	bob.expect("Letter number")
	bob.typeText("\r") // the first new one
	bob.expect("Coffee tomorrow?")
	bob.expect("Reply")
	bob.typeText("r")
	bob.expect("To (a caller of this BBS): Ann Example")
	bob.typeText("\r")
	bob.expect("Subject: Re: Hi Bob")
	bob.typeText("\r")
	bob.expect("(you type here)")
	bob.typeText("Sure!\r/s\r")
	bob.expect("Sent. Ann Example finds it")
	bob.typeText(" ")
	bob.typeText("q")
	bob.expect("Letter number")
	bob.typeText("q\r")
	bob.hangUp()

	priv, _ := sys.Msgs.Private()
	ids, _ := sys.Msgs.IDs(priv.ID)
	first, _ := sys.Msgs.Get(ids[len(ids)-2])
	reply, _ := sys.Msgs.Get(ids[len(ids)-1])
	for _, m := range []*msgbase.Message{first, reply} {
		if m.State != msgbase.Received || m.OrigAddr != "2:9999/1" || m.DestAddr != "2:9999/1" || m.Attr&compose.AttrPrivate == 0 {
			t.Errorf("stored: %+v", m)
		}
	}
	if string(first.To) != "Bob" || string(reply.To) != "Ann Example" || reply.ReplyToID != first.ID {
		t.Errorf("addressees %q %q, reply to %d", first.To, reply.To, reply.ReplyToID)
	}
	_, lines := sys.Msgs.Decode(reply, "")
	var text []string
	for _, l := range lines {
		text = append(text, l.Text)
	}
	if body := strings.Join(text, "\n"); !strings.Contains(body, " AE> Coffee tomorrow?") || !strings.Contains(body, "Sure!") {
		t.Errorf("reply:\n%s", body)
	}
	box, _ := sys.Msgs.Mailbox("Ann Example", "Ann Example", false)
	if l := box[len(box)-1]; !l.ToMe || l.Subject != "Re: Hi Bob" || l.Read {
		t.Errorf("Ann's mailbox: %+v", l)
	}
}

// The sysop's mailbox shows their own letters; A switches to every
// caller's private messages and back. Netmail is not in the mailbox but
// under Netmail, all of it. The private area is not listed with the
// message areas.
func TestSysopSeesPrivate(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Address = "2:9999/1"
	sys.Users.Create(&users.User{Name: "Ann Example", Level: 20, Hotkeys: true, Pager: true, LineEditor: true}, "secret12")
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")
	sys.Users.Create(&users.User{Name: "Sysop", Level: users.SysopLevel, Hotkeys: true, Pager: true}, "secret12")

	ann := call(t, sys, "web")
	logInAs(t, ann, "Ann Example")
	ann.expect("Read them now?")
	ann.typeText("n")
	ann.typeText("M")
	ann.expect("W writes to another caller")
	ann.typeText("w\r")
	ann.typeText("Bob\r")
	ann.expect("Subject:")
	ann.typeText("Secret plans\r")
	ann.typeText("Just between us.\r/s\r")
	ann.expect("Sent. Bob finds it in their mailbox.")
	ann.hangUp()

	op := call(t, sys, "web")
	logInAs(t, op, "Sysop")
	op.expect("Read them now?")
	op.typeText("n")
	op.typeText("M")
	op.expect("Your mailbox is empty.")
	op.expect("A shows everyone's letters.")
	op.typeText("a\r")
	op.expect("Every caller's private messages")
	op.expect("Ann Example > Bob")
	op.expect("Secret plans")
	op.expect("A shows only yours.")
	op.typeText("1\r")
	op.expect("Just between us.")
	op.typeText("q")
	op.expect("A shows only yours.")
	op.typeText("a\r")
	op.expect("Your mailbox is empty.")
	op.typeText("\r")
	op.expect("Your choice")
	op.typeText("A")
	op.expect("TEST.ECHO")
	op.expect("Area number or name")
	op.typeText("\r")
	op.expect("Your choice")
	// Netmail is apart, and the sysop reads all of it.
	op.typeText("E")
	op.expect("Netmail")
	op.expect("To Ann")
	op.expect("To Carl")
	op.expect("Letter number")
	op.typeText("\r")
	op.expect("Your choice")
	op.hangUp()
	op.mu.Lock()
	seen := op.seen.String()
	op.mu.Unlock()
	if strings.Contains(seen, "BBS.PRIVATE") {
		t.Error("the private area is listed")
	}

	// Bob's own view: his letter, not as anyone else's.
	box, _ := sys.Msgs.Mailbox("Bob", "Bob", false)
	if len(box) != 1 || !box[0].ToMe || box[0].Subject != "Secret plans" {
		t.Errorf("Bob's mailbox: %+v", box)
	}
	// Ann's: the letter she wrote.
	if box, _ := sys.Msgs.Mailbox("Ann Example", "Ann Example", false); len(box) != 1 {
		t.Errorf("Ann's mailbox: %d letters", len(box))
	}
}
