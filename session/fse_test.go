package session

import (
	"strings"
	"testing"

	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/users"
)

func typeIn(t *text, s string) {
	for _, r := range s {
		t.typeRune(r)
	}
}

func lines(t *text) string { return strings.Join(t.strings(), "|") }

// Paragraphs wrap as they are typed and re-wrap as they are edited; Enter
// ends one.
func TestTextWrap(t *testing.T) {
	tx := newText(nil, 0, 10)
	typeIn(tx, "one two three four")
	if got := lines(tx); got != "one two|three four" || tx.row != 1 || tx.col != 10 {
		t.Fatalf("typed: %q at %d:%d", got, tx.row, tx.col)
	}
	// Words go back up when the line above gets room.
	tx.row, tx.col = 0, 3
	tx.backspace()
	tx.backspace()
	tx.backspace()
	if got := lines(tx); got != " two three|four" || tx.row != 0 || tx.col != 0 {
		t.Fatalf("shortened: %q at %d:%d", got, tx.row, tx.col)
	}
	tx.move(term.KeyEnd, 0)
	tx.enter()
	typeIn(tx, "x")
	// At the end of a wrapped line, Enter breaks before the next word.
	if got := lines(tx); got != " two three|xfour" {
		t.Fatalf("enter: %q", got)
	}
	// Backspace at the start of a line after a hard break joins them.
	tx.backspace()
	tx.backspace()
	if got := lines(tx); got != " two three|four" {
		t.Fatalf("joined: %q", got)
	}
	tx.row, tx.col = 0, 0
	tx.deleteLine()
	if got := lines(tx); got != "four" {
		t.Fatalf("deleteLine: %q", got)
	}
	// Del at the end of a line joins the next.
	tx2 := newText([]string{"ab", "cd"}, 0, 10)
	tx2.move(term.KeyEnd, 0)
	tx2.del()
	if got := lines(tx2); got != "abcd" {
		t.Fatalf("del: %q", got)
	}
	// Overtype; a word too long for a line is cut.
	tx.row, tx.col, tx.ins = 0, 0, false
	typeIn(tx, "F")
	tx.ins = true
	tx.move(term.KeyEnd, 0)
	typeIn(tx, " abcdefghijklmnop")
	if got := lines(tx); got != "Four|abcdefghij|klmnop" {
		t.Fatalf("long word: %q", got)
	}
	// Quotes go in before the line, or after it past its start.
	tx = newText([]string{"Hello", "", "Bye"}, 1, 20)
	tx.insertLines([]string{" A> one", " A> two"})
	if got := lines(tx); got != "Hello| A> one| A> two||Bye" || tx.row != 3 {
		t.Fatalf("quote: %q at %d", got, tx.row)
	}
}

// A caller writes a new message on the full screen: types, uses the
// quote window and the menu, and saves it with Ctrl-Z.
func TestFullEditor(t *testing.T) {
	sys := withMail(t)
	sys.Cfg.Address = "2:9999/1"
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
	c.expect("Read them now?")
	c.typeText("n")
	c.expect("Your choice")
	c.typeText("A")
	c.expect("Area number or name")
	c.typeText("test.echo\r")
	c.expect("Hello All!")
	c.typeText("r") // to Ann's own first message
	c.expect("To (Enter: as shown): Ann Example")
	c.typeText("\r")
	c.expect("Subject: Re: Hello")
	c.typeText("\r")
	c.expect("Ctrl-Z save")
	c.typeText("Good to see you here, and this line is long enough to wrap, once it goes on past the end of the screen.")
	c.typeText("\x11") // Ctrl-Q: the quote window
	c.expect("Space mark")
	c.typeText("\r")
	c.typeText("\x1b")
	c.expect("S save")
	c.typeText("h")
	c.expect("The full-screen editor")
	c.typeText(" ")
	c.expect("Ctrl-Z save")
	c.typeText("\x1a")
	c.expect("Saved.")
	c.typeText(" ")
	c.typeText("q")
	c.expect("Area number or name")
	c.typeText("\r")
	c.expect("Your choice")
	c.hangUp()

	areas, _ := sys.Msgs.Areas("Ann Example")
	ids, _ := sys.Msgs.IDs(areas[2].ID)
	m, _ := sys.Msgs.Get(ids[len(ids)-1])
	_, ls := sys.Msgs.Decode(m, "")
	var text []string
	for _, l := range ls {
		text = append(text, l.Text)
	}
	body := strings.Join(text, "\n")
	if len(ids) != 4 || !strings.Contains(body, "Good to see you here, and this line is long enough to wrap, once it goes on\npast the end of the screen.") ||
		strings.Count(body, "AE> Hello All!") != 2 {
		t.Errorf("saved:\n%s", body)
	}
}
