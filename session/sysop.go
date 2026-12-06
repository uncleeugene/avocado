package session

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/users"
)

// The sysop's tools: the user editor and disconnecting a node. Menus
// reach them with the useredit and hangup actions, at level 255.

// sysopLog writes what the sysop did to the log.
func (s *Session) sysopLog(format string, args ...any) {
	s.sys.Log.Printf("node %d: sysop %s: %s", s.node.Num, s.user.Name, fmt.Sprintf(format, args...))
}

// userState is an account's state, for the lists.
func (s *Session) userState(u *users.User) (key string, color int) {
	switch {
	case u.Level <= 0:
		return "useredit.closed", 8
	case time.Now().Before(u.LockedUntil):
		return "useredit.locked", 12
	case u.Level < s.sys.Cfg.ValidatedLevel:
		return "useredit.waiting", 14
	}
	return "", 7
}

// userEdit lists the users, those waiting for the sysop first, and edits
// the one chosen.
func (s *Session) userEdit() error {
	for {
		s.node.set(func(n *NodeInfo) { n.Doing = "Sysop menu" })
		list, err := s.sys.Users.List(0, 100000)
		if err != nil {
			return err
		}
		waiting := func(u *users.User) bool { return u.Level > 0 && u.Level < s.sys.Cfg.ValidatedLevel }
		sort.SliceStable(list, func(i, j int) bool { return waiting(list[i]) && !waiting(list[j]) })
		s.heading("useredit.title")
		var b strings.Builder
		b.WriteString(col(3) + pad("", 5) + pad(s.tr("who.user"), 25) + pad(s.tr("useredit.level"), -5) + "  " +
			pad(s.tr("useredit.flags"), 8) + pad(s.tr("useredit.state"), 14) + s.tr("users.last_call") + col(7) + "\n")
		date := s.tr("format.date")
		for i, u := range list {
			state, c := s.userState(u)
			stateText := ""
			if state != "" {
				stateText = s.tr(state)
			}
			last := s.tr("never")
			if !u.LastCall.IsZero() {
				last = u.LastCall.Format(date)
			}
			b.WriteString(col(11) + pad(strconv.Itoa(i+1), -4) + " " + col(15) + pad(u.Name, 24) + " " +
				col(7) + pad(strconv.Itoa(u.Level), -5) + "  " + pad(u.Flags, 8) + col(c) + pad(stateText, 14) +
				col(8) + last + col(7) + "\n")
		}
		if _, err := s.page(b.String()); err != nil {
			return err
		}
		choice, err := s.ask("\r\n"+s.tr("useredit.choose"), inputOpts{max: 30})
		if err != nil || choice == "" || strings.EqualFold(choice, "q") {
			return err
		}
		var u *users.User
		if n, err := strconv.Atoi(choice); err == nil && n >= 1 && n <= len(list) {
			u = list[n-1]
		} else {
			for _, x := range list {
				if users.Key(x.Name) == users.Key(choice) {
					u = x
				}
			}
		}
		if u == nil {
			s.line("useredit.not_found")
			if err := s.pause(); err != nil {
				return err
			}
			continue
		}
		if err := s.editUser(u.ID); err != nil {
			return err
		}
	}
}

