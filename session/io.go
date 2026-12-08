package session

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/uncleeugene/avocado/term"
	"github.com/uncleeugene/avocado/theme"
	"github.com/uncleeugene/avocado/users"
)

var (
	errLogoff = errors.New("logged off")
	errIdle   = errors.New("idle too long")
	errTimeUp = errors.New("time is up")
)

// Session is one caller's visit.
type Session struct {
	sys  *System
	t    *term.Term
	node *node
	lang string

	user     *users.User
	loginAt  time.Time
	timeEnd  time.Time // zero: no limit
	warned   bool      // about the time running out
	callID   int64
	newUser  bool
	stack    []string // menus entered
	idleWarn time.Duration
	// cterm: the caller's terminal is SyncTERM's CTerm, which can switch
	// fonts (CP866 for Russian).
	cterm bool
	// choosing: the charset question is on; Ctrl-E does not ask it again.
	choosing bool
	// prompt is the question input is answering, shown again after a
	// charset change.
	prompt string
	// drawnIn is the charset the menu on the screen was drawn in.
	drawnIn term.Charset
	// everyone: the sysop's mailbox shows every caller's private
	// messages, not only their own.
	everyone bool
}

func (s *Session) th() *theme.Theme { return s.sys.Theme() }

// tr is a text of the caller's language.
func (s *Session) tr(key string) string { return s.th().T(s.lang, key) }

// key waits for a key, minding the idle time and the time limit: a
// caller idle for idle_minutes is warned, and logged off a minute later.
func (s *Session) key() (term.Key, error) {
	idle := time.Duration(s.sys.Cfg.IdleMinutes) * time.Minute
	if s.idleWarn > 0 { // tests
		idle = s.idleWarn
	}
	warned := false
	for {
		wait := idle - time.Minute
		if warned || wait < time.Minute/2 {
			wait = time.Minute
			if s.idleWarn > 0 {
				wait = s.idleWarn
			}
		}
		deadline := time.Now().Add(wait)
		limited := false
		if !s.timeEnd.IsZero() && s.timeEnd.Before(deadline) {
			deadline, limited = s.timeEnd, true
		}
		k, err := s.t.ReadKey(deadline)
		if err == nil {
			if k.Kind == term.KeyCPR || k.Kind == term.KeyDA { // late answers to the probe
				continue
			}
			// Ctrl-E, at any prompt: the charset question again, for a
			// telnet caller who cannot read the screen.
			if k.Kind == term.KeyCtrl && k.Rune == 'e' && s.t.Via == "telnet" && !s.choosing {
				if err := s.changeCharset(); err != nil {
					return k, err
				}
				return term.Key{Kind: term.KeyRedraw}, nil
			}
			return k, nil
		}
		if !errors.Is(err, term.ErrTimeout) {
			return k, err
		}
		if limited {
			return k, errTimeUp
		}
		if warned {
			return k, errIdle
		}
		warned = true
		s.say("\a\r\n" + s.tr("idle.warning") + "\r\n")
	}
}

// out writes text as it is.
func (s *Session) out(text string) error { return s.t.Print(text) }

// say writes a text with pipe colour codes and macros.
func (s *Session) say(text string) error { return s.t.Print(s.expand(text)) }

// sayf is say with fmt-style arguments, applied before the macros.
func (s *Session) sayf(format string, args ...any) error { return s.say(fmt.Sprintf(format, args...)) }

// line writes a text of the language, then a new line.
func (s *Session) line(key string, args ...any) error {
	return s.say(s.tf(key, args...) + "\r\n")
}

// tf is a text of the language with {name} arguments: tf("x", "user", "Bob").
func (s *Session) tf(key string, args ...any) string {
	text := s.tr(key)
	for i := 0; i+1 < len(args); i += 2 {
		text = strings.ReplaceAll(text, "{"+fmt.Sprint(args[i])+"}", fmt.Sprint(args[i+1]))
	}
	return text
}

var pipeRE = regexp.MustCompile(`\|([0-2][0-9])`)

// pipes turns pipe colour codes into ANSI: |00-|15 the foreground, |16-|23
// the background.
func pipes(s string) string {
	if !strings.Contains(s, "|") {
		return s
	}
	return pipeRE.ReplaceAllStringFunc(s, func(m string) string {
		n, _ := strconv.Atoi(m[1:])
		switch {
		case n < 8:
			return fmt.Sprintf("\x1b[22;%dm", 30+ansiOrder[n])
		case n < 16:
			return fmt.Sprintf("\x1b[1;%dm", 30+ansiOrder[n-8])
		case n < 24:
			return fmt.Sprintf("\x1b[%dm", 40+ansiOrder[n-16])
		}
		return m
	})
}

// ansiOrder maps PC colour numbers (blue is 1) to ANSI ones (red is 1).
var ansiOrder = [8]int{0, 4, 2, 6, 1, 5, 3, 7}

