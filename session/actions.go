package session

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/uncleeugene/avocado/term"
)

// heading writes a title with a line under it.
func (s *Session) heading(key string) {
	s.cls()
	title := s.tr(key)
	s.say("|10 " + title + "\r\n|02 " + strings.Repeat("─", len([]rune(title))) + "|07\r\n\r\n")
}

// who lists the callers online now.
func (s *Session) who() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "Who is online" })
	if err := s.whoList(); err != nil {
		return err
	}
	return s.pause()
}

// whoList shows who is online.
func (s *Session) whoList() error {
	s.heading("who.title")
	var b strings.Builder
	b.WriteString(s.expand(fmt.Sprintf("|03%s  %s %s %s|07\n",
		pad(s.tr("who.node"), 4), pad(s.tr("who.user"), 22), pad(s.tr("who.location"), 20), s.tr("who.doing"))))
	for _, n := range s.sys.Nodes() {
		name, loc := n.User, n.Location
		if name == "" {
			name = s.tr("who.logging_in")
		}
		doing := n.Doing
		if s.th().Has("doing." + doing) {
			doing = s.tr("doing." + doing)
		}
		b.WriteString(s.expand(fmt.Sprintf("|11%s  |15%s |07%s |08%s|07\n", pad(strconv.Itoa(n.Num), -4), pad(name, 22), pad(loc, 20), pad(doing, 28))))
	}
	if _, err := s.page(b.String()); err != nil {
		return err
	}
	s.out("\r\n")
	return nil
}

// lastCallers lists the last calls.
func (s *Session) lastCallers() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "Last callers" })
	s.heading("last.title")
	calls, err := s.sys.Users.LastCalls(15)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(s.expand(fmt.Sprintf("|03%s %s %s %s|07\n",
		pad(s.tr("last.when"), 14), pad(s.tr("who.node"), 4), pad(s.tr("who.user"), 22), s.tr("who.location"))))
	date := s.tr("format.date_short")
	for _, c := range calls {
		mark := ""
		if c.NewUser {
			mark = " |10" + s.tr("last.new") + "|07"
		}
		b.WriteString(s.expand(fmt.Sprintf("|07%s |11%s |15%s |07%s%s\n",
			pad(c.Started.Format(date+" 15:04"), 14), pad(strconv.Itoa(c.Node), -4), pad(c.Name, 22), pad(c.Location, 24), mark)))
	}
	if len(calls) == 0 {
		b.WriteString(s.tr("last.none") + "\n")
	}
	if _, err := s.page(b.String()); err != nil {
		return err
	}
	s.out("\r\n")
	return s.pause()
}

// userList lists the users: names and locations only.
func (s *Session) userList() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "User list" })
	s.heading("users.title")
	list, err := s.sys.Users.List(0, 1000)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(s.expand(fmt.Sprintf("|03%s %s %s|07\n", pad(s.tr("who.user"), 26), pad(s.tr("who.location"), 30), s.tr("users.last_call"))))
	date := s.tr("format.date")
	for _, u := range list {
		last := s.tr("never")
		if !u.LastCall.IsZero() {
			last = u.LastCall.Format(date)
		}
		b.WriteString(s.expand(fmt.Sprintf("|15%s |07%s |08%s|07\n", pad(u.Name, 26), pad(u.Location, 30), last)))
	}
	b.WriteString(s.expand("\n|07" + s.tf("users.count", "n", len(list)) + "\n"))
	if _, err := s.page(b.String()); err != nil {
		return err
	}
	return s.pause()
}