// editUser shows one account and changes it by the sysop's keys.
func (s *Session) editUser(id int64) error {
	cfg := s.sys.Cfg
	for {
		u, err := s.sys.Users.ByID(id)
		if err == users.ErrNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		self := u.ID == s.user.ID
		s.heading("useredit.title")
		row := func(key, value string) {
			s.say(" |03" + pad(s.tr(key), 16) + " |15")
			s.out(value) // as it is: names may hold | and @
			s.say("|07\r\n")
		}
		date := s.tr("format.date") + " 15:04"
		when := func(t time.Time) string {
			if t.IsZero() {
				return s.tr("never")
			}
			return t.Format(date)
		}
		state, _ := s.userState(u)
		level := strconv.Itoa(u.Level)
		if state != "" {
			level += "  (" + s.tr(state) + ")"
		}
		if time.Now().Before(u.LockedUntil) {
			level += "  " + s.tf("useredit.locked_until", "time", u.LockedUntil.Format(date))
		}
		flags := u.Flags
		if flags == "" {
			flags = "-"
		}
		row("who.user", u.Name)
		row("useredit.level", level)
		row("useredit.flags", flags)
		row("who.location", u.Location)
		row("useredit.calls", strconv.Itoa(u.Calls))
		row("users.last_call", when(u.LastCall))
		row("useredit.created", when(u.Created))
		row("settings.language", u.Language)
		if u.Charset != "" {
			row("settings.charset", u.Charset)
		}
		if n := s.sys.nodes.online(u.Name, s.node.Num); n > 0 && !self {
			s.say("\r\n|14" + s.tf("useredit.online", "node", n) + "|07\r\n")
		}
		s.out("\r\n")
		item := func(k, key string) { s.say(" |02[|14" + k + "|02]|07 " + s.tr(key) + "\r\n") }
		if !self && u.Level > 0 && u.Level < cfg.ValidatedLevel {
			item("V", "useredit.validate")
		}
		if !self {
			item("L", "useredit.set_level")
		}
		item("F", "useredit.set_flags")
		if time.Now().Before(u.LockedUntil) || u.Failed > 0 {
			item("U", "useredit.unlock")
		}
		if !self && u.Level > 0 {
			item("C", "useredit.close")
		}
		item("P", "useredit.password")
		if !self {
			item("D", "useredit.delete")
		}
		item("Q", "settings.back")
		s.say("\r\n" + s.tr("menu.prompt"))
		k, err := s.key()
		if err != nil {
			return err
		}
		if k.Kind == term.KeyEsc || k.Kind == term.KeyEnter {
			return nil
		}
		if k.Kind != term.KeyRune {
			continue
		}
		c := unicode.ToUpper(k.Rune)
		s.out(string(c) + "\r\n\r\n")
		switch {
		case c == 'Q':
			return nil
		case c == 'V' && !self && u.Level > 0 && u.Level < cfg.ValidatedLevel:
			if err := s.sys.Users.SetLevel(u.ID, cfg.ValidatedLevel, u.Flags); err != nil {
				return err
			}
			s.sysopLog("validated %s (level %d)", u.Name, cfg.ValidatedLevel)
		case c == 'L' && !self:
			text, err := s.ask(s.tr("useredit.level_ask"), inputOpts{max: 3, digit: true, def: strconv.Itoa(u.Level)})
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(text)
			if err != nil || n < 0 || n > users.SysopLevel || n == u.Level {
				continue
			}
			if n == users.SysopLevel {
				ok, err := s.yesNo(s.tf("useredit.make_sysop", "name", u.Name), false)
				if err != nil {
					return err
				}
				if !ok {
					continue
				}
			}
			if err := s.sys.Users.SetLevel(u.ID, n, u.Flags); err != nil {
				return err
			}
			s.sysopLog("level of %s: %d -> %d", u.Name, u.Level, n)
		case c == 'F':
			text, err := s.ask(s.tr("useredit.flags_ask"), inputOpts{max: 26, def: u.Flags})
			if err != nil {
				return err
			}
			f := cleanFlags(text)
			if f == u.Flags {
				continue
			}
			if err := s.sys.Users.SetLevel(u.ID, u.Level, f); err != nil {
				return err
			}
			s.sysopLog("flags of %s: %q -> %q", u.Name, u.Flags, f)
		case c == 'U':
			if err := s.sys.Users.Unlock(u.ID); err != nil {
				return err
			}
			s.sysopLog("unlocked %s", u.Name)
		case c == 'C' && !self && u.Level > 0:
			ok, err := s.yesNo(s.tf("useredit.close_confirm", "name", u.Name), false)
			if err != nil {
				return err
			}
			if ok {
				if err := s.sys.Users.SetLevel(u.ID, 0, u.Flags); err != nil {
					return err
				}
				s.sysopLog("closed %s (was level %d)", u.Name, u.Level)
			}
		case c == 'P':
			pw, err := s.newPassword()
			if err != nil {
				return err
			}
			if err := s.sys.Users.SetPassword(u.ID, pw); err != nil {
				return err
			}
			s.sysopLog("set a new password for %s", u.Name)
			s.line("settings.password_changed")
			if err := s.pause(); err != nil {
				return err
			}
		case c == 'D' && !self:
			ok, err := s.yesNo(s.tf("useredit.delete_confirm", "name", u.Name), false)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if n := s.sys.nodes.online(u.Name, 0); n > 0 {
				s.sys.nodes.hangUp(n)
			}
			if err := s.sys.Users.Delete(u.ID); err != nil {
				return err
			}
			s.sysopLog("deleted %s", u.Name)
			return nil
		}
	}
}

// cleanFlags keeps the letters A-Z of a flags text, once each, in order.
func cleanFlags(text string) string {
	var seen [26]bool
	for _, r := range strings.ToUpper(text) {
		if r >= 'A' && r <= 'Z' {
			seen[r-'A'] = true
		}
	}
	var b strings.Builder
	for i, on := range seen {
		if on {
			b.WriteByte(byte('A' + i))
		}
	}
	return b.String()
}

// hangUpNode lists who is online and ends the call of the node chosen.
func (s *Session) hangUpNode() error {
	if err := s.whoList(); err != nil {
		return err
	}
	text, err := s.ask("\r\n"+s.tr("hangup.choose"), inputOpts{max: 3, digit: true})
	if err != nil || text == "" {
		return err
	}
	n, _ := strconv.Atoi(text)
	if n == s.node.Num {
		s.line("hangup.self")
		return s.pause()
	}
	var who string
	found := false
	for _, x := range s.sys.Nodes() {
		if x.Num == n {
			who, found = x.User, true
		}
	}
	if !found {
		s.line("hangup.no_node")
		return s.pause()
	}
	if who == "" {
		who = s.tr("who.logging_in")
	}
	ok, err := s.yesNo(s.tf("hangup.confirm", "node", n, "name", who), false)
	if err != nil || !ok {
		return err
	}
	s.sys.nodes.hangUp(n)
	s.sysopLog("disconnected node %d (%s)", n, who)
	s.line("hangup.done", "node", n)
	return s.pause()
}