var macroRE = regexp.MustCompile(`@([A-Z]+)(?::([a-zA-Z0-9_.]+))?(?::(-?\d+))?@`)

// expand replaces macros (@USER@, @USER:20@, @T:key@) and pipe codes.
// @PAUSE@ is left for the pager.
func (s *Session) expand(text string) string {
	if strings.Contains(text, "@") {
		text = macroRE.ReplaceAllStringFunc(text, func(m string) string {
			p := macroRE.FindStringSubmatch(m)
			name, arg, width := p[1], p[2], p[3]
			if name == "PAUSE" {
				return m
			}
			// @NAME:20@ is a width, not an argument.
			if width == "" && arg != "" && isNumber(arg) {
				arg, width = "", arg
			}
			v, ok := s.macro(name, arg)
			if !ok {
				return m
			}
			if name == "T" {
				v = s.expand(v)
			}
			if width != "" {
				w, _ := strconv.Atoi(width)
				v = pad(v, w)
			}
			return v
		})
	}
	return pipes(text)
}

func isNumber(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil
}

// pad fits text to a width: cut, or filled with spaces (on the left for
// a negative width).
func pad(text string, w int) string {
	right := w < 0
	if right {
		w = -w
	}
	n := utf8.RuneCountInString(text)
	if n > w {
		return string([]rune(text)[:w])
	}
	if right {
		return strings.Repeat(" ", w-n) + text
	}
	return text + strings.Repeat(" ", w-n)
}

func (s *Session) macro(name, arg string) (string, bool) {
	cfg := s.sys.Cfg
	u := s.user
	switch name {
	case "T":
		return s.tr(arg), arg != ""
	case "BBSNAME":
		return cfg.Name, true
	case "SYSOP":
		return cfg.Sysop, true
	case "LOCATION":
		if u != nil {
			return u.Location, true
		}
		return cfg.Location, true
	case "BBSLOCATION":
		return cfg.Location, true
	case "ADDRESS":
		return cfg.Address, true
	case "NODE":
		return strconv.Itoa(s.node.Num), true
	case "VERSION":
		return Version, true
	case "DATE":
		return time.Now().Format(s.tr("format.date")), true
	case "TIME":
		return time.Now().Format("15:04"), true
	case "CLS":
		return "\x1b[2J\x1b[H", true
	case "USER":
		if u != nil {
			return u.Name, true
		}
		return "", true
	case "VALIDATED":
		return strconv.Itoa(cfg.ValidatedLevel), true
	case "LEVEL":
		if u != nil {
			return strconv.Itoa(u.Level), true
		}
	case "CALLS":
		if u != nil {
			return strconv.Itoa(u.Calls), true
		}
	case "LASTCALL":
		if u != nil {
			if u.LastCall.IsZero() {
				return s.tr("logon.no_last_call"), true
			}
			return u.LastCall.Format(s.tr("format.date") + " 15:04"), true
		}
	case "TIMELEFT":
		return s.timeLeft(), true
	case "CHARSET":
		return s.t.Charset().String(), true
	}
	return "", false
}

// timeLeft is the minutes left, as text.
func (s *Session) timeLeft() string {
	if s.timeEnd.IsZero() {
		return s.tr("unlimited")
	}
	m := int(time.Until(s.timeEnd).Minutes())
	if m < 0 {
		m = 0
	}
	return strconv.Itoa(m)
}

// inputOpts are how input reads a line.
type inputOpts struct {
	max   int    // characters; default 60
	mask  bool   // show * for each character
	def   string // shown and kept when Enter is pressed at once
	digit bool   // digits only
}

// input reads a line: printable characters, Backspace, Ctrl-U to clear,
// Enter to end.
func (s *Session) input(o inputOpts) (string, error) {
	if o.max == 0 {
		o.max = 60
	}
	buf := []rune(o.def)
	if o.def != "" && !o.mask {
		s.out(o.def)
	}
	erase := func(n int) {
		if n > 0 {
			s.out(strings.Repeat("\b \b", n))
		}
	}
	for {
		k, err := s.key()
		if err != nil {
			return "", err
		}
		switch k.Kind {
		case term.KeyEnter:
			s.out("\r\n")
			return strings.TrimSpace(string(buf)), nil
		case term.KeyRedraw:
			s.say("\r\n" + s.prompt)
			if o.mask {
				s.out(strings.Repeat("*", len(buf)))
			} else {
				s.out(string(buf))
			}
		case term.KeyBackspace, term.KeyLeft, term.KeyDelete:
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]
				erase(1)
			}
		case term.KeyCtrl:
			if k.Rune == 'u' || k.Rune == 'x' {
				erase(len(buf))
				buf = buf[:0]
			}
		case term.KeyRune:
			r := k.Rune
			if !unicode.IsPrint(r) || len(buf) >= o.max || (o.digit && !unicode.IsDigit(r)) {
				continue
			}
			buf = append(buf, r)
			if o.mask {
				s.out("*")
			} else {
				s.out(string(r))
			}
		}
	}
}

