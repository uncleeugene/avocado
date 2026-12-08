package session

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/avocado/config"
	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
)

// actions are what menu items can do, and whether they take an argument.
var actions = map[string]bool{
	"menu":        true,  // menu NAME: enter a menu
	"back":        false, // the menu before
	"screen":      true,  // screen NAME: show a screen
	"who":         false, // who is online
	"lastcallers": false,
	"userlist":    false,
	"info":        false, // about the system
	"settings":    false, // the caller's settings
	"areas":       false, // the message areas
	"newscan":     false, // read the new mail
	"mailbox":     false, // the caller's private messages
	"netmail":     false, // the caller's FidoNet netmail (netmail_level)
	"fileareas":   false, // the file areas
	"newfiles":    false, // the files new since the last call
	"filesearch":  false, // search the file areas
	"useredit":    false, // the sysop's user editor
	"hangup":      false, // the sysop ends a node's call
	"logoff":      false, // leave, after asking
}

// CheckMenus checks every menu of a theme: known actions with their
// arguments, menus and screens that exist, keys that are unique.
func CheckMenus(th *theme.Theme) error {
	var errs []error
	for name, m := range th.Menus() {
		if m.Screen != "" && !th.HasScreen(m.Screen) {
			errs = append(errs, fmt.Errorf("menus/%s.yaml: no screen %s", name, m.Screen))
		}
		if m.Header != "" && !th.HasScreen(m.Header) {
			errs = append(errs, fmt.Errorf("menus/%s.yaml: no screen %s", name, m.Header))
		}
		keys := map[string]bool{}
		for i, it := range m.Items {
			where := fmt.Sprintf("menus/%s.yaml, item %d (%s)", name, i+1, it.Key)
			if it.Key == "" {
				errs = append(errs, fmt.Errorf("%s: no key", where))
			}
			k := strings.ToUpper(it.Key)
			if keys[k] {
				errs = append(errs, fmt.Errorf("%s: the key is used twice", where))
			}
			keys[k] = true
			verb, arg, _ := strings.Cut(strings.TrimSpace(it.Do), " ")
			takes, ok := actions[verb]
			switch {
			case !ok:
				errs = append(errs, fmt.Errorf("%s: %q is not an action", where, it.Do))
			case takes && arg == "":
				errs = append(errs, fmt.Errorf("%s: %s needs a name", where, verb))
			case !takes && arg != "":
				errs = append(errs, fmt.Errorf("%s: %s takes nothing", where, verb))
			case verb == "menu":
				if _, ok := th.Menu(arg); !ok {
					errs = append(errs, fmt.Errorf("%s: no menu %s", where, arg))
				}
			case verb == "screen":
				if !th.HasScreen(arg) {
					errs = append(errs, fmt.Errorf("%s: no screen %s", where, arg))
				}
			}
			if it.Level < 0 || it.Level > users.SysopLevel {
				errs = append(errs, fmt.Errorf("%s: level %d is not 0-255", where, it.Level))
			}
		}
	}
	return errors.Join(errs...)
}

// may reports whether the caller may use an item.
func (s *Session) may(it theme.Item) bool {
	if s.user.Level >= users.SysopLevel {
		return true
	}
	if verb, _, _ := strings.Cut(strings.TrimSpace(it.Do), " "); verb == "netmail" && !s.mayNetmail() {
		return false
	}
	return s.user.Level >= it.Level && config.HasFlags(s.user.Flags, it.Flags)
}

// menus runs menus from the main one until the caller leaves.
func (s *Session) menus() error {
	s.stack = []string{"main"}
	redraw := true
	for {
		name := s.stack[len(s.stack)-1]
		m, ok := s.th().Menu(name)
		if !ok { // gone with a theme reload
			s.stack = []string{"main"}
			continue
		}
		var items []theme.Item
		for _, it := range m.Items {
			if s.may(it) {
				items = append(items, it)
			}
		}
		if redraw {
			if err := s.drawMenu(m, items); err != nil {
				return err
			}
			s.drawnIn = s.t.Charset()
		}
		s.node.set(func(n *NodeInfo) { n.Doing = "In menus" })
		if err := s.timeWarning(); err != nil {
			return err
		}
		for _, from := range s.node.takeNotes() {
			s.say("\r\n\a" + s.tf("private.arrived", "name", from))
		}
		s.prompt = s.menuPrompt(m)
		s.say("\r\n" + s.prompt)
		it, err := s.pick(items)
		if err != nil {
			return err
		}
		if it == nil {
			redraw = true
			continue
		}
		redraw, err = s.do(*it)
		if err != nil {
			return err
		}
	}
}

func (s *Session) menuPrompt(m *theme.Menu) string {
	if m.Prompt != "" {
		return s.tr(m.Prompt)
	}
	return s.tr("menu.prompt")
}

