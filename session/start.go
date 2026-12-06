package session

import (
	"strconv"
	"strings"
	"time"

	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/users"
)

// run is the whole visit.
func (s *Session) run() error {
	if s.t.Via == "telnet" {
		s.probe()
		if err := s.chooseCharset(); err != nil {
			return err
		}
	} else {
		s.t.SetCharset(term.UTF8)
		s.t.SetANSI(true)
	}
	if err := s.chooseLanguage(); err != nil {
		return err
	}
	s.node.set(func(n *NodeInfo) { n.Doing = "Logging in" })
	s.cls()
	if _, err := s.screen("WELCOME"); err != nil {
		return err
	}
	if err := s.login(); err != nil {
		return err
	}
	defer s.endCall()
	if err := s.afterLogin(); err != nil {
		return s.bye(err)
	}
	return s.bye(s.menus())
}

// bye ends a visit: why it ends, the goodbye screen for those who chose
// to leave.
func (s *Session) bye(err error) error {
	switch err {
	case errLogoff:
		s.cls()
		if ok, _ := s.screen("GOODBYE"); !ok {
			s.line("goodbye")
		}
	case errIdle:
		s.say("\r\n" + s.tr("idle.bye") + "\r\n")
	case errTimeUp:
		s.say("\r\n" + s.tr("time.up") + "\r\n")
	}
	s.out("\x1b[0m")
	time.Sleep(200 * time.Millisecond) // let the last words reach the caller
	return err
}

// probe guesses what a telnet terminal is: one that answers a cursor
// position report (ESC[6n) knows ANSI; one whose cursor moves one column
// for a two-byte UTF-8 character shows UTF-8.
func (s *Session) probe() {
	select { // let the telnet negotiation (size, type) come in first
	case <-s.t.Sized():
	case <-time.After(700 * time.Millisecond):
	}
	ask := func() (int, bool) {
		s.t.WriteRaw([]byte("\x1b[6n"))
		deadline := time.Now().Add(1500 * time.Millisecond)
		for {
			k, err := s.t.ReadKey(deadline)
			if err != nil {
				return 0, false
			}
			if k.Kind == term.KeyCPR {
				return k.Col, true
			}
		}
	}
	guess := s.sys.Cfg.DefaultCharset()
	ansi := false
	s.t.WriteRaw([]byte("\r"))
	if c1, ok := ask(); ok {
		ansi = true
		s.t.WriteRaw([]byte("\xd0\xb6")) // "ж" in UTF-8: one column there, two in an 8-bit charset
		if c2, ok := ask(); ok {
			switch c2 - c1 {
			case 1:
				guess = term.UTF8
			case 2:
				if guess == term.UTF8 {
					guess = term.CP437
				}
			}
		}
		s.t.WriteRaw([]byte("\r\x1b[K"))
	} else {
		ty := s.t.Type()
		for _, w := range []string{"ANSI", "VT", "XTERM", "SYNCTERM", "LINUX", "SCREEN", "TMUX", "PUTTY"} {
			if strings.Contains(ty, w) {
				ansi = true
			}
		}
		if !ansi {
			guess = term.ASCII
		}
	}
	s.t.Drain()
	s.t.SetANSI(ansi && guess != term.ASCII)
	s.t.SetCharset(guess)
}

var charsetChoices = []term.Charset{term.UTF8, term.CP437, term.CP866, term.ASCII}

// chooseCharset asks a telnet caller for their charset, the guess first.
// It is asked before the language, so it is in both English and Russian
// (the Russian words show right in a guess that is right).
func (s *Session) chooseCharset() error {
	guess := s.t.Charset()
	def := 1
	for i, c := range charsetChoices {
		if c == guess {
			def = i + 1
		}
	}
	s.out("\r\n")
	s.say("|10avocado|07 · " + s.sys.Cfg.Name + "\r\n\r\n")
	s.say("|15Choose your terminal's character set |08/|15 выберите кодировку:|07\r\n\r\n")
	labels := []string{"UTF-8", "CP437 (IBM PC)", "CP866 (Russian / русский)", "ASCII (no colours)"}
	for i, l := range labels {
		mark := "  "
		if i+1 == def {
			mark = "|14»|07 "
		}
		s.sayf(" %s|11%d|07) %s\r\n", mark, i+1, l)
	}
	s.sayf("\r\n|07[Enter: |11%d|07] ", def)
	for {
		k, err := s.key()
		if err != nil {
			return err
		}
		n := def
		if k.Kind == term.KeyRune && k.Rune >= '1' && k.Rune <= '4' {
			n = int(k.Rune - '0')
		} else if k.Kind != term.KeyEnter {
			continue
		}
		cs := charsetChoices[n-1]
		s.t.SetCharset(cs)
		s.t.SetANSI(cs != term.ASCII)
		s.out(strconv.Itoa(n) + "\r\n")
		return nil
	}
}

