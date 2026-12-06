package session

import (
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/avocado/users"
)

const (
	userFailMax  = 5                // wrong passwords in a row lock an account
	userLockTime = 15 * time.Minute // for this long
	tries        = 3                // wrong passwords per call
)

// login asks for a name and a password, or signs a new caller up, until
// one of them works; s.user is then set.
func (s *Session) login() error {
	wrong, empty := 0, 0
	for {
		if s.sys.fails.locked(s.t.Remote) {
			s.say("\r\n")
			s.line("login.address_locked")
			return errLogoff
		}
		s.say("\r\n")
		name, err := s.ask(s.tr("login.name"), inputOpts{max: 30})
		if err != nil {
			return err
		}
		if name == "" {
			if empty++; empty >= 3 {
				return errLogoff
			}
			continue
		}
		if strings.EqualFold(name, s.tr("login.new_word")) || strings.EqualFold(name, "new") {
			if err := s.signup(""); err != nil {
				if errors.Is(err, errCancel) {
					continue
				}
				return err
			}
			return nil
		}
		u, err := s.sys.Users.ByName(name)
		if errors.Is(err, users.ErrNotFound) {
			if users.Key(name) == users.Key(s.sys.Cfg.Sysop) {
				if s.sys.needsSetup() {
					if err := s.setupSysop(); err != nil {
						if errors.Is(err, errCancel) {
							continue
						}
						return err
					}
					return nil
				}
			}
			ok, err := s.yesNo(s.tf("login.unknown", "name", name), false)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if err := s.signup(name); err != nil {
				if errors.Is(err, errCancel) {
					continue
				}
				return err
			}
			return nil
		}
		if err != nil {
			return err
		}
		if time.Now().Before(u.LockedUntil) {
			s.line("login.user_locked")
			return errLogoff
		}
		pw, err := s.ask(s.tr("login.password"), inputOpts{max: 64, mask: true})
		if err != nil {
			return err
		}
		ok, err := s.sys.Users.CheckPassword(u.ID, pw)
		if err != nil {
			return err
		}
		if !ok {
			s.sys.fails.add(s.t.Remote)
			s.sys.Users.LoginFailed(u.ID, userFailMax, userLockTime)
			s.sys.Log.Printf("node %d: wrong password for %s from %s", s.node.Num, u.Name, s.t.Remote)
			s.line("login.wrong")
			if wrong++; wrong >= tries {
				return errLogoff
			}
			continue
		}
		if u.Level <= 0 || s.sys.Cfg.NameBanned(u.Name) {
			s.line("login.closed")
			return errLogoff
		}
		if n := s.sys.nodes.online(u.Name, s.node.Num); n > 0 && u.Level < users.SysopLevel {
			s.line("login.online", "node", n)
			return errLogoff
		}
		s.user = u
		return nil
	}
}

var errCancel = errors.New("cancelled")

// signup makes a new account. name is the name the caller already gave,
// or "".
func (s *Session) signup(name string) error {
	cfg := s.sys.Cfg
	s.node.set(func(n *NodeInfo) { n.Doing = "Signing up" })
	s.cls()
	s.screen("NEWUSER")
	s.say("\r\n")
	for {
		if name == "" {
			var err error
			if cfg.RealNames {
				name, err = s.askRealName()
			} else {
				name, err = s.ask(s.tr("signup.handle"), inputOpts{max: 25})
			}
			if err != nil {
				return err
			}
			if name == "" {
				return errCancel
			}
		}
		if s.nameOK(name) {
			break
		}
		name = ""
	}
	location, err := s.ask(s.tr("signup.location"), inputOpts{max: 40})
	if err != nil {
		return err
	}
	pw, err := s.newPassword()
	if err != nil {
		return err
	}
	ok, err := s.yesNo(s.tf("signup.confirm", "name", name), true)
	if err != nil {
		return err
	}
	if !ok {
		return errCancel
	}
	level := cfg.NewUserLevel
	if cfg.Validate == "none" {
		level = cfg.ValidatedLevel
	}
	u := &users.User{Name: name, Level: level, Location: location, Language: s.lang, Hotkeys: true, Pager: true}
	if s.t.Via == "telnet" {
		u.Charset = s.t.Charset().String()
	}
	if err := s.sys.Users.Create(u, pw); err != nil {
		if errors.Is(err, users.ErrExists) {
			s.line("signup.taken")
			return errCancel
		}
		return err
	}
	s.sys.Log.Printf("node %d: new user %s (%s), level %d", s.node.Num, u.Name, u.Location, u.Level)
	// A new caller starts at the newest message of every area.
	if s.sys.Msgs != nil {
		if err := s.sys.Msgs.CatchUp(u.Name); err != nil {
			s.sys.Log.Printf("node %d: last-read positions of %s: %v", s.node.Num, u.Name, err)
		}
	}
	s.user, s.newUser = u, true
	s.line("signup.welcome", "name", u.Name)
	return nil
}