// drawMenu shows the menu's screen, or the generated list of its items.
func (s *Session) drawMenu(m *theme.Menu, items []theme.Item) error {
	s.cls()
	if m.Screen != "" {
		if ok, err := s.screen(m.Screen); ok || err != nil {
			return err
		}
	}
	if m.Header != "" {
		if _, err := s.screen(m.Header); err != nil {
			return err
		}
	}
	title := s.tr(m.Title)
	if title != "" {
		s.say("|10 " + title + "\r\n|02 " + strings.Repeat("─", utf8.RuneCountInString(title)) + "|07\r\n\r\n")
	}
	// Two columns when they fit.
	cols, _ := s.t.Size()
	width := 0
	for _, it := range items {
		if w := utf8.RuneCountInString(it.Key) + utf8.RuneCountInString(s.tr(it.Text)) + 4; w > width {
			width = w
		}
	}
	two := len(items) > 6 && width*2+4 <= cols
	half := (len(items) + 1) / 2
	cell := func(it theme.Item) string {
		text := fmt.Sprintf(" |02[|14%s|02]|07 %s", it.Key, s.tr(it.Text))
		return text + strings.Repeat(" ", max(0, width+2-utf8.RuneCountInString(it.Key)-utf8.RuneCountInString(s.tr(it.Text))-4))
	}
	if two {
		for i := 0; i < half; i++ {
			line := cell(items[i])
			if i+half < len(items) {
				line += "  " + cell(items[i+half])
			}
			s.say(strings.TrimRight(line, " ") + "\r\n")
		}
	} else {
		for _, it := range items {
			s.say(strings.TrimRight(cell(it), " ") + "\r\n")
		}
	}
	return nil
}

// pick reads the caller's choice: one key with hotkeys on, else a line.
// nil means "show the menu again" (Enter, or a choice not there).
func (s *Session) pick(items []theme.Item) (*theme.Item, error) {
	find := func(k string) *theme.Item {
		for i := range items {
			if strings.EqualFold(items[i].Key, k) {
				return &items[i]
			}
		}
		return nil
	}
	if !s.user.Hotkeys {
		text, err := s.input(inputOpts{max: 10})
		if s.t.Charset() != s.drawnIn { // changed with Ctrl-E: the menu again
			return nil, err
		}
		if err != nil {
			return nil, err
		}
		return find(text), nil
	}
	for {
		k, err := s.key()
		if err != nil {
			return nil, err
		}
		switch k.Kind {
		case term.KeyEnter, term.KeyRedraw:
			s.out("\r\n")
			return nil, nil
		case term.KeyEsc:
			if it := find("Q"); it != nil {
				s.out("Q\r\n")
				return it, nil
			}
		case term.KeyRune:
			if it := find(string(unicode.ToUpper(k.Rune))); it != nil {
				s.out(it.Key + "\r\n")
				return it, nil
			}
		}
	}
}

// do runs an item; redraw tells whether the menu is shown again.
func (s *Session) do(it theme.Item) (redraw bool, err error) {
	verb, arg, _ := strings.Cut(strings.TrimSpace(it.Do), " ")
	switch verb {
	case "menu":
		s.stack = append(s.stack, arg)
		return true, nil
	case "back":
		if len(s.stack) > 1 {
			s.stack = s.stack[:len(s.stack)-1]
		}
		return true, nil
	case "screen":
		s.cls()
		if _, err := s.screen(arg); err != nil {
			return false, err
		}
		return true, s.pause()
	case "logoff":
		ok, err := s.yesNo(s.tr("logoff.confirm"), true)
		if err != nil {
			return false, err
		}
		if ok {
			return false, errLogoff
		}
		return false, nil
	case "who":
		return true, s.who()
	case "lastcallers":
		return true, s.lastCallers()
	case "userlist":
		return true, s.userList()
	case "info":
		return true, s.info()
	case "settings":
		return true, s.settings()
	case "areas":
		return true, s.areaList()
	case "newscan":
		return true, s.newScan()
	case "mailbox":
		return true, s.mailbox()
	case "netmail":
		return true, s.netmailBox()
	case "fileareas":
		return true, s.fileAreas()
	case "newfiles":
		return true, s.newFiles()
	case "filesearch":
		return true, s.searchFiles()
	case "useredit", "hangup":
		// The sysop's tools, whatever level a theme gives the item.
		if !s.isSysop() {
			return true, nil
		}
		if verb == "useredit" {
			return true, s.userEdit()
		}
		return true, s.hangUpNode()
	}
	return false, fmt.Errorf("unknown action %q", it.Do)
}

// timeWarning tells the caller once when two minutes or less are left.
func (s *Session) timeWarning() error {
	if s.warned || s.timeEnd.IsZero() {
		return nil
	}
	if left := int(time.Until(s.timeEnd).Minutes()); left <= 2 {
		s.warned = true
		return s.say("\r\n\a" + s.tf("time.warning", "minutes", max(left, 0)) + "\r\n")
	}
	return nil
}