// info tells about the system.
func (s *Session) info() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "System info" })
	s.heading("info.title")
	cfg := s.sys.Cfg
	count, _ := s.sys.Users.Count()
	row := func(key, value string) {
		if value != "" {
			s.say(" |03" + pad(s.tr(key), 18) + " |15" + value + "|07\r\n")
		}
	}
	row("info.name", cfg.Name)
	row("info.sysop", cfg.Sysop)
	row("info.location", cfg.Location)
	row("info.address", cfg.Address)
	row("info.software", "avocado "+Version)
	row("info.nodes", strconv.Itoa(cfg.MaxNodes))
	row("info.users", strconv.Itoa(count))
	row("info.uptime", s.sys.uptime())
	s.out("\r\n")
	return s.pause()
}

// settings lets the caller change their own settings.
func (s *Session) settings() error {
	s.node.set(func(n *NodeInfo) { n.Doing = "Settings" })
	u := s.user
	for {
		s.heading("settings.title")
		onOff := func(b bool) string {
			if b {
				return s.tr("on")
			}
			return s.tr("off")
		}
		rows := s.tr("settings.rows_terminal")
		if u.Rows > 0 {
			rows = strconv.Itoa(u.Rows)
		}
		item := func(k, key, value string) {
			s.say(" |02[|14" + k + "|02]|07 " + pad(s.tr(key), 32) + " |15" + value + "|07\r\n")
		}
		cs := s.t.Charset().String()
		if s.t.Via != "telnet" {
			cs += " (" + s.tr("settings.browser") + ")"
		}
		item("1", "settings.charset", cs)
		item("2", "settings.language", s.tr("language.name"))
		item("3", "settings.rows", rows)
		item("4", "settings.hotkeys", onOff(u.Hotkeys))
		item("5", "settings.pager", onOff(u.Pager))
		item("6", "settings.location", u.Location)
		item("7", "settings.password", "********")
		editor := s.tr("settings.editor_full")
		if u.LineEditor {
			editor = s.tr("settings.editor_line")
		}
		item("8", "settings.editor", editor)
		item("Q", "settings.back", "")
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
		s.out(string(k.Rune) + "\r\n\r\n")
		switch k.Rune {
		case 'q', 'Q':
			return nil
		case '1':
			if s.t.Via != "telnet" {
				continue // the browser is UTF-8
			}
			if err := s.chooseCharset(); err != nil {
				return err
			}
			u.Charset = s.t.Charset().String()
		case '2':
			if err := s.chooseLanguage(); err != nil {
				return err
			}
			u.Language = s.lang
		case '3':
			text, err := s.ask(s.tr("settings.rows_ask"), inputOpts{max: 3, digit: true})
			if err != nil {
				return err
			}
			if n, err := strconv.Atoi(text); err == nil && (n == 0 || n >= 10 && n <= 200) {
				u.Rows = n
			}
		case '4':
			u.Hotkeys = !u.Hotkeys
		case '5':
			u.Pager = !u.Pager
		case '6':
			loc, err := s.ask(s.tr("signup.location"), inputOpts{max: 40, def: u.Location})
			if err != nil {
				return err
			}
			u.Location = loc
			s.node.set(func(n *NodeInfo) { n.Location = loc })
		case '7':
			if err := s.changePassword(); err != nil {
				return err
			}
			continue
		case '8':
			u.LineEditor = !u.LineEditor
		default:
			continue
		}
		if err := s.sys.Users.SaveSettings(u); err != nil {
			return err
		}
	}
}

func (s *Session) changePassword() error {
	old, err := s.ask(s.tr("settings.password_old"), inputOpts{max: 64, mask: true})
	if err != nil {
		return err
	}
	if ok, err := s.sys.Users.CheckPassword(s.user.ID, old); err != nil {
		return err
	} else if !ok {
		s.sys.fails.add(s.t.Remote)
		s.line("login.wrong")
		return s.pause()
	}
	pw, err := s.newPassword()
	if err != nil {
		return err
	}
	if err := s.sys.Users.SetPassword(s.user.ID, pw); err != nil {
		return err
	}
	s.sys.Log.Printf("node %d: %s changed their password", s.node.Num, s.user.Name)
	s.line("settings.password_changed")
	return s.pause()
}