// ask writes a prompt and reads a line.
func (s *Session) ask(prompt string, o inputOpts) (string, error) {
	s.say(prompt)
	s.prompt = prompt
	defer func() { s.prompt = "" }()
	return s.input(o)
}

// yesNo asks a question answered with one key; Enter takes def.
func (s *Session) yesNo(prompt string, def bool) (bool, error) {
	yes := []rune(strings.ToUpper(s.tr("key.yes")))[0]
	no := []rune(strings.ToUpper(s.tr("key.no")))[0]
	hint := string(yes) + "/" + strings.ToLower(string(no))
	if !def {
		hint = strings.ToLower(string(yes)) + "/" + string(no)
	}
	s.say(prompt + " |08(" + hint + ")|07 ")
	s.t.Drain()
	for {
		k, err := s.key()
		if err != nil {
			return false, err
		}
		if k.Kind == term.KeyRedraw {
			s.say("\r\n" + prompt + " |08(" + hint + ")|07 ")
			continue
		}
		if k.Kind == term.KeyEnter {
			s.say(map[bool]string{true: s.tr("yes"), false: s.tr("no")}[def] + "\r\n")
			return def, nil
		}
		if k.Kind != term.KeyRune {
			continue
		}
		r := unicode.ToUpper(k.Rune)
		switch {
		case r == yes || r == 'Y':
			s.say(s.tr("yes") + "\r\n")
			return true, nil
		case r == no || r == 'N':
			s.say(s.tr("no") + "\r\n")
			return false, nil
		}
	}
}

// pause waits for any key.
func (s *Session) pause() error {
	s.say(s.tr("pause"))
	_, err := s.key()
	s.out("\r\x1b[K")
	return err
}

// rows is the screen height for the pager.
func (s *Session) rows() int {
	if s.user != nil && s.user.Rows > 0 {
		return s.user.Rows
	}
	_, r := s.t.Size()
	return r
}

func (s *Session) pagerOn() bool { return s.user == nil || s.user.Pager }

var positionRE = regexp.MustCompile("\x1b\\[[0-9;]*[Hf]")

// page writes text a screenful at a time ("More?"), with @PAUSE@ waiting
// for a key. Text that places the cursor itself (ANSI art) is not paged.
// It returns false when the caller stopped it.
func (s *Session) page(text string) (bool, error) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "")
	paged := s.pagerOn() && !positionRE.MatchString(text)
	nonstop := false
	n := 0
	parts := strings.Split(text, "@PAUSE@")
	for pi, part := range parts {
		lines := strings.Split(part, "\n")
		for i, l := range lines {
			s.out(l)
			if i == len(lines)-1 {
				break
			}
			s.out("\r\n")
			n++
			if paged && !nonstop && n >= s.rows()-1 {
				n = 0
				more, stop, err := s.more()
				if err != nil {
					return false, err
				}
				if stop {
					s.out("\x1b[0m")
					return false, nil
				}
				nonstop = !more
			}
		}
		if pi < len(parts)-1 {
			if err := s.pause(); err != nil {
				return false, err
			}
			n = 0
		}
	}
	return true, nil
}

// more asks "More?": more is false for non-stop, stop for no.
func (s *Session) more() (more, stop bool, err error) {
	s.say(s.tr("more"))
	defer s.out("\r\x1b[K")
	no := unicode.ToUpper([]rune(s.tr("key.no"))[0])
	for {
		k, err := s.key()
		if err != nil {
			return false, false, err
		}
		switch {
		case k.Kind == term.KeyRedraw:
			s.say("\r\n" + s.tr("more"))
		case k.Kind == term.KeyEnter:
			return true, false, nil
		case k.Kind == term.KeyEsc:
			return false, true, nil
		case k.Kind == term.KeyRune:
			r := unicode.ToUpper(k.Rune)
			switch {
			case r == no || r == 'N' || r == 'Q':
				return false, true, nil
			case r == '=':
				return false, false, nil
			default:
				return true, false, nil
			}
		}
	}
}

// screen shows a theme screen; false when the theme has none of that name.
func (s *Session) screen(name string) (bool, error) {
	text, ok := s.th().Screen(name, s.lang, s.t.ANSI())
	if !ok {
		return false, nil
	}
	_, err := s.page(s.expand(text))
	s.out("\x1b[0m")
	return true, err
}

// cls clears the screen (ANSI) or starts a new line.
func (s *Session) cls() {
	if s.t.ANSI() {
		s.out("\x1b[0m\x1b[2J\x1b[H")
	} else {
		s.out("\r\n\r\n")
	}
}