// chooseLanguage asks for the language when the theme has more than one.
func (s *Session) chooseLanguage() error {
	langs := s.th().Languages()
	if len(langs) < 2 {
		return nil
	}
	s.out("\r\n")
	for i, l := range langs {
		s.sayf(" |11%d|07) %s\r\n", i+1, s.th().T(l, "language.name"))
	}
	s.say("\r\n|15" + s.th().T(langs[0], "language.choose") + "|07 [Enter: |111|07] ")
	for {
		k, err := s.key()
		if err != nil {
			return err
		}
		n := 1
		if k.Kind == term.KeyRune && k.Rune >= '1' && int(k.Rune-'0') <= len(langs) {
			n = int(k.Rune - '0')
		} else if k.Kind != term.KeyEnter {
			continue
		}
		s.lang = langs[n-1]
		s.out(strconv.Itoa(n) + "\r\n")
		return nil
	}
}

// afterLogin starts the call: time limits, the log, the logon screens.
func (s *Session) afterLogin() error {
	u := s.user
	now := time.Now()
	s.loginAt = now
	prev := *u
	if err := s.sys.Users.LoggedIn(u, now); err != nil {
		return err
	}
	u.LastCall = prev.LastCall
	// Remember what this caller chose, for next time.
	changed := false
	if u.Language != s.lang {
		u.Language, changed = s.lang, true
	}
	if s.t.Via == "telnet" && u.Charset != s.t.Charset().String() {
		u.Charset, changed = s.t.Charset().String(), true
	}
	if changed {
		s.sys.Users.SaveSettings(u)
	}
	s.setLimit()
	c := &users.Call{UserID: u.ID, Name: u.Name, Location: u.Location, Node: s.node.Num, Via: s.t.Via,
		Remote: s.t.Remote, NewUser: s.newUser, Started: now}
	if err := s.sys.Users.StartCall(c); err == nil {
		s.callID = c.ID
	}
	s.node.set(func(n *NodeInfo) { n.User, n.Location, n.Doing = u.Name, u.Location, "Logged in" })
	s.sys.Log.Printf("node %d: %s logged in (level %d, call %d)", s.node.Num, u.Name, u.Level, u.Calls)
	s.cls()
	if ok, err := s.screen("LOGON"); err != nil {
		return err
	} else if ok {
		if err := s.pause(); err != nil {
			return err
		}
	}
	if s.newUser && u.Level < s.sys.Cfg.ValidatedLevel {
		s.say("\r\n")
		s.line("newuser.waiting")
		if err := s.pause(); err != nil {
			return err
		}
	}
	return s.mailAtLogin()
}

// setLimit works out when the caller's time is up: the minutes left of
// the day, or of the call, whichever comes first.
func (s *Session) setLimit() {
	lv := s.sys.Cfg.LevelOf(s.user.Level)
	left := -1
	if lv.MinutesPerDay > 0 {
		left = lv.MinutesPerDay - s.user.MinutesUsed
		if left < 1 {
			left = 1 // a minute to read the news and leave
		}
	}
	if lv.MinutesPerCall > 0 && (left < 0 || lv.MinutesPerCall < left) {
		left = lv.MinutesPerCall
	}
	if left >= 0 {
		s.timeEnd = s.loginAt.Add(time.Duration(left) * time.Minute)
	}
}

// endCall records the minutes used and the end of the call.
func (s *Session) endCall() {
	if s.user == nil {
		return
	}
	used := int((time.Since(s.loginAt) + time.Minute - 1) / time.Minute)
	if used < 1 {
		used = 1
	}
	day := s.loginAt.Format("2006-01-02")
	total := used
	if s.user.MinutesDay == day {
		total += s.user.MinutesUsed
	}
	s.sys.Users.UsedMinutes(s.user.ID, day, total)
	if s.callID > 0 {
		s.sys.Users.EndCall(s.callID, time.Now())
	}
}
