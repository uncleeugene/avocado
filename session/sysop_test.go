package session

import (
	"strings"
	"testing"
	"time"

	"github.com/uncleeugene/avocado/users"
)

func logIn(t *testing.T, c *caller, name, pw string) {
	t.Helper()
	c.expect("Language:")
	c.typeText("1")
	c.expect("Your name")
	c.typeText(name + "\r")
	c.expect("Password:")
	c.typeText(pw + "\r")
	c.expect("Press any key")
	c.typeText(" ")
	c.expect("Your choice")
}

func TestSysopMenu(t *testing.T) {
	sys, logs := testSystem(t)
	sysop := &users.User{Name: "Test Sysop", Level: users.SysopLevel, Hotkeys: true, Pager: true}
	sys.Users.Create(sysop, "secret12")
	sys.setupDone()
	ann := &users.User{Name: "Ann Example", Level: 10, Hotkeys: true, Pager: true}
	sys.Users.Create(ann, "secret12")
	sys.Users.Create(&users.User{Name: "Bob", Level: 20, Hotkeys: true, Pager: true}, "secret12")

	// Bob is online, and cannot see the sysop menu.
	bob := call(t, sys, "web")
	logIn(t, bob, "Bob", "secret12")
	bob.mu.Lock()
	if strings.Contains(bob.seen.String(), "Sysop menu") {
		t.Error("Bob sees the sysop menu")
	}
	bob.mu.Unlock()

	c := call(t, sys, "web")
	logIn(t, c, "Test Sysop", "secret12")
	c.typeText("*")
	c.expect("Sysop menu")
	c.typeText("U")
	c.expect("Users")
	c.expect("Ann Example") // waiting: first
	c.expect("waiting")
	c.expect("Bob")
	c.expect("User number or name")
	c.typeText("ann example\r")
	c.expect("Validate (level 20)")
	c.typeText("V")
	c.expect("Set the flags")
	c.typeText("F")
	c.expect("Flags")
	c.typeText("xb\r")
	c.expect("BX")
	c.typeText("C")
	c.expect("Close the account of Ann Example?")
	c.typeText("y")
	c.expect("closed")
	c.typeText("Q")
	c.expect("User number or name")
	c.typeText("test sysop\r") // their own: no level, close or delete
	c.expect("Set a new password")
	c.typeText("Q")
	c.expect("User number or name")
	c.typeText("\r")
	c.expect("Sysop menu")

	c.typeText("H")
	c.expect("Node to disconnect")
	c.typeText("1\r")
	c.expect("Disconnect node 1 (Bob)?")
	c.typeText("y")
	c.expect("Node 1 is disconnected")
	select {
	case <-bob.over:
	case <-time.After(5 * time.Second):
		t.Fatal("Bob is still on")
	}
	c.typeText(" ")
	c.expect("Your choice")
	c.hangUp()
	bob.hangUp()

	u, _ := sys.Users.ByName("Ann Example")
	if u.Level != 0 || u.Flags != "BX" {
		t.Errorf("Ann: level %d flags %q", u.Level, u.Flags)
	}
	for _, want := range []string{"validated Ann Example (level 20)", `flags of Ann Example: "" -> "BX"`, "closed Ann Example (was level 20)", "disconnected node 1 (Bob)"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("not in the log: %q", want)
		}
	}
	// The menu's own screen of the sysop's account had no level item.
	c.mu.Lock()
	screen := sgrRE.ReplaceAllString(c.seen.String(), "")
	c.mu.Unlock()
	// After the second "User number or name" comes the sysop's own screen.
	parts := strings.Split(screen, "User number or name")
	own := parts[2]
	if !strings.Contains(own, "Set a new password") || strings.Contains(own, "Set the level") ||
		strings.Contains(own, "Delete") || strings.Contains(own, "Close the account") {
		t.Errorf("the sysop could change their own level:\n%s", own)
	}
}