// askRealName asks for a first and a last name.
func (s *Session) askRealName() (string, error) {
	first, err := s.ask(s.tr("signup.first"), inputOpts{max: 20})
	if err != nil || first == "" {
		return "", err
	}
	last, err := s.ask(s.tr("signup.last"), inputOpts{max: 25})
	if err != nil || last == "" {
		return "", err
	}
	return first + " " + last, nil
}

// nameOK checks a new name and says what is wrong with it.
func (s *Session) nameOK(name string) bool {
	n := utf8.RuneCountInString(name)
	switch {
	case n < 2 || n > 30:
		s.line("signup.bad_length")
		return false
	case !validName(name):
		s.line("signup.bad_chars")
		return false
	case s.sys.Cfg.RealNames && !strings.Contains(strings.TrimSpace(name), " "):
		s.line("signup.full_name")
		return false
	case strings.EqualFold(name, "new") || strings.EqualFold(name, s.tr("login.new_word")) ||
		users.Key(name) == users.Key(s.sys.Cfg.Sysop) || strings.EqualFold(name, "sysop") || s.sys.Cfg.NameBanned(name):
		s.line("signup.not_allowed")
		return false
	}
	if _, err := s.sys.Users.ByName(name); err == nil {
		s.line("signup.taken")
		return false
	}
	return true
}

// validName allows letters, digits, spaces and . _ - ' in a name, and
// needs a letter.
func validName(name string) bool {
	letter := false
	for _, r := range name {
		switch {
		case unicode.IsLetter(r):
			letter = true
		case unicode.IsDigit(r), r == ' ', r == '.', r == '_', r == '-', r == '\'':
		default:
			return false
		}
	}
	return letter
}

// newPassword asks for a password twice.
func (s *Session) newPassword() (string, error) {
	for {
		pw, err := s.ask(s.tr("signup.password"), inputOpts{max: 64, mask: true})
		if err != nil {
			return "", err
		}
		if utf8.RuneCountInString(pw) < 6 {
			s.line("signup.password_short")
			continue
		}
		again, err := s.ask(s.tr("signup.password_again"), inputOpts{max: 64, mask: true})
		if err != nil {
			return "", err
		}
		if again != pw {
			s.line("signup.password_differs")
			continue
		}
		return pw, nil
	}
}

// setupSysop makes the sysop's account, with the setup code from the log.
func (s *Session) setupSysop() error {
	s.say("\r\n")
	s.line("setup.intro")
	code, err := s.ask(s.tr("setup.code"), inputOpts{max: 20})
	if err != nil {
		return err
	}
	if !s.sys.checkSetup(code) {
		s.sys.fails.add(s.t.Remote)
		s.sys.Log.Printf("node %d: wrong setup code from %s", s.node.Num, s.t.Remote)
		s.line("setup.wrong")
		return errCancel
	}
	pw, err := s.newPassword()
	if err != nil {
		return err
	}
	u := &users.User{Name: s.sys.Cfg.Sysop, Level: users.SysopLevel, Location: s.sys.Cfg.Location,
		Language: s.lang, Hotkeys: true, Pager: true}
	if err := s.sys.Users.Create(u, pw); err != nil {
		return err
	}
	s.sys.setupDone()
	s.sys.Log.Printf("node %d: the sysop's account %q is made", s.node.Num, u.Name)
	s.user, s.newUser = u, true
	s.line("setup.done")
	return nil
}
